package controller

import (
	"crypto/sha256"
	"fmt"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

const workspaceTopUpKey = "workspace_topup_id"

func WorkspaceWalletLedger(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	before, _ := strconv.Atoi(c.Query("before"))
	entries, err := model.WorkspaceLedger(id, c.GetInt("id"), before)
	workspaceResponse(c, entries, err)
}

func workspaceTopUpAccess(c *gin.Context) (int, bool) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiError(c, model.ErrWorkspaceAccess)
		return 0, false
	}
	if !requirePaymentCompliance(c) {
		return 0, false
	}
	if err := model.CheckWorkspaceWalletAccess(model.DB, id, c.GetInt("id")); err != nil {
		workspaceResponse(c, nil, err)
		return 0, false
	}
	return id, true
}

// A distinct route fixes the destination before the shared provider handler
// parses a payment. A missing or malformed workspace never falls back to self.
func WorkspaceCheckout(c *gin.Context) {
	id, ok := workspaceTopUpAccess(c)
	if !ok {
		return
	}
	provider := c.Param("provider")
	var pay, quote gin.HandlerFunc
	switch provider {
	case "epay":
		if isEpayTopUpEnabled() {
			pay, quote = RequestEpay, RequestAmount
		}
	case "stripe":
		if isStripeTopUpEnabled() {
			pay, quote = RequestStripePay, RequestStripeAmount
		}
	case "creem":
		if isCreemWebhookEnabled() {
			pay = RequestCreemPay
		}
	case "waffo":
		if isWaffoTopUpEnabled() {
			pay, quote = RequestWaffoPay, RequestWaffoAmount
		}
	case "waffo-pancake":
		if isWaffoPancakeTopUpEnabled() {
			pay, quote = RequestWaffoPancakePay, RequestWaffoPancakeAmount
		}
	}
	if pay == nil || c.ContentType() != gin.MIMEJSON {
		paymentError(c, common.NewMessage("Unsupported payment channel"))
		return
	}
	c.Set(workspaceTopUpKey, id)
	if strings.HasSuffix(c.FullPath(), "/amount") && quote != nil {
		quote(c)
		return
	}
	var input struct {
		Amount         int    `json:"amount"`
		ProductId      string `json:"product_id"`
		PaymentMethod  string `json:"payment_method"`
		PayMethodIndex *int   `json:"pay_method_index"`
		PayMethodType  string `json:"pay_method_type"`
		PayMethodName  string `json:"pay_method_name"`
	}
	defer common.CleanupBodyStorage(c)
	if !strings.HasSuffix(c.FullPath(), "/pay") || common.UnmarshalBodyReusable(c, &input) != nil {
		paymentError(c, common.NewMessage("Invalid parameters"))
		return
	}
	// Creem selects a fixed product. Waffo must use the bound method index,
	// never a second client-supplied type or name.
	if input.Amount < 0 || input.Amount > common.MaxWalletQuota ||
		(provider != "creem" && input.Amount == 0) || input.PayMethodType != "" || input.PayMethodName != "" {
		paymentError(c, common.NewMessage("Invalid parameters"))
		return
	}
	method := provider
	switch provider {
	case "creem":
		method += "/" + input.ProductId
	case "epay":
		method += "/" + input.PaymentMethod
	case "waffo":
		if input.PayMethodIndex != nil {
			method += "/" + strconv.Itoa(*input.PayMethodIndex)
		}
	}
	if !verifyWorkspaceOperation(c, model.WorkspaceMutation{WorkspaceId: id, Action: "topup", Name: method, Target: input.Amount}) {
		return
	}
	pay(c)
}

func WorkspaceRedeem(c *gin.Context) {
	id, ok := workspaceTopUpAccess(c)
	if !ok {
		return
	}
	var req topUpRequest
	if c.ShouldBindJSON(&req) != nil || req.Key == "" || len(req.Key) > 256 {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(req.Key)))
	if !verifyWorkspaceOperation(c, model.WorkspaceMutation{WorkspaceId: id, Action: "redeem", Name: digest}) {
		return
	}
	amount, err := model.RedeemFor(req.Key, c.GetInt("id"), id)
	if err != nil {
		common.ApiErrorT(c, "Redemption failed, please try again later")
		return
	}
	common.ApiSuccess(c, amount)
}

func validateTopUpDestination(c *gin.Context, uid, credited int) error {
	if id := c.GetInt(workspaceTopUpKey); id > 0 {
		return model.ValidateWorkspaceTopUp(model.DB, id, uid, credited)
	}
	return model.ValidateTopUpQuotaCapacity(uid, credited)
}

func topUpPricingGroup(c *gin.Context, uid int) (string, error) {
	if c.GetInt(workspaceTopUpKey) > 0 {
		return "default", nil
	}
	return model.GetUserGroup(uid, true)
}

func workspaceReturnURL(id int) string {
	return paymentReturnPath("/workspaces?space=" + strconv.Itoa(id))
}
