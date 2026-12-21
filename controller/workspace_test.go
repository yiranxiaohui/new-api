package controller

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func workspaceFixture(t *testing.T) (service.AuthIdentity, *model.Workspace, *model.User, *model.SubscriptionPlan) {
	t.Helper()
	owner, identity := setupSecurityEnrollmentTest(t)
	require.NoError(t, model.DB.AutoMigrate(&model.Workspace{}, &model.WorkspaceWalletEntry{}, &model.WorkspaceMember{}, &model.WorkspaceInvite{}, &model.WorkspaceSubscription{}, &model.WorkspaceCharge{}, &model.WorkspaceBudget{}, &model.SubscriptionPlan{}, &model.SubscriptionOrder{}, &model.UserSubscription{}, &model.TopUp{}, &model.Token{}))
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
	retrieved, err := model.GetWorkspaceKey(w.Id, member.Id, token.Id)
	require.NoError(t, err)
	assert.Equal(t, raw, retrieved)
	retrieved, err = model.GetWorkspaceKey(w.Id, member.Id, token.Id)
	require.NoError(t, err)
	assert.Equal(t, raw, retrieved)
	_, err = model.GetWorkspaceKey(w.Id, owner.UserID, token.Id)
	require.ErrorIs(t, err, model.ErrWorkspaceAccess)
	assert.NotContains(t, token.WorkspaceKeySecret, strings.TrimPrefix(raw, "sk-"))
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

func TestWorkspaceWalletProviderCredits(t *testing.T) {
	owner, w, member, _ := workspaceFixture(t)
	var before model.User
	require.NoError(t, model.DB.First(&before, owner.UserID).Error)
	unit := int64(common.QuotaPerUnit)
	providers := []struct {
		provider string
		credit   int64
		complete func(string) error
	}{
		{model.PaymentProviderStripe, 2 * unit, func(ref string) error { return model.Recharge(ref, "team-customer", "") }},
		{model.PaymentProviderEpay, 3 * unit, func(ref string) error { _, err := model.RechargeEpay(ref, "alipay", ""); return err }},
		{model.PaymentProviderCreem, 3, func(ref string) error { return model.RechargeCreem(ref, "workspace@example.org", "", "") }},
		{model.PaymentProviderWaffo, 3 * unit, func(ref string) error { return model.RechargeWaffo(ref, "") }},
		{model.PaymentProviderWaffoPancake, 3 * unit, model.RechargeWaffoPancake},
		{model.PaymentProviderCreem, 3, func(ref string) error { return model.ManualCompleteTopUp(ref, "") }},
	}
	var total int64
	for i, tc := range providers {
		order := &model.TopUp{WorkspaceId: w.Id, UserId: owner.UserID, PaymentMethod: tc.provider, PaymentProvider: tc.provider, TradeNo: fmt.Sprintf("payment-%d", i), Amount: 3, Money: 2, Status: common.TopUpStatusPending}
		require.NoError(t, order.Insert())
		if i == 0 {
			_, err := model.RechargeEpay(order.TradeNo, "", "")
			require.ErrorIs(t, err, model.ErrPaymentMethodMismatch)
			require.Error(t, (model.WorkspaceMutation{WorkspaceId: w.Id, Action: "close"}).Apply(owner.UserID))
		}
		for range 2 {
			require.NoError(t, tc.complete(order.TradeNo))
		}
		total += tc.credit
		entries, err := model.WorkspaceLedger(w.Id, owner.UserID, 0)
		require.NoError(t, err)
		require.Len(t, entries, i+1)
		assert.Equal(t, order.TradeNo, entries[0].Reference)
		assert.Equal(t, total, entries[0].BalanceAfter)
		assert.Equal(t, tc.credit, entries[0].Delta)
	}
	var after model.User
	require.NoError(t, model.DB.First(&after, owner.UserID).Error)
	assert.Equal(t, before.Quota, after.Quota)
	assert.Equal(t, before.Email, after.Email)
	assert.Equal(t, before.StripeCustomer, after.StripeCustomer)
	_, err := model.WorkspaceLedger(w.Id, member.Id, 0)
	require.ErrorIs(t, err, model.ErrWorkspaceAccess)
	require.ErrorIs(t, model.ValidateWorkspaceTopUp(model.DB, w.Id, owner.UserID, common.MaxWalletQuota), model.ErrTopUpQuotaLimitExceeded)
	require.Error(t, (model.WorkspaceMutation{WorkspaceId: w.Id, Action: "close"}).Apply(owner.UserID))
}

func TestWorkspaceWalletWithoutSubscription(t *testing.T) {
	owner, _, member, plan := workspaceFixture(t)
	w, err := model.CreateWorkspace(owner.UserID, "Pay as you go")
	require.NoError(t, err)
	unit := int64(common.QuotaPerUnit)
	order := model.TopUp{WorkspaceId: w.Id, UserId: owner.UserID, PaymentProvider: model.PaymentProviderEpay, TradeNo: "paygo", Amount: 2, Money: 2, Status: common.TopUpStatusPending}
	require.NoError(t, order.Insert())
	_, err = model.RechargeEpay(order.TradeNo, "alipay", "")
	require.NoError(t, err)
	_, code, err := model.CreateWorkspaceInvite(w.Id, owner.UserID, "")
	require.NoError(t, err)
	_, err = model.AcceptWorkspaceInvite(member.Id, code)
	require.NoError(t, err)
	_, err = model.WorkspaceLedger(w.Id, member.Id, 0)
	require.ErrorIs(t, err, model.ErrWorkspaceAccess)
	require.ErrorIs(t, model.PurchaseWithWorkspaceBalance(member.Id, plan.Id, w.Id, 1), model.ErrWorkspaceAccess)
	pref := model.WorkspaceMutation{WorkspaceId: w.Id, Action: "billing", Name: "wallet_first"}
	require.ErrorIs(t, pref.Apply(member.Id), model.ErrWorkspaceAccess)
	raw, err := model.CreateWorkspaceKey(w.Id, member.Id, "Team", "default")
	require.NoError(t, err)
	tok, err := model.ValidateUserToken(strings.TrimPrefix(raw, "sk-"))
	require.NoError(t, err)
	access, err := model.WorkspaceAccess(w.Id, member.Id)
	require.NoError(t, err)
	assert.Nil(t, access.Subscription)
	charge := model.WorkspaceCharge{WorkspaceId: w.Id, UserId: member.Id, TokenId: tok.Id, RequestId: "paygo-chat"}
	_, err = model.AdjustWorkspaceCharge(charge, unit+1, model.WorkspaceReserve)
	require.NoError(t, err)
	require.Error(t, model.PurchaseWithWorkspaceBalance(owner.UserID, plan.Id, w.Id, 1))
	_, err = model.AdjustWorkspaceCharge(charge, 25, model.WorkspaceSettle)
	require.NoError(t, err)
	require.NoError(t, model.PurchaseWithWorkspaceBalance(owner.UserID, plan.Id, w.Id, 1))
	require.NoError(t, pref.Apply(owner.UserID))
	for range 2 {
		_, err = model.AdjustWorkspaceCharge(charge, 0, model.WorkspaceRefund)
		require.NoError(t, err)
	}
	view, err := model.GetWorkspace(w.Id, owner.UserID)
	require.NoError(t, err)
	require.Len(t, view.Subscriptions, 1)
	assert.Equal(t, unit, view.WalletQuota)
	assert.Zero(t, view.WalletReserved)
	assert.Zero(t, view.Subscriptions[0].AmountUsed)
	ledger, err := model.WorkspaceLedger(w.Id, owner.UserID, 0)
	require.NoError(t, err)
	require.Len(t, ledger, 4)
	assert.Equal(t, []int64{25, -unit, -25, 2 * unit}, []int64{ledger[0].Delta, ledger[1].Delta, ledger[2].Delta, ledger[3].Delta})
	require.NoError(t, model.PurchaseWithWorkspaceBalance(owner.UserID, plan.Id, w.Id, 1))
	view, err = model.GetWorkspace(w.Id, owner.UserID)
	require.NoError(t, err)
	assert.Zero(t, view.AvailableQuota())
	require.Len(t, view.Subscriptions, 2)
	assert.Equal(t, view.Subscriptions[0].EndTime, view.Subscriptions[1].StartTime)
	var account model.User
	require.NoError(t, model.DB.First(&account, owner.UserID).Error)
	assert.EqualValues(t, 5000000-unit, account.Quota)
}

func TestWorkspaceWalletPreferencesAndSharedLimits(t *testing.T) {
	owner, w, member, _ := workspaceFixture(t)
	_, code, err := model.CreateWorkspaceInvite(w.Id, owner.UserID, "")
	require.NoError(t, err)
	_, err = model.AcceptWorkspaceInvite(member.Id, code)
	require.NoError(t, err)
	require.NoError(t, model.DB.AutoMigrate(&model.Redemption{}))
	redemption := model.Redemption{Key: strings.Repeat("b", 32), Quota: 80, Status: common.RedemptionCodeStatusEnabled}
	require.NoError(t, redemption.Insert())
	_, err = model.RedeemFor(redemption.Key, member.Id, w.Id)
	require.Error(t, err)
	_, err = model.RedeemFor(redemption.Key, owner.UserID, w.Id)
	require.NoError(t, err)
	_, err = model.RedeemFor(redemption.Key, owner.UserID, w.Id)
	require.Error(t, err)
	raw, err := model.CreateWorkspaceKey(w.Id, member.Id, "Team", "default")
	require.NoError(t, err)
	token, err := model.ValidateUserToken(strings.TrimPrefix(raw, "sk-"))
	require.NoError(t, err)
	update := model.WorkspaceMutation{Action: "update", WorkspaceId: w.Id, Target: member.Id, Role: model.WorkspaceMemberRole, Limits: &model.WorkspaceLimits{Weekly: 150}}
	require.NoError(t, update.Apply(owner.UserID))
	for i, tc := range []struct {
		pref        string
		amount      int64
		reject      bool
		wallet, sub int64
	}{
		{"subscription_first", 40, false, 80, 40},
		{"wallet_first", 10, false, 70, 40},
		{"wallet_only", 75, true, 70, 40},
		{"subscription_only", 65, true, 70, 40},
		{"subscription_first", 65, false, 5, 40},
		{"wallet_first", 25, false, 5, 65},
		{"subscription_only", 11, true, 5, 65},
		{"wallet_only", 5, false, 0, 65},
		{"wallet_only", 1, true, 0, 65},
	} {
		require.NoError(t, (model.WorkspaceMutation{WorkspaceId: w.Id, Action: "billing", Name: tc.pref}).Apply(owner.UserID))
		charge := model.WorkspaceCharge{RequestId: fmt.Sprintf("switch-%d", i), TokenId: token.Id, UserId: member.Id, WorkspaceId: w.Id}
		_, err = model.AdjustWorkspaceCharge(charge, tc.amount, model.WorkspaceReserve)
		if tc.reject {
			require.ErrorIs(t, err, model.ErrWorkspaceLimit)
		} else {
			require.NoError(t, err)
			_, err = model.AdjustWorkspaceCharge(charge, tc.amount, model.WorkspaceSettle)
			require.NoError(t, err)
		}
		view, err := model.GetWorkspace(w.Id, member.Id)
		require.NoError(t, err)
		assert.Equal(t, tc.wallet, view.WalletQuota)
		assert.Zero(t, view.WalletReserved)
		assert.Equal(t, tc.sub, view.Subscriptions[0].AmountUsed)
		assert.Equal(t, 80-tc.wallet+tc.sub, view.Me.Used[1])
	}
	var after model.User
	require.NoError(t, model.DB.First(&after, member.Id).Error)
	assert.Equal(t, member.Quota, after.Quota)
}

func TestWorkspaceWalletConcurrentCharges(t *testing.T) {
	owner, w, _, _ := workspaceFixture(t)
	require.NoError(t, model.DB.Model(w).Updates(map[string]any{"wallet_quota": 100, "billing_preference": "wallet_only"}).Error)
	raw, err := model.CreateWorkspaceKey(w.Id, owner.UserID, "Team", "default")
	require.NoError(t, err)
	tok, err := model.ValidateUserToken(strings.TrimPrefix(raw, "sk-"))
	require.NoError(t, err)
	var wg sync.WaitGroup
	var results [2]error
	for i := range results {
		wg.Go(func() {
			_, results[i] = model.AdjustWorkspaceCharge(model.WorkspaceCharge{WorkspaceId: w.Id, UserId: owner.UserID, RequestId: fmt.Sprintf("concurrent-wallet-%d", i), TokenId: tok.Id}, 60, model.WorkspaceReserve)
		})
	}
	wg.Wait()
	if results[0] != nil {
		results[0], results[1] = results[1], results[0]
	}
	require.NoError(t, results[0])
	require.ErrorIs(t, results[1], model.ErrWorkspaceLimit)
	view, err := model.GetWorkspace(w.Id, owner.UserID)
	require.NoError(t, err)
	assert.EqualValues(t, 40, view.AvailableQuota())
	assert.Zero(t, view.Subscriptions[0].AmountUsed)
}

func TestWorkspaceCheckoutVerificationAndDestination(t *testing.T) {
	setupEpayCallbackTest(t)
	operation_setting.EpayKey = "test-key"
	operation_setting.GetPaymentSetting().EpaySignType = operation_setting.EpaySignTypeMD5
	owner, w, member, plan := workspaceFixture(t)
	require.NoError(t, model.DB.AutoMigrate(&model.InvoiceOrder{}, &model.Redemption{}))
	issue := func(op model.WorkspaceMutation) string {
		t.Helper()
		payload, err := common.Marshal(op)
		require.NoError(t, err)
		return issueSecurityEnrollmentProof(t, owner, service.VerificationOperation{Scope: service.VerificationScopeWorkspace, Context: payload}, service.VerificationMethodPassword)
	}
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("id", owner.UserID)
		c.Set("session_id", owner.SessionID)
		c.Set("auth_version", owner.UserAuthVersion)
		c.Set("session_version", owner.SessionVersion)
		c.Set("role", common.RoleCommonUser)
	})
	r.POST("/api/workspaces/:id/topup/:provider/pay", WorkspaceCheckout)
	r.POST("/api/workspaces/:id/topup/:provider/amount", WorkspaceCheckout)
	r.POST("/api/workspaces/:id/redeem", WorkspaceRedeem)
	r.POST("/api/subscription/balance/pay", SubscriptionRequestBalancePay)
	request := func(path, body, proof string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Security-Proof", proof)
		r.ServeHTTP(rec, req)
		return rec
	}
	base := fmt.Sprintf("/api/workspaces/%d", w.Id)
	denial := securityEnrollmentRequest("GET", base+"/wallet", "", "", service.AuthIdentity{UserID: member.Id}, withAccessTokenID(WorkspaceWalletLedger, w.Id))
	assert.Contains(t, denial.Body.String(), `"success":false`)
	topup := model.WorkspaceMutation{Action: "topup", WorkspaceId: w.Id, Name: "epay/alipay", Target: 10}
	pay := base + "/topup/epay/pay"
	body := `{"amount":10,"payment_method":"alipay"}`
	require.Contains(t, request(base+"/topup/epay/amount", body, "").Body.String(), `"message":"success"`)
	for _, amount := range []int{-1, 0, common.MaxWalletQuota + 1} {
		invalid := fmt.Sprintf(`{"amount":%d,"payment_method":"alipay"}`, amount)
		require.Contains(t, request(pay, invalid, "").Body.String(), `"message":"error"`)
	}
	require.Equal(t, http.StatusForbidden, request(pay, body, "").Code)
	require.Equal(t, http.StatusForbidden, request(pay, strings.Replace(body, "10", "11", 1), issue(topup)).Code)
	another, err := model.CreateWorkspace(owner.UserID, "Second")
	require.NoError(t, err)
	require.Equal(t, http.StatusForbidden, request(fmt.Sprintf("/api/workspaces/%d/topup/epay/pay", another.Id), body, issue(topup)).Code)
	proof := issue(topup)
	require.Contains(t, request(pay, body, proof).Body.String(), `"message":"success"`)
	require.Equal(t, http.StatusForbidden, request(pay, body, proof).Code)
	var orders []model.TopUp
	require.NoError(t, model.DB.Find(&orders).Error)
	require.Len(t, orders, 1)
	require.Equal(t, w.Id, orders[0].WorkspaceId)
	require.EqualValues(t, 10*common.QuotaPerUnit, orders[0].WorkspaceQuota)
	require.NoError(t, model.ManualCompleteTopUp(orders[0].TradeNo, ""))
	page := &common.PageInfo{Page: 1, PageSize: 10}
	_, total, err := model.GetUserTopUps(owner.UserID, page)
	require.NoError(t, err)
	assert.Zero(t, total)
	_, total, err = model.SearchUserTopUps(owner.UserID, orders[0].TradeNo, page)
	require.NoError(t, err)
	assert.Zero(t, total)
	code := model.Redemption{Key: strings.Repeat("d", 32), Quota: 50, Status: common.RedemptionCodeStatusEnabled}
	require.NoError(t, code.Insert())
	redeem := model.WorkspaceMutation{WorkspaceId: w.Id, Action: "redeem", Name: fmt.Sprintf("%x", sha256.Sum256([]byte(code.Key)))}
	codeBody := fmt.Sprintf(`{"key":%q}`, code.Key)
	require.Equal(t, http.StatusForbidden, request(base+"/redeem", `{"key":"other"}`, issue(redeem)).Code)
	proof = issue(redeem)
	require.Contains(t, request(base+"/redeem", codeBody, proof).Body.String(), `"success":true`)
	require.Equal(t, http.StatusForbidden, request(base+"/redeem", codeBody, proof).Code)
	purchase := model.WorkspaceMutation{WorkspaceId: w.Id, Action: "pay", Target: plan.Id, Name: model.PaymentMethodWorkspace, Price: plan.PriceAmount}
	buy := "/api/subscription/balance/pay"
	planBody := fmt.Sprintf(`{"plan_id":%d,"workspace_id":%d,"source":"workspace_balance"}`, plan.Id, w.Id)
	require.Equal(t, http.StatusForbidden, request(buy, strings.Replace(planBody, "workspace_balance", "", 1), issue(purchase)).Code)
	proof = issue(purchase)
	require.Contains(t, request(buy, planBody, proof).Body.String(), `"success":true`)
	require.Equal(t, http.StatusForbidden, request(buy, planBody, proof).Code)
	var user model.User
	require.NoError(t, model.DB.First(&user, owner.UserID).Error)
	assert.EqualValues(t, 5000000-common.QuotaPerUnit, user.Quota)
	view, err := model.GetWorkspace(w.Id, owner.UserID)
	require.NoError(t, err)
	assert.EqualValues(t, 9*common.QuotaPerUnit+50, view.AvailableQuota())
	require.Len(t, view.Subscriptions, 2)
	ledger, err := model.WorkspaceLedger(w.Id, owner.UserID, 0)
	require.NoError(t, err)
	require.Len(t, ledger, 3)
	assert.Equal(t, owner.UserID, ledger[0].UserId)
	invoiceable, err := model.GetInvoiceableOrders(owner.UserID)
	require.NoError(t, err)
	for _, o := range invoiceable {
		assert.NotEqual(t, ledger[0].Reference, o.TradeNo)
	}
}

func TestWorkspaceWalletSettlementAndRefundStayWithOriginalSource(t *testing.T) {
	owner, w, _, _ := workspaceFixture(t)
	require.NoError(t, model.DB.Model(w).Updates(map[string]any{"wallet_quota": 90, "billing_preference": "wallet_first"}).Error)
	raw, err := model.CreateWorkspaceKey(w.Id, owner.UserID, "Workspace", "default")
	require.NoError(t, err)
	token, err := model.ValidateUserToken(strings.TrimPrefix(raw, "sk-"))
	require.NoError(t, err)
	charge := model.WorkspaceCharge{WorkspaceId: w.Id, UserId: owner.UserID, TokenId: token.Id, RequestId: "long-task"}
	for _, target := range []int64{10, 25, 25} {
		_, err = model.AdjustWorkspaceCharge(charge, target, model.WorkspaceReserve)
		require.NoError(t, err)
	}
	require.NoError(t, (model.WorkspaceMutation{WorkspaceId: w.Id, Action: "billing", Name: "subscription_only"}).Apply(owner.UserID))
	_, err = model.AdjustWorkspaceCharge(charge, 91, model.WorkspaceReserve)
	require.ErrorIs(t, err, model.ErrWorkspaceLimit)
	view, err := model.GetWorkspace(w.Id, owner.UserID)
	require.NoError(t, err)
	assert.EqualValues(t, 65, view.AvailableQuota())
	assert.EqualValues(t, 25, view.WalletReserved)
	// The actual cost can exceed the last estimate. A later correction and
	// final task failure must refund the amount we collected exactly once.
	for _, step := range []struct {
		action     string
		cost, paid int64
		entries    int
	}{
		{model.WorkspaceSettle, 101, 90, 1},
		{model.WorkspaceSettle, 101, 90, 1},
		{model.WorkspaceSettle, 30, 30, 2},
		{model.WorkspaceRefund, 0, 0, 3},
		{model.WorkspaceRefund, 0, 0, 3},
	} {
		_, err = model.AdjustWorkspaceCharge(charge, step.cost, step.action)
		require.NoError(t, err)
		view, err = model.GetWorkspace(w.Id, owner.UserID)
		require.NoError(t, err)
		assert.Equal(t, 90-step.paid, view.WalletQuota)
		assert.Zero(t, view.WalletReserved)
		assert.Equal(t, [3]int64{step.paid, step.paid, step.paid}, view.Me.Used)
		assert.Zero(t, view.Subscriptions[0].AmountUsed)
		rows, err := model.WorkspaceLedger(w.Id, owner.UserID, 0)
		require.NoError(t, err)
		require.Len(t, rows, step.entries)
		assert.Equal(t, view.WalletQuota, rows[0].BalanceAfter)
		history, err := model.WorkspaceHistory(w.Id, owner.UserID, 0)
		require.NoError(t, err)
		require.Len(t, history, 1)
		assert.Equal(t, step.cost, history[0].Actual)
		assert.Equal(t, step.paid, history[0].Quota)
	}
}

func TestWorkspacePendingCheckoutPreservesCapacityAndDestination(t *testing.T) {
	owner, w, member, _ := workspaceFixture(t)
	_, code, err := model.CreateWorkspaceInvite(w.Id, owner.UserID, "")
	require.NoError(t, err)
	_, err = model.AcceptWorkspaceInvite(member.Id, code)
	require.NoError(t, err)
	require.NoError(t, (model.WorkspaceMutation{Action: "update", WorkspaceId: w.Id, Target: member.Id, Role: model.WorkspaceAdmin, Limits: &model.WorkspaceLimits{}}).Apply(owner.UserID))
	require.NoError(t, model.DB.Model(w).Update("wallet_quota", common.MaxWalletQuota-80).Error)
	order := model.TopUp{UserId: member.Id, WorkspaceId: w.Id, Amount: 80, Money: 1, TradeNo: "late-payment", PaymentProvider: model.PaymentProviderCreem, Status: common.TopUpStatusPending}
	require.NoError(t, order.Insert())
	require.ErrorIs(t, model.ValidateWorkspaceTopUp(model.DB, w.Id, owner.UserID, 1), model.ErrTopUpQuotaLimitExceeded)
	require.NoError(t, (model.WorkspaceMutation{Action: "remove", WorkspaceId: w.Id, Target: member.Id}).Apply(owner.UserID))
	// A manual completion and a provider callback can arrive at the same time.
	var wg sync.WaitGroup
	var manual, callback error
	wg.Go(func() { manual = model.ManualCompleteTopUp(order.TradeNo, "") })
	wg.Go(func() { callback = model.RechargeCreem(order.TradeNo, "", "", "") })
	wg.Wait()
	require.NoError(t, manual)
	require.NoError(t, callback)
	ledger, err := model.WorkspaceLedger(w.Id, owner.UserID, 0)
	require.NoError(t, err)
	require.Len(t, ledger, 1)
	assert.Equal(t, member.Id, ledger[0].UserId)
	assert.EqualValues(t, common.MaxWalletQuota, ledger[0].BalanceAfter)
	var payer model.User
	require.NoError(t, model.DB.First(&payer, member.Id).Error)
	assert.Equal(t, member.Quota, payer.Quota)
}

func TestAdminWorkspaceSettings(t *testing.T) {
	owner, w, admin, _ := workspaceFixture(t)
	other, err := model.CreateWorkspace(owner.UserID, "Studio_2")
	require.NoError(t, err)
	require.NoError(t, model.DB.Model(admin).Updates(map[string]any{"role": common.RoleAdminUser, "password": "test-password-hash"}).Error)
	require.NoError(t, model.PublishUserAuthCache(admin.Id))
	identity, jwt := createAccessTokenTestSession(t, admin.Id, "workspace-admin")
	ownerJWT, _, err := service.IssueAccessToken(owner)
	require.NoError(t, err)
	const path = "/api/admin/workspaces"
	url := fmt.Sprintf("%s/%d", path, w.Id)
	router := gin.New()
	router.GET(path, middleware.AdminAuth(), AdminListWorkspaces)
	router.PUT(path+"/:id", middleware.AdminAuth(), AdminUpdateWorkspace)
	router.POST("/api/workspaces/manage", middleware.UserAuth(), ManageWorkspace)
	pat, _ := createScopedAccessToken(t, admin.Id, 0, "user:read", "user:write")
	for _, credential := range []string{ownerJWT, pat} {
		assert.Equal(t, 403, accessTokenRequest(router, "GET", path, credential, "", "").Code)
		assert.Equal(t, 403, accessTokenRequest(router, "PUT", url, credential, "", "{}").Code)
	}

	list := func(query string, total int) []model.AdminWorkspace {
		t.Helper()
		resp := accessTokenRequest(router, "GET", path+query, jwt, "", "")
		require.Equal(t, 200, resp.Code)
		var result struct {
			Success bool
			Data    struct {
				Items []model.AdminWorkspace
				Total int
			}
		}
		require.NoError(t, common.Unmarshal(resp.Body.Bytes(), &result))
		require.True(t, result.Success, resp.Body.String())
		require.Equal(t, total, result.Data.Total)
		return result.Data.Items
	}
	assert.Empty(t, list("?status=closed", 0))
	assert.Equal(t, other.Id, list("?keyword=_2", 1)[0].Id)
	items := list("?keyword=ENROLLMENT&status=active&p=2&page_size=1", 2)
	require.Len(t, items, 1)
	row := items[0]
	assert.Equal(t, w.Id, row.Id)
	assert.Equal(t, "enrollment-user", row.OwnerName)
	assert.EqualValues(t, 1, row.MemberCount)
	assert.Equal(t, "Studio plan", row.Plan)
	assert.Equal(t, 3, row.Seats)
	assert.True(t, row.CanEdit)
	ratios := `{"default":0.8}`
	op := model.WorkspaceMutation{WorkspaceId: w.Id, Action: "admin_update", Name: "  Studio Premium  ", GroupRatios: &ratios, Revision: row.Revision}
	body, err := common.Marshal(op)
	require.NoError(t, err)
	verify := service.VerificationOperation{Scope: service.VerificationScopeWorkspace, Context: body}
	save := func(proof string, payload string) *httptest.ResponseRecorder {
		return accessTokenRequest(router, "PUT", url, jwt, proof, payload)
	}
	assert.Equal(t, 403, save("", string(body)).Code)
	expired := issueSecurityEnrollmentProof(t, identity, verify, service.VerificationMethodPassword)
	require.NoError(t, model.DB.Model(&model.AuthFlow{}).Where("user_id = ?", admin.Id).Update("expires_at", time.Now().Add(-time.Minute)).Error)
	assert.Equal(t, 403, save(expired, string(body)).Code)
	for _, forged := range []string{strings.Replace(string(body), "0.8", "0", 1), strings.Replace(string(body), "Premium", "Basic", 1)} {
		proof := issueSecurityEnrollmentProof(t, identity, verify, service.VerificationMethodPassword)
		assert.Equal(t, 403, save(proof, forged).Code)
	}
	ownerProof := issueSecurityEnrollmentProof(t, owner, verify, service.VerificationMethodPassword)
	res := accessTokenRequest(router, "POST", "/api/workspaces/manage", ownerJWT, ownerProof, string(body))
	assert.Contains(t, res.Body.String(), `"success":false`)
	assert.Equal(t, w.Name, list("?p=2&page_size=1", 2)[0].Name)

	proof := issueSecurityEnrollmentProof(t, identity, verify, service.VerificationMethodPassword)
	assert.Contains(t, save(proof, string(body)).Body.String(), `"success":true`)
	assert.Equal(t, 403, save(proof, string(body)).Code)
	var audit model.AuditLog
	require.NoError(t, model.LOG_DB.Where("action = ?", "workspace.admin_update").First(&audit).Error)
	assert.Equal(t, admin.Id, audit.UserId)
	assert.True(t, audit.Success)
	assert.Equal(t, fmt.Sprintf("Updated settings for workspace #%d", w.Id), audit.Content)
	logged, err := common.Marshal(audit)
	require.NoError(t, err)
	assert.NotContains(t, string(logged), proof)
	assert.NotContains(t, string(logged), jwt)
	updated := list("?keyword=premium", 1)[0]
	assert.Equal(t, "Studio Premium", updated.Name)
	assert.Equal(t, map[string]float64{"default": 0.8}, updated.Ratios)
	assert.NotEqual(t, row.Revision, updated.Revision)
	require.Error(t, model.UpdateWorkspaceSettings(common.RoleAdminUser, op), "stale form")
	op.Revision = updated.Revision
	view, err := model.GetWorkspace(w.Id, owner.UserID)
	require.NoError(t, err)
	public, err := common.Marshal(view)
	require.NoError(t, err)
	assert.NotContains(t, string(public), "group_ratios")
	for _, bad := range []string{`{"default":null}`, `{"default":-1}`, `{"default":101}`, `{"default":"1"}`, `{"unknown":1}`, `null`, `[]`, `{"auto":1}`} {
		op.GroupRatios = &bad
		assert.Error(t, model.UpdateWorkspaceSettings(common.RoleAdminUser, op), bad)
	}
	op.GroupRatios = nil
	require.Error(t, model.UpdateWorkspaceSettings(common.RoleAdminUser, op))
	op.GroupRatios = &ratios
	op.Name = " "
	require.Error(t, model.UpdateWorkspaceSettings(common.RoleAdminUser, op))
	op.Name = "Studio"
	require.NoError(t, model.DB.Model(&model.User{}).Where("id = ?", owner.UserID).Update("role", common.RoleAdminUser).Error)
	require.ErrorIs(t, model.UpdateWorkspaceSettings(common.RoleAdminUser, op), model.ErrWorkspaceAccess)
	require.NoError(t, model.DB.Model(w).Update("closed", true).Error)
	assert.False(t, list("?status=closed", 1)[0].CanEdit)
	require.ErrorIs(t, model.UpdateWorkspaceSettings(common.RoleRootUser, op), model.ErrWorkspaceAccess)
}

func TestWorkspaceGroupPricesAreIsolated(t *testing.T) {
	owner, w, _, _ := workspaceFixture(t)
	// Initialize dialect quoting for the personal key lookup, keeping audit logs separate.
	t.Setenv("LOG_SQL_DSN", "")
	logDB := model.LOG_DB
	require.NoError(t, model.InitLogDB())
	model.LOG_DB = logDB
	regular, special := ratio_setting.GroupRatio2JSONString(), ratio_setting.GroupGroupRatio2JSONString()
	t.Cleanup(func() {
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(regular))
		require.NoError(t, ratio_setting.UpdateGroupGroupRatioByJSONString(special))
	})
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"default":2,"vip":3}`))
	require.NoError(t, ratio_setting.UpdateGroupGroupRatioByJSONString(`{"vip":{"default":1.5}}`))
	require.NoError(t, model.DB.Model(&model.WorkspaceSubscription{}).Where("workspace_id = ?", w.Id).Update("user_group", "vip").Error)
	require.NoError(t, model.DB.Model(&model.User{}).Where("id = ?", owner.UserID).Updates(map[string]any{"ratio": 4.0, "group_ratios": `{"default":0.25}`}).Error)
	require.NoError(t, model.PublishUserAuthCache(owner.UserID))
	wallet, err := model.CreateWorkspace(owner.UserID, "Wallet")
	require.NoError(t, err)
	teamKey, err := model.CreateWorkspaceKey(w.Id, owner.UserID, "team", "default")
	require.NoError(t, err)
	walletKey, err := model.CreateWorkspaceKey(wallet.Id, owner.UserID, "wallet", "default")
	require.NoError(t, err)
	personal := seedToken(t, model.DB, owner.UserID, "personal", strings.Repeat("x", 48))
	router := gin.New()
	var effective float64
	router.POST("/v1/chat/completions", middleware.TokenAuth(), func(c *gin.Context) {
		info := relaycommon.GenRelayInfoOpenAI(c, nil)
		effective = helper.HandleGroupRatio(c, info).GroupRatio
		c.Status(http.StatusOK)
	})
	price := func(key string) float64 {
		t.Helper()
		effective = -1
		r := accessTokenRequest(router, "POST", "/v1/chat/completions", key, "", "{}")
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		return effective
	}
	setRatios := func(space *model.Workspace, ratios string) {
		t.Helper()
		page := &common.PageInfo{Page: 1, PageSize: 10}
		require.NoError(t, model.ListAdminWorkspaces(common.RoleRootUser, space.Name, "", page))
		rows := page.Items.([]model.AdminWorkspace)
		require.Len(t, rows, 1)
		require.NoError(t, model.UpdateWorkspaceSettings(common.RoleRootUser, model.WorkspaceMutation{WorkspaceId: space.Id, Name: space.Name, GroupRatios: &ratios, Revision: rows[0].Revision}))
	}
	assert.Equal(t, 1.5, price(teamKey))
	assert.Equal(t, 2.0, price(walletKey))
	setRatios(w, `{"default":0.8}`)
	setRatios(wallet, `{"default":0.6}`)
	assert.Equal(t, 0.8, price(teamKey))
	assert.Equal(t, 0.6, price(walletKey))
	assert.Equal(t, 0.25, price("sk-"+personal.Key))
	setRatios(w, `{"default":0}`)
	assert.Zero(t, price(teamKey))
	setRatios(w, `{}`)
	assert.Equal(t, 1.5, price(teamKey))
	setRatios(wallet, "")
	assert.Equal(t, 2.0, price(walletKey))
}
