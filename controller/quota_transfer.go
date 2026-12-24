package controller

import (
	"errors"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
)

func quotaTransferError(c *gin.Context, err error) {
	var message *common.Message
	if errors.As(err, &message) {
		common.ApiError(c, message)
		return
	}
	common.SysError(common.LogText("quota transfer failed: %s", err.Error()))
	common.ApiErrorT(c, "Please try again later.")
}

func GetQuotaTransfers(c *gin.Context) {
	pageInfo := common.GetPageQuery(c)
	transfers, total, err := model.ListQuotaTransfers(c.GetInt("id"), pageInfo)
	if err != nil {
		quotaTransferError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{
		"enabled":   operation_setting.IsQuotaTransferEnabled(),
		"min_quota": operation_setting.GetQuotaTransferSetting().MinQuota,
		"items":     transfers,
		"total":     total,
	})
}

func CreateQuotaTransfer(c *gin.Context) {
	if !operation_setting.IsQuotaTransferEnabled() {
		quotaTransferError(c, model.ErrQuotaTransferDisabled)
		return
	}
	var input model.QuotaTransferRequest
	if c.ShouldBindJSON(&input) != nil || !input.Valid() {
		quotaTransferError(c, model.ErrQuotaTransferInvalid)
		return
	}
	context, err := common.Marshal(input)
	if err != nil {
		quotaTransferError(c, err)
		return
	}
	success := false
	defer func() {
		recordUserSecurityAudit(c, c.GetInt("id"), "quota.transfer", map[string]any{
			"success": success, "transfer_id": input.ID, "id": input.ToUserId, "username": input.ToUsername, "quota": input.Quota,
		})
	}()
	if middleware.RequireSecurityProof(c, service.VerificationOperation{Scope: service.VerificationScopeQuotaTransfer, Context: context}) == nil {
		return
	}
	transfer, err := model.TransferUserQuota(c.GetInt("id"), input)
	if err != nil {
		quotaTransferError(c, err)
		return
	}
	success = true
	common.ApiSuccess(c, transfer)
}
