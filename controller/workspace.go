package controller

import (
	"errors"
	"html"
	"math"
	"net/mail"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/gin-gonic/gin"
)

func workspaceResponse(c *gin.Context, data any, err error) {
	if err == nil {
		common.ApiSuccess(c, data)
		return
	}
	var message *common.Message
	if !errors.As(err, &message) {
		common.ApiErrorT(c, "Please try again later.")
		return
	}
	common.ApiError(c, message)
}

func ListWorkspaces(c *gin.Context) {
	ws, err := model.ListWorkspaces(c.GetInt("id"))
	workspaceResponse(c, ws, err)
}

func WorkspaceDetails(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	w, err := model.GetWorkspace(id, c.GetInt("id"))
	if err == nil {
		group := w.BillingGroup
		for name := range service.GetUserUsableGroups(group) {
			if w.Me.AllowsGroup(name) && service.IsUserSelectableGroup(group, name) {
				w.Groups = append(w.Groups, name)
			}
		}
		slices.Sort(w.Groups)
	}
	workspaceResponse(c, w, err)
}

func WorkspaceHistory(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	before, _ := strconv.Atoi(c.Query("before"))
	history, err := model.WorkspaceHistory(id, c.GetInt("id"), before)
	workspaceResponse(c, history, err)
}

func GetWorkspaceKey(c *gin.Context) {
	workspaceID, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		common.ApiError(c, model.ErrWorkspaceAccess)
		return
	}
	keyID, err := strconv.Atoi(c.Param("key_id"))
	if err != nil {
		common.ApiError(c, model.ErrWorkspaceAccess)
		return
	}
	key, err := model.GetWorkspaceKey(workspaceID, c.GetInt("id"), keyID)
	recordUserSecurityAudit(c, c.GetInt("id"), "token.key_view", map[string]any{
		"id":           keyID,
		"workspace_id": workspaceID,
		"success":      err == nil,
	})
	workspaceResponse(c, gin.H{"key": key}, err)
}

func CreateWorkspace(c *gin.Context) {
	var req struct {
		Name string `json:"name"`
	}
	if c.ShouldBindJSON(&req) != nil {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	ws, err := model.CreateWorkspace(c.GetInt("id"), req.Name)
	workspaceResponse(c, ws, err)
}

func AcceptWorkspaceInvite(c *gin.Context) {
	var req struct {
		Code string `json:"code"`
	}
	if c.ShouldBindJSON(&req) != nil {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	id, err := model.AcceptWorkspaceInvite(c.GetInt("id"), req.Code)
	workspaceResponse(c, gin.H{"id": id}, err)
}

func verifyWorkspaceOperation(c *gin.Context, op model.WorkspaceMutation) bool {
	if _, ok := middleware.GetSessionAuthIdentity(c); !ok || op.WorkspaceId <= 0 {
		common.ApiError(c, model.ErrWorkspaceAccess)
		return false
	}
	payload, err := common.Marshal(op)
	if err != nil {
		common.ApiErrorT(c, "Invalid parameters")
		return false
	}
	return middleware.RequireSecurityProof(c, service.VerificationOperation{Scope: service.VerificationScopeWorkspace, Context: payload}) != nil
}

func workspacePaymentProof(c *gin.Context, id int, plan *model.SubscriptionPlan, method string) bool {
	return verifyWorkspaceOperation(c, model.WorkspaceMutation{WorkspaceId: id, Action: "pay", Target: plan.Id, Name: method, Price: plan.PriceAmount})
}

func validateSubscriptionPurchase(c *gin.Context, p *model.SubscriptionPlan, id int, method string) (string, bool) {
	uid := c.GetInt("id")
	if id != 0 {
		if !workspacePaymentProof(c, id, p, method) {
			return "", false
		}
		if err := model.CheckWorkspacePurchase(model.DB, id, uid, p); err != nil {
			workspaceResponse(c, nil, err)
			return "", false
		}
		snapshot, err := common.Marshal(p)
		if err != nil {
			common.ApiErrorT(c, "Failed to create order")
			return "", false
		}
		return string(snapshot), true
	}
	if p.WorkspaceSeats != 0 {
		common.ApiError(c, model.ErrWorkspaceAccess)
		return "", false
	}
	if p.MaxPurchasePerUser > 0 {
		count, err := model.CountUserSubscriptionsByPlan(uid, p.Id)
		if err != nil {
			common.ApiError(c, err)
			return "", false
		}
		if count >= int64(p.MaxPurchasePerUser) {
			common.ApiErrorT(c, "Purchase limit for this plan has been reached")
			return "", false
		}
	}
	return "", true
}

func ManageWorkspace(c *gin.Context) {
	var op model.WorkspaceMutation
	if c.ShouldBindJSON(&op) != nil || op.WorkspaceId <= 0 {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	if !verifyWorkspaceOperation(c, op) {
		return
	}
	uid, id := c.GetInt("id"), op.WorkspaceId
	var err error
	var result any
	switch op.Action {
	case "key":
		w, e := model.GetWorkspace(id, uid)
		if e != nil || !service.IsUserSelectableGroup(w.BillingGroup, op.Group) {
			common.ApiError(c, model.ErrWorkspaceAccess)
			return
		}
		var key string
		key, err = model.CreateWorkspaceKey(id, uid, op.Name, op.Group)
		result = gin.H{"key": key}
	case "delete_key":
		err = model.RevokeWorkspaceKey(id, uid, op.Target)
	case "invite":
		email := strings.TrimSpace(op.Name)
		if email != "" {
			addr, e := mail.ParseAddress(email)
			if e != nil || addr.Address != email || len(email) > 254 {
				common.ApiErrorT(c, "Invalid email address")
				return
			}
		}
		var inv *model.WorkspaceInvite
		var code string
		inv, code, err = model.CreateWorkspaceInvite(id, uid, email)
		if err == nil {
			result = gin.H{"code": code}
			if email != "" {
				base, e := url.Parse(system_setting.ServerAddress)
				if e != nil || base.Scheme != "https" || base.Host == "" {
					err = errors.New("invalid server address")
				} else {
					base.Path, base.RawQuery, base.Fragment = "/join-workspace", "", code
					err = common.SendEmail(i18n.T(c, i18n.MsgWorkspaceInvitation), email, i18n.T(c, i18n.MsgWorkspaceInviteBody, map[string]any{"Link": html.EscapeString(base.String())}))
				}
				result = nil
				if err != nil {
					model.DB.Delete(inv)
					err = common.NewMessage("Failed to send email")
				}
			}
		}
	case "update", "remove", "close", "revoke", "billing":
		err = op.Apply(uid)
	default:
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	model.RecordOperationAuditLog(uid, c.GetInt("role"), "Workspace operation", c.ClientIP(), "workspace."+op.Action, map[string]any{"workspace_id": id, "target": op.Target, "success": err == nil}, nil, &model.AuditRequestInfo{Status: 200, Success: err == nil, Method: c.Request.Method, Route: c.FullPath()}, c)
	workspaceResponse(c, result, err)
}

func AdminListWorkspaces(c *gin.Context) {
	page := common.GetPageQuery(c)
	if page.Page < 1 || page.PageSize < 1 || page.Page-1 > math.MaxInt/page.PageSize {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	err := model.ListAdminWorkspaces(c.GetInt("role"), c.Query("keyword"), c.Query("status"), page)
	workspaceResponse(c, page, err)
}

func AdminUpdateWorkspace(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	var op model.WorkspaceMutation
	if err != nil || id <= 0 || c.ShouldBindJSON(&op) != nil || op.WorkspaceId != id || op.Action != "admin_update" {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	if !verifyWorkspaceOperation(c, op) {
		return
	}
	err = model.UpdateWorkspaceSettings(c.GetInt("role"), op)
	if err == nil {
		recordManageAudit(c, "workspace.admin_update", map[string]any{"workspace_id": id})
	}
	workspaceResponse(c, nil, err)
}
