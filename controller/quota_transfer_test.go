package controller

import (
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func quotaTransferFixture(t *testing.T) (service.AuthIdentity, *model.User, *model.User) {
	t.Helper()
	sender, identity := setupSecurityEnrollmentTest(t)
	payment, transfer := *operation_setting.GetPaymentSetting(), *operation_setting.GetQuotaTransferSetting()
	t.Cleanup(func() {
		*operation_setting.GetPaymentSetting() = payment
		*operation_setting.GetQuotaTransferSetting() = transfer
	})
	operation_setting.GetPaymentSetting().ComplianceConfirmed = true
	operation_setting.GetPaymentSetting().ComplianceTermsVersion = operation_setting.CurrentComplianceTermsVersion
	*operation_setting.GetQuotaTransferSetting() = operation_setting.QuotaTransferSetting{Enabled: true, MinQuota: 1000}
	require.NoError(t, model.DB.AutoMigrate(&model.QuotaTransfer{}))
	require.NoError(t, model.LOG_DB.AutoMigrate(&model.Log{}))
	require.NoError(t, model.DB.Model(sender).Update("quota", 10000).Error)
	recipient := &model.User{Username: "recipient", AffCode: "recipient", Status: common.UserStatusEnabled, Group: "default", AuthVersion: 1, Quota: 500}
	require.NoError(t, model.DB.Create(recipient).Error)
	return identity, sender, recipient
}

func assertStoredQuota(t *testing.T, user *model.User, expected int) {
	t.Helper()
	quota, err := model.GetUserQuota(user.Id, true)
	require.NoError(t, err)
	assert.Equal(t, expected, quota, user.Username)
}

func TestQuotaTransferRequestIsVerifiedAndIdempotent(t *testing.T) {
	identity, sender, recipient := quotaTransferFixture(t)
	input := model.QuotaTransferRequest{ID: "qt_http", ToUserId: recipient.Id, ToUsername: recipient.Username, Quota: 4000}
	body, err := common.Marshal(input)
	require.NoError(t, err)
	operation := service.VerificationOperation{Scope: service.VerificationScopeQuotaTransfer, Context: body}
	requirements, err := service.GetVerificationRequirements(identity, operation.Scope)
	require.NoError(t, err)
	require.Len(t, requirements.Methods, 1)
	assert.Equal(t, service.VerificationMethodPassword, requirements.Methods[0].Method, "accounts without a strong factor confirm with their password")

	send := func(payload, proof string) *httptest.ResponseRecorder {
		return securityEnrollmentRequest("POST", "/api/user/quota_transfers", payload, proof, identity, CreateQuotaTransfer)
	}
	assert.Equal(t, http.StatusForbidden, send(string(body), "").Code)
	proof := issueSecurityEnrollmentProof(t, identity, operation, service.VerificationMethodPassword)
	assert.Equal(t, http.StatusForbidden, send(strings.Replace(string(body), "4000", "9000", 1), proof).Code)
	assertStoredQuota(t, sender, 10000)

	// A retry after a lost response needs a new proof and must not pay twice.
	for range 2 {
		proof = issueSecurityEnrollmentProof(t, identity, operation, service.VerificationMethodPassword)
		response := send(string(body), proof)
		assert.Equal(t, http.StatusOK, response.Code)
		assert.Contains(t, response.Body.String(), `"success":true`)
		assert.Equal(t, http.StatusForbidden, send(string(body), proof).Code, "a proof is valid once")
	}
	assertStoredQuota(t, sender, 6000)
	assertStoredQuota(t, recipient, 4500)
	reused := input
	reused.Quota = 5000
	_, err = model.TransferUserQuota(sender.Id, reused)
	require.ErrorIs(t, err, model.ErrQuotaTransferMismatch)
	_, err = model.TransferUserQuota(recipient.Id, model.QuotaTransferRequest{ID: input.ID, ToUserId: sender.Id, ToUsername: sender.Username, Quota: input.Quota})
	require.ErrorIs(t, err, model.ErrQuotaTransferMismatch)

	var logs []model.Log
	require.NoError(t, model.LOG_DB.Order("id").Find(&logs).Error)
	require.Len(t, logs, 2, "each side gets one log entry")
	assert.Equal(t, sender.Id, logs[0].UserId)
	assert.Contains(t, logs[0].Content, "to user recipient")
	assert.Equal(t, recipient.Id, logs[1].UserId)
	assert.Contains(t, logs[1].Content, "from user enrollment-user")

	for user, expected := range map[int]int64{sender.Id: 1, recipient.Id: 1, recipient.Id + 1: 0} {
		rows, total, err := model.ListQuotaTransfers(user, &common.PageInfo{Page: 1, PageSize: 10})
		require.NoError(t, err)
		assert.Equal(t, expected, total)
		assert.Len(t, rows, int(expected))
	}
	operation_setting.GetPaymentSetting().ComplianceConfirmed = false
	assert.Contains(t, send(string(body), "").Body.String(), model.ErrQuotaTransferDisabled.Error())
}

func TestQuotaTransferRejectionsKeepBalances(t *testing.T) {
	_, sender, recipient := quotaTransferFixture(t)
	disabled := &model.User{Username: "disabled", AffCode: "disabled", Status: common.UserStatusDisabled, AuthVersion: 1}
	deleted := &model.User{Username: "deleted", AffCode: "deleted", Status: common.UserStatusEnabled, AuthVersion: 1}
	full := &model.User{Username: "full", AffCode: "full", Status: common.UserStatusEnabled, AuthVersion: 1}
	require.NoError(t, model.DB.Create([]*model.User{disabled, deleted, full}).Error)
	require.NoError(t, model.DB.Delete(deleted).Error)
	require.NoError(t, model.DB.Model(full).Update("quota", common.MaxWalletQuota-999).Error)
	for _, tc := range []struct {
		name     string
		to       *model.User
		username string
		quota    int
		err      error
	}{
		{"self", sender, sender.Username, 1000, model.ErrQuotaTransferSelf},
		{"username of another account", recipient, "disabled", 1000, model.ErrQuotaTransferRecipient},
		{"disabled recipient", disabled, "disabled", 1000, model.ErrQuotaTransferRecipient},
		{"deleted recipient", deleted, "deleted", 1000, model.ErrQuotaTransferRecipient},
		{"more than the balance", recipient, "recipient", 10001, model.ErrQuotaTransferBalance},
		{"negative amount", recipient, "recipient", -1000, model.ErrQuotaTransferInvalid},
		{"amount beyond the wallet limit", recipient, "recipient", math.MaxInt64, model.ErrQuotaTransferInvalid},
		{"below the minimum", recipient, "recipient", 999, nil},
		{"recipient wallet limit", full, "full", 1000, model.ErrQuotaTransferLimit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := model.TransferUserQuota(sender.Id, model.QuotaTransferRequest{ID: "qt_rejected", ToUserId: tc.to.Id, ToUsername: tc.username, Quota: tc.quota})
			require.Error(t, err)
			if tc.err != nil {
				require.ErrorIs(t, err, tc.err)
			}
		})
	}
	for _, value := range []string{"0", "-1", "1.5", "", "9007199254740992"} {
		require.Error(t, operation_setting.ValidateQuotaOption("quota_transfer_setting.min_quota", value), value)
	}
	require.NoError(t, operation_setting.ValidateQuotaOption("quota_transfer_setting.min_quota", "1"))
	assertStoredQuota(t, sender, 10000)
	assertStoredQuota(t, recipient, 500)
	var count int64
	require.NoError(t, model.DB.Model(&model.QuotaTransfer{}).Count(&count).Error)
	assert.Zero(t, count)
}

func TestConcurrentQuotaTransfersNeverOverspend(t *testing.T) {
	_, sender, recipient := quotaTransferFixture(t)
	require.NoError(t, model.DB.Model(recipient).Update("quota", 10000).Error)
	start := make(chan struct{})
	var wg sync.WaitGroup
	var mu sync.Mutex
	sent := map[int]int{}
	for i := range 16 {
		from, to := sender, recipient
		if i%2 == 1 {
			from, to = recipient, sender
		}
		wg.Go(func() {
			<-start
			_, err := model.TransferUserQuota(from.Id, model.QuotaTransferRequest{ID: fmt.Sprintf("qt_concurrent_%d", i), ToUserId: to.Id, ToUsername: to.Username, Quota: 6000})
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				sent[from.Id] += 6000
				return
			}
			assert.ErrorIs(t, err, model.ErrQuotaTransferBalance)
		})
	}
	close(start)
	wg.Wait()
	assert.NotEmpty(t, sent)
	net := sent[recipient.Id] - sent[sender.Id]
	assertStoredQuota(t, sender, 10000+net)
	assertStoredQuota(t, recipient, 10000-net)
	assert.LessOrEqual(t, -10000, net)
	assert.GreaterOrEqual(t, 10000, net)
}

func TestQuotaTransferRespectsCachedReservations(t *testing.T) {
	_, sender, recipient := quotaTransferFixture(t)
	oldClient := common.RDB
	common.RDB = redis.NewClient(&redis.Options{Addr: miniredis.RunT(t).Addr(), MaxRetries: -1})
	common.RedisEnabled = true
	t.Cleanup(func() { _ = common.RDB.Close(); common.RDB = oldClient; common.RedisEnabled = false })
	assertCachedQuota := func(user *model.User, expected int) {
		t.Helper()
		quota, err := model.GetUserQuota(user.Id, false)
		require.NoError(t, err)
		assert.Equal(t, expected, quota, user.Username)
	}
	assertCachedQuota(sender, 10000)
	assertCachedQuota(recipient, 500)
	// A relay deduction still queued for the database only shows in the cache.
	require.NoError(t, common.RDB.HIncrBy(t.Context(), fmt.Sprintf("user:%d", sender.Id), "Quota", -7000).Err())
	input := model.QuotaTransferRequest{ID: "qt_cached", ToUserId: recipient.Id, ToUsername: recipient.Username, Quota: 3001}
	_, err := model.TransferUserQuota(sender.Id, input)
	require.ErrorIs(t, err, model.ErrQuotaTransferBalance)
	assertStoredQuota(t, sender, 10000)

	input.Quota, input.ToUsername = 2000, "someone-else"
	_, err = model.TransferUserQuota(sender.Id, input)
	require.ErrorIs(t, err, model.ErrQuotaTransferRecipient)
	assertCachedQuota(sender, 3000)

	input.ToUsername = recipient.Username
	_, err = model.TransferUserQuota(sender.Id, input)
	require.NoError(t, err)
	assertCachedQuota(sender, 1000)
	assertCachedQuota(recipient, 2500)
	assertStoredQuota(t, sender, 8000)
	assertStoredQuota(t, recipient, 2500)
}

func TestWalletRequestsReserveQuotaWhileTransfersAreEnabled(t *testing.T) {
	_, sender, _ := quotaTransferFixture(t)
	require.NoError(t, model.DB.Model(sender).Update("quota", common.MaxQuota).Error)
	for _, tc := range []struct {
		enabled  bool
		reserved int
	}{{true, 700}, {false, 0}} {
		operation_setting.GetQuotaTransferSetting().Enabled = tc.enabled
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest("POST", "/v1/chat/completions", nil)
		info := &relaycommon.RelayInfo{UserId: sender.Id, IsPlayground: true, TokenUnlimited: true}
		info.UserSetting.BillingPreference = "wallet_only"
		require.Nil(t, service.PreConsumeBilling(c, 700, info))
		assert.Equal(t, tc.reserved, info.FinalPreConsumedQuota)
	}
}
