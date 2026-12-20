package service

import (
	"errors"
	"net/http"
	"sync"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/bytedance/gopkg/util/gopool"
	"github.com/gin-gonic/gin"
)

const BillingSourceWorkspace = "workspace"

// Workspace keys have no independent wallet. The ledger updates the member
// and the shared subscription together, including on retries and refunds.
type workspaceBilling struct {
	mu       sync.Mutex
	charge   model.WorkspaceCharge
	reserved int
	realtime int
	finished bool
	lang     string
}

func workspaceCharge(info *relaycommon.RelayInfo) model.WorkspaceCharge {
	return model.WorkspaceCharge{WorkspaceId: info.WorkspaceId, RequestId: info.RequestId, UserId: info.UserId, TokenId: info.TokenId, Model: info.OriginModelName}
}

func (s *workspaceBilling) reserve(target int) error {
	if s.finished {
		return model.ErrWorkspaceAccess
	}
	if target <= s.reserved && s.reserved >= 0 {
		return nil
	}
	_, err := model.AdjustWorkspaceCharge(s.charge, int64(target), model.WorkspaceReserve)
	if err != nil {
		if errors.Is(err, model.ErrWorkspaceLimit) || errors.Is(err, model.ErrWorkspaceSeats) || errors.Is(err, model.ErrWorkspaceAccess) {
			return types.NewErrorWithStatusCode(errors.New(i18n.Translate(s.lang, i18n.MsgWorkspaceLimit)), types.ErrorCodeInsufficientUserQuota, http.StatusForbidden, types.ErrOptionWithSkipRetry())
		}
		return types.NewError(err, types.ErrorCodeUpdateDataError, types.ErrOptionWithSkipRetry())
	}
	s.reserved = target
	return nil
}

func (s *workspaceBilling) Reserve(target int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reserve(target)
}

func (s *workspaceBilling) ReserveBeforeSubmit(target int) error { return s.Reserve(target) }

func (s *workspaceBilling) GetPreConsumedQuota() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reserved
}

func (s *workspaceBilling) NeedsRefund() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.finished
}

func (s *workspaceBilling) Settle(actual int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.finished {
		return nil
	}
	if err := settleWorkspace(s.charge, actual, model.WorkspaceSettle); err != nil {
		return err
	}
	s.finished = true
	return nil
}

func (s *workspaceBilling) Refund(c *gin.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.finished {
		return
	}
	if err := refundWithRetry(func() error { return settleWorkspace(s.charge, 0, model.WorkspaceRefund) }); err != nil {
		common.SysError(common.LogText("workspace refund failed for request %s", s.charge.RequestId))
		return
	}
	s.finished = true
}

func settleWorkspace(charge model.WorkspaceCharge, amount int, action string) error {
	alerts, err := model.AdjustWorkspaceCharge(charge, int64(amount), action)
	if err != nil {
		return err
	}
	for _, alert := range alerts {
		gopool.Go(func() { notifyWorkspaceLimit(alert) })
	}
	return nil
}

func notifyWorkspaceLimit(alert model.WorkspaceAlert) {
	recipients := model.DB.Model(&model.WorkspaceMember{}).Select("user_id").Where("workspace_id = ? AND disabled = ?", alert.WorkspaceId, false)
	if alert.Period == "subscription" {
		recipients = recipients.Where("role IN ?", []string{model.WorkspaceOwner, model.WorkspaceAdmin})
	} else {
		recipients = recipients.Where("user_id = ?", alert.UserId)
	}
	var users []model.User
	if err := model.DB.Where("id IN (?) AND status = ?", recipients, common.UserStatusEnabled).Find(&users).Error; err != nil {
		return
	}
	for _, user := range users {
		settings := user.GetSetting()
		title := i18n.Translate(settings.Language, i18n.MsgWorkspaceNotice)
		periodKey := map[string]string{"daily": i18n.MsgWorkspaceDaily, "weekly": i18n.MsgWorkspaceWeekly, "monthly": i18n.MsgWorkspaceMonthly, "subscription": i18n.MsgWorkspaceSubscription}[alert.Period]
		content := i18n.Translate(settings.Language, i18n.MsgWorkspaceNoticeBody, map[string]any{"ID": alert.WorkspaceId, "Period": i18n.Translate(settings.Language, periodKey), "Percent": alert.Percent})
		if err := NotifyUser(user.Id, user.Email, settings, dto.NewNotify("workspace_quota", title, content, nil)); err != nil {
			common.SysError(common.LogText("workspace quota notification failed for member %d", user.Id))
		}
	}
}
