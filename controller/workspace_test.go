package controller

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func workspaceFixture(t *testing.T) (service.AuthIdentity, *model.Workspace, *model.User, *model.SubscriptionPlan) {
	t.Helper()
	owner, identity := setupSecurityEnrollmentTest(t)
	require.NoError(t, model.DB.AutoMigrate(&model.Workspace{}, &model.WorkspaceMember{}, &model.WorkspaceInvite{}, &model.WorkspaceSubscription{}, &model.WorkspaceCharge{}, &model.WorkspaceBudget{}, &model.SubscriptionPlan{}, &model.SubscriptionOrder{}, &model.UserSubscription{}, &model.TopUp{}, &model.Token{}))
	require.NoError(t, model.LOG_DB.AutoMigrate(&model.Log{}))
	require.NoError(t, model.PurgeSubscriptionPlanCache())
	t.Cleanup(func() { _ = model.PurgeSubscriptionPlanCache() })
	require.NoError(t, model.DB.Model(owner).Update("quota", 5000000).Error)
	teammate := &model.User{Username: "teammate", AffCode: "mate", Email: "teammate@example.org", Status: common.UserStatusEnabled, Group: "default", AuthVersion: 1, Quota: 700000}
	require.NoError(t, model.DB.Create(teammate).Error)
	w, err := model.CreateWorkspace(owner.Id, "Studio")
	require.NoError(t, err)
	plan := &model.SubscriptionPlan{Title: "Studio plan", PriceAmount: 1, WorkspaceSeats: 3, TotalAmount: 100, DurationUnit: "month", DurationValue: 1, Enabled: true}
	require.NoError(t, model.DB.Create(plan).Error)
	require.NoError(t, model.PurchaseSubscriptionFor(owner.Id, plan.Id, w.Id, plan.PriceAmount))
	return identity, w, teammate, plan
}

func TestWorkspaceAccessAndPurchase(t *testing.T) {
	owner, w, member, plan := workspaceFixture(t)
	_, err := model.GetWorkspace(w.Id, member.Id)
	require.Error(t, err)
	require.Error(t, model.PurchaseSubscriptionWithBalance(member.Id, plan.Id))
	require.Error(t, model.PurchaseSubscriptionFor(member.Id, plan.Id, w.Id, plan.PriceAmount))
	var unchanged model.User
	require.NoError(t, model.DB.First(&unchanged, member.Id).Error)
	assert.Equal(t, member.Quota, unchanged.Quota)
	inv, secret, err := model.CreateWorkspaceInvite(w.Id, owner.UserID, member.Email)
	require.NoError(t, err)
	_, err = model.AcceptWorkspaceInvite(owner.UserID, secret)
	require.ErrorIs(t, err, model.ErrWorkspaceInvite)
	require.NoError(t, model.DB.Model(inv).Update("expires_at", 1).Error)
	_, err = model.AcceptWorkspaceInvite(member.Id, secret)
	require.ErrorIs(t, err, model.ErrWorkspaceInvite)
	_, secret, err = model.CreateWorkspaceInvite(w.Id, owner.UserID, member.Email)
	require.NoError(t, err)
	_, err = model.AcceptWorkspaceInvite(member.Id, secret)
	require.NoError(t, err)
	_, err = model.AcceptWorkspaceInvite(member.Id, secret)
	require.ErrorIs(t, err, model.ErrWorkspaceInvite)
	_, _, err = model.CreateWorkspaceInvite(w.Id, member.Id, "")
	require.ErrorIs(t, err, model.ErrWorkspaceAccess)
	role := model.WorkspaceMutation{WorkspaceId: w.Id, Target: member.Id, Action: "update", Role: "admin", Limits: &model.WorkspaceLimits{}}
	require.ErrorIs(t, role.Apply(member.Id), model.ErrWorkspaceAccess)
	payload, err := common.Marshal(role)
	require.NoError(t, err)
	verify := service.VerificationOperation{Scope: service.VerificationScopeWorkspace, Context: payload}
	proof := issueSecurityEnrollmentProof(t, owner, verify, service.VerificationMethodPassword)
	forged := strings.Replace(string(payload), "admin", "member", 1)
	bad := securityEnrollmentRequest("POST", "/api/workspaces/manage", forged, proof, owner, ManageWorkspace)
	require.Equal(t, http.StatusForbidden, bad.Code)
	proof = issueSecurityEnrollmentProof(t, owner, verify, service.VerificationMethodPassword)
	good := securityEnrollmentRequest("POST", "/api/workspaces/manage", string(payload), proof, owner, ManageWorkspace)
	require.Equal(t, 200, good.Code)
	require.Contains(t, good.Body.String(), `"success":true`)
	replay := securityEnrollmentRequest("POST", "/api/workspaces/manage", string(payload), proof, owner, ManageWorkspace)
	require.Equal(t, http.StatusForbidden, replay.Code)
	require.ErrorIs(t, (model.WorkspaceMutation{Action: "remove", Target: owner.UserID, WorkspaceId: w.Id}).Apply(member.Id), model.ErrWorkspaceAccess)
	snapshot, err := common.Marshal(plan)
	require.NoError(t, err)
	order := &model.SubscriptionOrder{WorkspaceId: w.Id, WorkspacePlan: string(snapshot), UserId: member.Id, PlanId: plan.Id, Money: plan.PriceAmount, PaymentProvider: model.PaymentProviderStripe, Status: common.TopUpStatusPending, TradeNo: "team-order"}
	require.NoError(t, order.Insert())
	require.ErrorIs(t, model.CompleteSubscriptionOrder(order.TradeNo, "", model.PaymentProviderCreem, ""), model.ErrPaymentMethodMismatch)
	for range 2 {
		require.NoError(t, model.CompleteSubscriptionOrder(order.TradeNo, "", model.PaymentProviderStripe, ""))
	}
	view, err := model.GetWorkspace(w.Id, owner.UserID)
	require.NoError(t, err)
	require.Len(t, view.Subscriptions, 2)
	assert.Equal(t, view.Subscriptions[0].EndTime, view.Subscriptions[1].StartTime)
	assert.Equal(t, model.WorkspaceAdmin, view.Members[1].Role)
	var count int64
	require.NoError(t, model.DB.Model(&model.UserSubscription{}).Count(&count).Error)
	assert.Zero(t, count)
}

func TestWorkspaceRelayAndRefund(t *testing.T) {
	owner, w, member, _ := workspaceFixture(t)
	_, code, err := model.CreateWorkspaceInvite(w.Id, owner.UserID, "")
	require.NoError(t, err)
	_, err = model.AcceptWorkspaceInvite(member.Id, code)
	require.NoError(t, err)
	edit := model.WorkspaceMutation{Action: "update", WorkspaceId: w.Id, Target: member.Id, Role: "member", Limits: &model.WorkspaceLimits{Daily: 40, Weekly: 70, Monthly: 90, Groups: "default", Models: "allowed"}}
	require.NoError(t, edit.Apply(owner.UserID))
	raw, err := model.CreateWorkspaceKey(w.Id, member.Id, "CI", "default")
	require.NoError(t, err)
	token, err := model.ValidateUserToken(strings.TrimPrefix(raw, "sk-"))
	require.NoError(t, err)
	_, err = model.ValidateUserToken(token.Key)
	require.Error(t, err)
	_, err = model.GetTokenByIds(token.Id, member.Id)
	require.Error(t, err)
	var info *relaycommon.RelayInfo
	router := gin.New()
	router.POST("/v1/chat/completions", middleware.TokenAuth(), func(c *gin.Context) {
		assert.Equal(t, w.Id, common.GetContextKeyInt(c, constant.ContextKeyWorkspaceId))
		assert.Equal(t, map[string]bool{"allowed": true}, c.MustGet("token_model_limit"))
		info = &relaycommon.RelayInfo{UserId: member.Id, WorkspaceId: w.Id, TokenId: token.Id, OriginModelName: "allowed", RequestId: "relay-one"}
		require.Nil(t, service.PreConsumeBilling(c, 10, info))
		require.NoError(t, info.Billing.ReserveBeforeSubmit(20))
		require.Error(t, info.Billing.ReserveBeforeSubmit(41))
		require.NoError(t, service.SettleBilling(c, info, 15))
		require.NoError(t, service.SettleBilling(c, info, 15))
		c.Status(200)
	})
	relay := func() int {
		r := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/v1/chat/completions", nil)
		req.Header.Set("Authorization", "Bearer "+raw)
		router.ServeHTTP(r, req)
		return r.Code
	}
	require.Equal(t, 200, relay())
	require.NotNil(t, info)
	assert.Equal(t, service.BillingSourceWorkspace, info.BillingSource)
	view, err := model.GetWorkspace(w.Id, member.Id)
	require.NoError(t, err)
	require.Len(t, view.Members, 1)
	assert.Equal(t, [3]int64{15, 15, 15}, view.Me.Used)
	assert.EqualValues(t, 15, view.Subscriptions[0].AmountUsed)
	assert.Empty(t, view.Keys[0].Key)
	assert.Equal(t, "default", view.Keys[0].Group)
	other, err := model.CreateWorkspaceKey(w.Id, member.Id, "extra", "default")
	require.NoError(t, err)
	tok, err := model.ValidateUserToken(strings.TrimPrefix(other, "sk-"))
	require.NoError(t, err)
	second := &relaycommon.RelayInfo{UserId: member.Id, WorkspaceId: w.Id, TokenId: tok.Id, RequestId: "relay-two", OriginModelName: "allowed"}
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest("POST", "/", nil)
	require.NotNil(t, service.PreConsumeBilling(ctx, 26, second))
	require.Nil(t, service.PreConsumeBilling(ctx, 25, second))
	second.Billing.Refund(ctx)
	second.Billing.Refund(ctx)
	edit.Disabled = true
	require.NoError(t, edit.Apply(owner.UserID))
	require.Equal(t, http.StatusForbidden, relay())
	edit.Disabled = false
	require.NoError(t, edit.Apply(owner.UserID))
	require.NoError(t, (model.WorkspaceMutation{Action: "remove", WorkspaceId: w.Id, Target: member.Id}).Apply(owner.UserID))
	require.Equal(t, http.StatusUnauthorized, relay())
	original := model.WorkspaceCharge{RequestId: info.RequestId, WorkspaceId: w.Id, UserId: member.Id, TokenId: token.Id}
	for range 2 {
		_, err = model.AdjustWorkspaceCharge(original, 0, model.WorkspaceRefund)
		require.NoError(t, err)
	}
	view, err = model.GetWorkspace(w.Id, owner.UserID)
	require.NoError(t, err)
	assert.Zero(t, view.Subscriptions[0].AmountUsed)
	var u model.User
	require.NoError(t, model.DB.First(&u, member.Id).Error)
	assert.Equal(t, member.Quota, u.Quota)
}

func TestWorkspaceConcurrentReservations(t *testing.T) {
	owner, w, member, _ := workspaceFixture(t)
	_, code, err := model.CreateWorkspaceInvite(w.Id, owner.UserID, "")
	require.NoError(t, err)
	_, err = model.AcceptWorkspaceInvite(member.Id, code)
	require.NoError(t, err)
	var requests []model.WorkspaceCharge
	for _, id := range []int{owner.UserID, member.Id} {
		raw, err := model.CreateWorkspaceKey(w.Id, id, "Shared", "default")
		require.NoError(t, err)
		token, err := model.ValidateUserToken(strings.TrimPrefix(raw, "sk-"))
		require.NoError(t, err)
		requests = append(requests, model.WorkspaceCharge{WorkspaceId: w.Id, TokenId: token.Id, RequestId: fmt.Sprintf("call-%d", id), UserId: id})
	}
	results := make([]error, 2)
	var wg sync.WaitGroup
	for i := range requests {
		wg.Go(func() { _, results[i] = model.AdjustWorkspaceCharge(requests[i], 60, model.WorkspaceReserve) })
	}
	wg.Wait()
	if results[0] != nil {
		requests[0], requests[1] = requests[1], requests[0]
		results[0], results[1] = results[1], results[0]
	}
	require.NoError(t, results[0])
	require.True(t, errors.Is(results[1], model.ErrWorkspaceLimit))
	alerts, err := model.AdjustWorkspaceCharge(requests[0], 85, model.WorkspaceSettle)
	require.NoError(t, err)
	require.Len(t, alerts, 1)
	assert.Equal(t, 80, alerts[0].Percent)
	alerts, err = model.AdjustWorkspaceCharge(requests[0], 110, model.WorkspaceSettle)
	require.NoError(t, err)
	require.Len(t, alerts, 1)
	assert.Equal(t, 100, alerts[0].Percent)
	alerts, err = model.AdjustWorkspaceCharge(requests[0], 110, model.WorkspaceSettle)
	require.NoError(t, err)
	assert.Empty(t, alerts)
	view, err := model.GetWorkspace(w.Id, owner.UserID)
	require.NoError(t, err)
	assert.EqualValues(t, 100, view.Subscriptions[0].AmountUsed)
	_, err = model.AdjustWorkspaceCharge(requests[1], 1, model.WorkspaceReserve)
	assert.ErrorIs(t, err, model.ErrWorkspaceLimit)
}

func TestWorkspaceTaskIsolationAndLateRefund(t *testing.T) {
	owner, w, _, plan := workspaceFixture(t)
	require.NoError(t, model.DB.AutoMigrate(&model.Task{}, &model.Channel{}))
	require.Error(t, model.PurchaseSubscriptionFor(owner.UserID, plan.Id, w.Id, plan.PriceAmount+1))
	raw, err := model.CreateWorkspaceKey(w.Id, owner.UserID, "Task", "default")
	require.NoError(t, err)
	tok, err := model.ValidateUserToken(strings.TrimPrefix(raw, "sk-"))
	require.NoError(t, err)
	in := model.WorkspaceCharge{RequestId: "async", WorkspaceId: w.Id, UserId: owner.UserID, TokenId: tok.Id}
	for _, status := range []string{model.WorkspaceReserve, model.WorkspaceSettle} {
		_, err = model.AdjustWorkspaceCharge(in, 25, status)
		require.NoError(t, err)
	}
	task := &model.Task{TaskID: "workspace-job", Platform: "example", UserId: owner.UserID, Quota: 25, PrivateData: model.TaskPrivateData{BillingSource: service.BillingSourceWorkspace, WorkspaceId: w.Id, WorkspaceRequestId: in.RequestId, TokenId: tok.Id}}
	require.NoError(t, model.DB.Create(task).Error)
	for _, id := range []int{0, w.Id + 1} {
		_, found, err := model.GetTaskInWorkspace(owner.UserID, id, task.TaskID)
		require.NoError(t, err)
		assert.False(t, found)
		tasks, err := model.GetByTaskIdsForPlatforms(owner.UserID, id, []constant.TaskPlatform{task.Platform}, []string{task.TaskID})
		require.NoError(t, err)
		assert.Empty(t, tasks)
	}
	job, found, err := model.GetTaskInWorkspace(owner.UserID, w.Id, task.TaskID)
	require.NoError(t, err)
	require.True(t, found)
	service.RecalculateTaskQuota(t.Context(), job, 35, common.NewMessage("Task settlement"))
	view, err := model.GetWorkspace(w.Id, owner.UserID)
	require.NoError(t, err)
	assert.EqualValues(t, 35, view.Subscriptions[0].AmountUsed)
	require.NoError(t, model.DB.Model(&model.WorkspaceSubscription{}).Where("id = ?", view.Subscriptions[0].Id).Update("end_time", common.GetTimestamp()-1).Error)
	require.NoError(t, model.PurchaseSubscriptionFor(owner.UserID, plan.Id, w.Id, plan.PriceAmount))
	in.RequestId = "new-term"
	_, err = model.AdjustWorkspaceCharge(in, 10, model.WorkspaceReserve)
	require.NoError(t, err)
	require.True(t, service.RefundTaskQuota(t.Context(), job, "upstream error"))
	view, err = model.GetWorkspace(w.Id, owner.UserID)
	require.NoError(t, err)
	assert.EqualValues(t, 10, view.Subscriptions[0].AmountUsed)
	assert.Equal(t, [3]int64{10, 10, 10}, view.Me.Used)
	require.NoError(t, (model.WorkspaceMutation{WorkspaceId: w.Id, Action: "close"}).Apply(owner.UserID))
	_, err = model.WorkspaceHistory(w.Id, owner.UserID, 0)
	assert.ErrorIs(t, err, model.ErrWorkspaceAccess)
	_, err = model.AdjustWorkspaceCharge(in, 0, model.WorkspaceRefund)
	assert.NoError(t, err)
}

func TestWorkspaceSeatAndRateLimits(t *testing.T) {
	owner, w, member, _ := workspaceFixture(t)
	require.NoError(t, model.DB.Model(&model.WorkspaceSubscription{}).Where("workspace_id = ?", w.Id).Update("seats", 2).Error)
	var links []string
	for range 2 {
		_, code, err := model.CreateWorkspaceInvite(w.Id, owner.UserID, "")
		require.NoError(t, err)
		links = append(links, code)
	}
	_, err := model.AcceptWorkspaceInvite(member.Id, links[0])
	require.NoError(t, err)
	other := &model.User{Username: "second", AffCode: "next", Status: common.UserStatusEnabled}
	require.NoError(t, model.DB.Create(other).Error)
	_, err = model.AcceptWorkspaceInvite(other.Id, links[1])
	require.ErrorIs(t, err, model.ErrWorkspaceSeats)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/chat/completions", nil)
	server := miniredis.RunT(t)
	oldClient := common.RDB
	common.RedisEnabled = true
	common.RDB = redis.NewClient(&redis.Options{Addr: server.Addr(), MaxRetries: -1})
	t.Cleanup(func() { _ = common.RDB.Close(); common.RDB = oldClient; common.RedisEnabled = false })
	m := &model.WorkspaceMember{Id: 1, WorkspaceLimits: model.WorkspaceLimits{Concurrency: 1, RPM: 2}}
	release, ok := service.AcquireWorkspaceRequest(c, m)
	require.True(t, ok)
	require.NotNil(t, release)
	_, ok = service.AcquireWorkspaceRequest(c, m)
	assert.False(t, ok)
	release()
	release, ok = service.AcquireWorkspaceRequest(c, m)
	require.True(t, ok)
	require.NotNil(t, release)
	release()
	_, ok = service.AcquireWorkspaceRequest(c, m)
	assert.False(t, ok)
}
