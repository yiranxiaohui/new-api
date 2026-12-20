package model

import (
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// Everything needed to settle a long stream or an asynchronous task stays
// bound to its original subscription and calendar periods, even after removal.
type WorkspaceCharge struct {
	Id             int    `json:"id"`
	WorkspaceId    int    `json:"workspace_id" gorm:"index:idx_ws_history,priority:1"`
	UserId         int    `json:"user_id" gorm:"index:idx_ws_history,priority:2"`
	TokenId        int    `json:"token_id"`
	Model          string `json:"model" gorm:"type:text"`
	RequestId      string `json:"request_id" gorm:"size:96;uniqueIndex"`
	SubscriptionId int    `json:"subscription_id"`
	Cycle          int64  `json:"-"`
	Daily          int64  `json:"-"`
	Weekly         int64  `json:"-"`
	Monthly        int64  `json:"-"`
	Quota          int64  `json:"quota"`
	Actual         int64  `json:"actual"`
	Status         string `json:"status" gorm:"size:16"`
	CreatedAt      int64  `json:"created_at" gorm:"index:idx_ws_history,priority:3"`
}

const (
	WorkspaceReserve = "reserved"
	WorkspaceSettle  = "settled"
	WorkspaceRefund  = "refunded"
)

// Used includes reservations. Spent and alerts only track settled charges.
type WorkspaceBudget struct {
	Bucket   string `gorm:"size:112;primaryKey"`
	Used     int64
	Spent    int64
	Notified int
}

type WorkspaceAlert struct {
	WorkspaceId int
	UserId      int
	Period      string
	Percent     int
}

var workspaceZone = time.FixedZone("UTC+8", 8*3600)

func (s WorkspaceSubscription) cycleAt(now int64) (int64, int64) {
	base := s.StartTime
	if s.ResetPeriod == SubscriptionResetCustom && s.ResetSeconds > 0 {
		base += max(0, now-base) / s.ResetSeconds * s.ResetSeconds
		if s.ResetSeconds >= s.EndTime-base {
			return base, 0
		}
		return base, base + s.ResetSeconds
	}
	p := &SubscriptionPlan{QuotaResetPeriod: s.ResetPeriod}
	for {
		next := calcNextResetTime(time.Unix(base, 0).In(workspaceZone), p, s.EndTime)
		if next <= base || next > now {
			return base, next
		}
		base = next
	}
}

func (c WorkspaceCharge) buckets() []string {
	t := time.Unix(c.CreatedAt, 0).In(workspaceZone)
	day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, workspaceZone)
	week := day.AddDate(0, 0, -(int(t.Weekday())+6)%7)
	month := time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, workspaceZone)
	prefix := fmt.Sprintf("%d/%d/", c.WorkspaceId, c.UserId)
	return []string{fmt.Sprintf("s/%d/%d", c.SubscriptionId, c.Cycle), prefix + fmt.Sprint("d/", day.Unix()), prefix + fmt.Sprint("w/", week.Unix()), prefix + fmt.Sprint("m/", month.Unix())}
}

func workspaceBudgets(tx *gorm.DB, keys []string) (map[string]WorkspaceBudget, error) {
	budgets := make(map[string]WorkspaceBudget, len(keys))
	for chunk := 0; chunk < len(keys); chunk += 500 {
		var rows []WorkspaceBudget
		if err := tx.Where("bucket IN ?", keys[chunk:min(len(keys), chunk+500)]).Find(&rows).Error; err != nil {
			return nil, err
		}
		for _, b := range rows {
			budgets[b.Bucket] = b
		}
	}
	return budgets, nil
}

// AdjustWorkspaceCharge takes an absolute target. Retries cannot double-charge,
// and late settlement cannot debit the next billing period or a personal wallet.
func AdjustWorkspaceCharge(input WorkspaceCharge, target int64, action string) ([]WorkspaceAlert, error) {
	if input.WorkspaceId <= 0 || input.UserId <= 0 || input.TokenId <= 0 || input.RequestId == "" || len(input.RequestId) > 96 || target < 0 || target > math.MaxInt32 {
		return nil, ErrWorkspaceAccess
	}
	if action != WorkspaceReserve && action != WorkspaceSettle && action != WorkspaceRefund {
		return nil, ErrWorkspaceAccess
	}
	var alerts []WorkspaceAlert
	err := DB.Transaction(func(tx *gorm.DB) error {
		// Closing a workspace blocks reservations without stranding in-flight charges.
		w, err := workspaceForUpdate(tx, input.WorkspaceId)
		if err != nil {
			return err
		}
		if w.Closed && action == WorkspaceReserve {
			return ErrWorkspaceAccess
		}
		var charge WorkspaceCharge
		q := tx.Where("request_id = ?", input.RequestId).Limit(1).Find(&charge)
		if q.Error != nil {
			return q.Error
		}
		now := common.GetTimestamp()
		var sub WorkspaceSubscription
		if q.RowsAffected == 0 {
			if action != WorkspaceReserve {
				return ErrWorkspaceAccess
			}
			active, err := activeWorkspaceSubscription(tx, input.WorkspaceId, now)
			if err != nil {
				return err
			}
			sub = *active
			charge = WorkspaceCharge{WorkspaceId: input.WorkspaceId, UserId: input.UserId, TokenId: input.TokenId, Model: input.Model, RequestId: input.RequestId, SubscriptionId: sub.Id, CreatedAt: now}
			charge.Cycle, _ = sub.cycleAt(now)
		} else {
			if charge.WorkspaceId != input.WorkspaceId || charge.UserId != input.UserId || charge.TokenId != input.TokenId {
				return ErrWorkspaceAccess
			}
			if charge.Status == WorkspaceSettle && action == WorkspaceSettle && charge.Actual == target {
				return nil
			}
			if charge.Status == WorkspaceRefund {
				if action == WorkspaceRefund {
					return nil
				}
				return ErrWorkspaceAccess
			}
			if action == WorkspaceReserve && charge.Status != WorkspaceReserve {
				return ErrWorkspaceAccess
			}
			if err := tx.First(&sub, charge.SubscriptionId).Error; err != nil {
				return err
			}
		}
		if action == WorkspaceReserve {
			member, err := workspaceMember(tx, charge.WorkspaceId, charge.UserId)
			if err != nil {
				return err
			}
			var token Token
			if err := tx.Where("id = ? AND workspace_id = ? AND user_id = ? AND status = ?", charge.TokenId, charge.WorkspaceId, charge.UserId, common.TokenStatusEnabled).First(&token).Error; err != nil || !member.AllowsGroup(token.Group) {
				return ErrWorkspaceAccess
			}
			if !sub.withinWindow(now) || sub.EndTime <= now || target < charge.Quota {
				return ErrWorkspaceLimit
			}
			charge.Daily, charge.Weekly, charge.Monthly = member.Daily, member.Weekly, member.Monthly
		}
		if action == WorkspaceRefund {
			target = 0
		}
		keys := charge.buckets()
		budgets, err := workspaceBudgets(tx, keys)
		if err != nil {
			return err
		}
		limits := [4]int64{sub.AmountTotal, charge.Daily, charge.Weekly, charge.Monthly}
		amount := target
		for i, k := range keys {
			limit := limits[i]
			if limit == 0 {
				limit = common.MaxWalletQuota
			}
			b := budgets[k]
			if b.Used < charge.Quota {
				return errors.New("invalid workspace reservation")
			}
			available := max(0, limit-(b.Used-charge.Quota))
			if action == WorkspaceReserve && (target > available || available == 0) {
				return ErrWorkspaceLimit
			}
			// As with personal subscriptions, cap an unforeseen final overrun and
			// retain the actual cost in the ledger for reconciliation.
			amount = min(amount, max(charge.Quota, available))
		}
		for i, k := range keys {
			b := budgets[k]
			b.Bucket = k
			b.Used += amount - charge.Quota
			if charge.Status == WorkspaceSettle {
				b.Spent -= charge.Quota
			}
			if action == WorkspaceSettle {
				b.Spent += amount
			}
			if b.Spent < 0 || b.Spent > b.Used {
				return errors.New("invalid workspace balance")
			}
			if action == WorkspaceSettle && limits[i] > 0 && b.Spent*100 >= limits[i]*80 {
				threshold := 80
				if b.Spent >= limits[i] {
					threshold = 100
				}
				if threshold > b.Notified {
					b.Notified = threshold
					alerts = append(alerts, WorkspaceAlert{WorkspaceId: charge.WorkspaceId, UserId: charge.UserId, Period: [4]string{"subscription", "daily", "weekly", "monthly"}[i], Percent: threshold})
				}
			}
			if err := tx.Save(&b).Error; err != nil {
				return err
			}
		}
		charge.Quota, charge.Actual, charge.Status = amount, target, action
		return tx.Save(&charge).Error
	})
	if err != nil {
		return nil, err
	}
	return alerts, nil
}

type WorkspaceSummary struct {
	Workspace
	Me            WorkspaceMember         `json:"me"`
	Members       []WorkspaceMember       `json:"members"`
	Invites       []WorkspaceInvite       `json:"invites"`
	Subscriptions []WorkspaceSubscription `json:"subscriptions"`
	Keys          []Token                 `json:"keys"`
	Groups        []string                `json:"groups"`
}

func GetWorkspace(id, uid int) (*WorkspaceSummary, error) {
	actor, err := workspaceMember(DB, id, uid)
	if err != nil {
		return nil, err
	}
	w := &WorkspaceSummary{}
	if err := DB.Where("id = ? AND closed = ?", id, false).First(&w.Workspace).Error; err != nil {
		return nil, ErrWorkspaceAccess
	}
	now := common.GetTimestamp()
	if err := DB.Where("workspace_id = ? AND end_time > ?", id, now).Order("start_time").Find(&w.Subscriptions).Error; err != nil {
		return nil, err
	}
	if actor.CanManage() {
		if err := DB.Where("workspace_id = ? AND expires_at > ?", id, now).Order("id desc").Find(&w.Invites).Error; err != nil {
			return nil, err
		}
		if err := DB.Where("workspace_id = ?", id).Order("id").Find(&w.Members).Error; err != nil {
			return nil, err
		}
	} else {
		w.Members = []WorkspaceMember{*actor}
	}
	var keys []string
	var active string
	if len(w.Subscriptions) > 0 && w.Subscriptions[0].StartTime <= now {
		s := &w.Subscriptions[0]
		var base int64
		base, s.NextResetTime = s.cycleAt(now)
		active = fmt.Sprintf("s/%d/%d", s.Id, base)
		keys = append(keys, active)
	}
	var ids []int
	for _, m := range w.Members {
		ids = append(ids, m.UserId)
		keys = append(keys, WorkspaceCharge{WorkspaceId: id, UserId: m.UserId, CreatedAt: now}.buckets()[1:]...)
	}
	values, err := workspaceBudgets(DB, keys)
	if err != nil {
		return nil, err
	}
	if active != "" {
		w.Subscriptions[0].AmountUsed = values[active].Used
	}
	names := map[int]string{}
	for i := 0; i < len(ids); i += 500 {
		var users []User
		if err := DB.Select("id", "username").Where("id IN ?", ids[i:min(i+500, len(ids))]).Find(&users).Error; err != nil {
			return nil, err
		}
		for _, u := range users {
			names[u.Id] = u.Username
		}
	}
	for i := range w.Members {
		member := &w.Members[i]
		member.Username = names[member.UserId]
		charge := WorkspaceCharge{WorkspaceId: id, UserId: member.UserId, CreatedAt: now}
		for j, k := range charge.buckets()[1:] {
			member.Used[j] = values[k].Used
		}
		if member.UserId == uid {
			w.Me = *member
		}
	}
	err = DB.Select("Id", "Name", "CreatedTime", "Group").Where("workspace_id = ? AND user_id = ?", id, uid).Order("id desc").Find(&w.Keys).Error
	return w, err
}

func WorkspaceHistory(id, uid, before int) ([]WorkspaceCharge, error) {
	m, err := workspaceMember(DB, id, uid)
	if err != nil {
		return nil, err
	}
	q := DB.Where("workspace_id = ?", id)
	if !m.CanManage() {
		q = q.Where("user_id = ?", uid)
	}
	if before > 0 {
		q = q.Where("id < ?", before)
	}
	var history []WorkspaceCharge
	err = q.Order("id desc").Limit(50).Find(&history).Error
	return history, err
}
