package model

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"gorm.io/gorm"
)

const (
	WorkspaceOwner      = "owner"
	WorkspaceAdmin      = "admin"
	WorkspaceMemberRole = "member"
)

var (
	ErrWorkspaceAccess = common.NewMessage("Access denied")
	ErrWorkspaceSeats  = common.NewMessage("Check the workspace subscription and seat limit")
	ErrWorkspaceInvite = common.NewMessage("This invitation is invalid or expired")
	ErrWorkspaceLimit  = common.NewMessage("Workspace or member quota exhausted")
)

type Workspace struct {
	// Only site administrators may inspect or change these billing overrides.
	GroupRatios       string `json:"-" gorm:"type:text"`
	WalletQuota       int64  `json:"wallet_quota" gorm:"not null;default:0"`
	WalletReserved    int64  `json:"wallet_reserved" gorm:"not null;default:0"`
	BillingPreference string `json:"billing_preference" gorm:"size:32;not null;default:subscription_first"`
	Id                int    `json:"id"`
	Name              string `json:"name" gorm:"size:80;not null"`
	OwnerId           int    `json:"owner_id" gorm:"index"`
	Closed            bool   `json:"-"`
	CreatedAt         int64  `json:"created_at"`
}

type WorkspaceLimits struct {
	Daily       int64  `json:"daily"`
	Weekly      int64  `json:"weekly"`
	Monthly     int64  `json:"monthly"`
	RPM         int    `json:"rpm"`
	Concurrency int    `json:"concurrency"`
	Models      string `json:"models" gorm:"type:text"`
	Groups      string `json:"groups" gorm:"type:text"`
}

type WorkspaceMember struct {
	Id              int    `json:"id"`
	WorkspaceId     int    `json:"workspace_id" gorm:"uniqueIndex:idx_workspace_user"`
	UserId          int    `json:"user_id" gorm:"uniqueIndex:idx_workspace_user;index"`
	Role            string `json:"role" gorm:"size:16"`
	Disabled        bool   `json:"disabled"`
	WorkspaceLimits `gorm:"embedded"`
	Username        string   `json:"username" gorm:"-"`
	Used            [3]int64 `json:"used" gorm:"-"`
}

func (m WorkspaceMember) CanManage() bool {
	return !m.Disabled && (m.Role == WorkspaceOwner || m.Role == WorkspaceAdmin)
}

type WorkspaceInvite struct {
	Id          int    `json:"id"`
	WorkspaceId int    `json:"workspace_id" gorm:"index"`
	InvitedBy   int    `json:"-"`
	Digest      string `json:"-" gorm:"size:64;uniqueIndex"`
	Email       string `json:"email" gorm:"size:320"`
	ExpiresAt   int64  `json:"expires_at"`
}

type WorkspaceSubscription struct {
	Id             int    `json:"id"`
	WorkspaceId    int    `json:"workspace_id" gorm:"index:idx_workspace_period"`
	PlanId         int    `json:"plan_id" gorm:"index"`
	Title          string `json:"title"`
	Seats          int    `json:"seats"`
	UserGroup      string `json:"user_group"`
	AmountTotal    int64  `json:"amount_total"`
	StartTime      int64  `json:"start_time"`
	EndTime        int64  `json:"end_time" gorm:"index:idx_workspace_period"`
	ResetPeriod    string `json:"reset_period"`
	ResetSeconds   int64  `json:"reset_seconds"`
	WindowStart    string `json:"window_start"`
	WindowEnd      string `json:"window_end"`
	WindowTimezone string `json:"window_timezone"`
	AmountUsed     int64  `json:"amount_used" gorm:"-"`
	NextResetTime  int64  `json:"next_reset_time" gorm:"-"`
}

func (s WorkspaceSubscription) withinWindow(now int64) bool {
	p := SubscriptionPlan{UsageWindowStart: s.WindowStart, UsageWindowEnd: s.WindowEnd, UsageWindowTimezone: s.WindowTimezone}
	return p.IsWithinUsageWindow(time.Unix(now, 0))
}

// Serialize changes to seats, membership and quota across gateway instances.
// SQLite needs a writer before reading any balance, as it has no FOR UPDATE.
func lockWorkspace(tx *gorm.DB, id int) (*Workspace, error) {
	w, err := workspaceForUpdate(tx, id)
	if err != nil {
		return nil, err
	}
	if w.Closed {
		return nil, ErrWorkspaceAccess
	}
	return w, nil
}

func workspaceForUpdate(tx *gorm.DB, id int) (*Workspace, error) {
	if id <= 0 {
		return nil, ErrWorkspaceAccess
	}
	if common.UsingMainDatabase(common.DatabaseTypeSQLite) {
		if err := tx.Model(&Workspace{}).Where("id = ?", id).UpdateColumn("closed", gorm.Expr("closed")).Error; err != nil {
			return nil, err
		}
	}
	var w Workspace
	if err := lockForUpdate(tx).First(&w, id).Error; err != nil {
		return nil, err
	}
	return &w, nil
}

func workspaceMember(tx *gorm.DB, id, uid int) (*WorkspaceMember, error) {
	var m WorkspaceMember
	if err := tx.Where("workspace_id = ? AND user_id = ? AND disabled = ?", id, uid, false).First(&m).Error; err != nil {
		return nil, ErrWorkspaceAccess
	}
	return &m, nil
}

func validWorkspaceName(name string) bool {
	return name != "" && len([]rune(name)) <= 80 && !strings.ContainsRune(name, '\x00')
}

func CreateWorkspace(uid int, name string) (*Workspace, error) {
	name = strings.TrimSpace(name)
	if uid <= 0 || !validWorkspaceName(name) {
		return nil, common.NewMessage("Invalid parameters")
	}
	w := &Workspace{Name: name, OwnerId: uid}
	err := DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(w).Error; err != nil {
			return err
		}
		return tx.Create(&WorkspaceMember{WorkspaceId: w.Id, UserId: uid, Role: WorkspaceOwner}).Error
	})
	return w, err
}

func ListWorkspaces(uid int) ([]Workspace, error) {
	var list []Workspace
	ids := DB.Model(&WorkspaceMember{}).Select("workspace_id").Where("user_id = ? AND disabled = ?", uid, false)
	err := DB.Where("id IN (?) AND closed = ?", ids, false).Order("id").Find(&list).Error
	return list, err
}

func activeWorkspaceSubscription(tx *gorm.DB, id int, now int64) (*WorkspaceSubscription, error) {
	var s WorkspaceSubscription
	result := tx.Where("workspace_id = ? AND start_time <= ? AND end_time > ?", id, now, now).Order("id").Limit(1).Find(&s)
	if result.Error != nil || result.RowsAffected == 0 {
		return nil, result.Error
	}
	return &s, nil
}

func checkWorkspaceSeats(tx *gorm.DB, id, extra, seats int) error {
	var n int64
	if err := tx.Model(&WorkspaceMember{}).Where("workspace_id = ?", id).Count(&n).Error; err != nil {
		return err
	}
	if n+int64(extra) > int64(seats) {
		return ErrWorkspaceSeats
	}
	return nil
}

func canInvite(tx *gorm.DB, id int, now int64) error {
	// Do not admit a seat that would exceed a queued renewal.
	var plans []WorkspaceSubscription
	if err := tx.Where("workspace_id = ? AND end_time > ?", id, now).Order("start_time").Find(&plans).Error; err != nil {
		return err
	}
	seats := math.MaxInt
	if len(plans) == 0 || plans[0].StartTime > now {
		var w Workspace
		if err := tx.First(&w, id).Error; err != nil {
			return err
		}
		if w.WalletQuota <= 0 {
			return ErrWorkspaceSeats
		}
	}
	for _, s := range plans {
		seats = min(seats, s.Seats)
	}
	// A pending renewal may have fewer seats than the current term.
	var pending []SubscriptionOrder
	if err := tx.Select("workspace_plan").Where("workspace_id = ? AND status = ?", id, common.TopUpStatusPending).Find(&pending).Error; err != nil {
		return err
	}
	for _, order := range pending {
		var p SubscriptionPlan
		if err := common.UnmarshalJsonStr(order.WorkspacePlan, &p); err != nil {
			return err
		}
		seats = min(seats, p.WorkspaceSeats)
	}
	return checkWorkspaceSeats(tx, id, 1, seats)
}

func workspaceSecret() string {
	var b [32]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func workspaceDigest(secret string) string {
	h := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(h[:])
}

func CreateWorkspaceInvite(id, uid int, email string) (*WorkspaceInvite, string, error) {
	secret := workspaceSecret()
	invite := &WorkspaceInvite{WorkspaceId: id, InvitedBy: uid, Email: strings.ToLower(strings.TrimSpace(email)), Digest: workspaceDigest(secret), ExpiresAt: common.GetTimestamp() + 86400}
	err := DB.Transaction(func(tx *gorm.DB) error {
		if _, err := lockWorkspace(tx, id); err != nil {
			return err
		}
		m, err := workspaceMember(tx, id, uid)
		if err != nil || !m.CanManage() {
			return ErrWorkspaceAccess
		}
		if err := canInvite(tx, id, common.GetTimestamp()); err != nil {
			return err
		}
		return tx.Create(invite).Error
	})
	return invite, secret, err
}

func AcceptWorkspaceInvite(uid int, secret string) (int, error) {
	if len(secret) != 64 {
		return 0, ErrWorkspaceInvite
	}
	var inv WorkspaceInvite
	if err := DB.Where("digest = ?", workspaceDigest(secret)).First(&inv).Error; err != nil {
		return 0, ErrWorkspaceInvite
	}
	err := DB.Transaction(func(tx *gorm.DB) error {
		if _, err := lockWorkspace(tx, inv.WorkspaceId); err != nil {
			return ErrWorkspaceInvite
		}
		actor, err := workspaceMember(tx, inv.WorkspaceId, inv.InvitedBy)
		if err != nil || !actor.CanManage() {
			return ErrWorkspaceInvite
		}
		var u User
		if err := tx.Select("email").Where("id = ? AND status = ?", uid, common.UserStatusEnabled).First(&u).Error; err != nil || inv.Email != "" && !strings.EqualFold(inv.Email, u.Email) {
			return ErrWorkspaceInvite
		}
		now := common.GetTimestamp()
		result := tx.Where("id = ? AND digest = ? AND expires_at > ?", inv.Id, inv.Digest, now).Delete(&WorkspaceInvite{})
		if result.Error != nil || result.RowsAffected != 1 {
			return ErrWorkspaceInvite
		}
		if err := canInvite(tx, inv.WorkspaceId, now); err != nil {
			return err
		}
		var n int64
		if err := tx.Model(&WorkspaceMember{}).Where("workspace_id = ? AND user_id = ?", inv.WorkspaceId, uid).Count(&n).Error; err != nil {
			return err
		}
		if n != 0 {
			return ErrWorkspaceInvite
		}
		return tx.Create(&WorkspaceMember{WorkspaceId: inv.WorkspaceId, UserId: uid, Role: WorkspaceMemberRole}).Error
	})
	return inv.WorkspaceId, err
}

// WorkspaceMutation is also the canonical context of single-use security proofs.
type WorkspaceMutation struct {
	GroupRatios *string          `json:"group_ratios,omitempty"`
	Revision    string           `json:"revision,omitempty"`
	Price       float64          `json:"price,omitempty"`
	Group       string           `json:"group,omitempty"`
	WorkspaceId int              `json:"workspace_id"`
	Action      string           `json:"action"`
	Target      int              `json:"target,omitempty"`
	Name        string           `json:"name,omitempty"`
	Role        string           `json:"role,omitempty"`
	Disabled    bool             `json:"disabled,omitempty"`
	Limits      *WorkspaceLimits `json:"limits,omitempty"`
}

func (op WorkspaceMutation) Apply(uid int) error {
	id := op.WorkspaceId
	return DB.Transaction(func(tx *gorm.DB) error {
		w, err := lockWorkspace(tx, id)
		if err != nil {
			return err
		}
		actor, err := workspaceMember(tx, id, uid)
		if err != nil || !actor.CanManage() {
			return ErrWorkspaceAccess
		}
		switch op.Action {
		case "billing":
			if op.Name != common.NormalizeBillingPreference(op.Name) {
				return common.NewMessage("Invalid parameters")
			}
			return tx.Model(w).Update("billing_preference", op.Name).Error
		case "close":
			if w.OwnerId != uid {
				return ErrWorkspaceAccess
			}
			var pending int64
			if err := tx.Model(&SubscriptionOrder{}).Where("workspace_id = ? AND status = ?", id, common.TopUpStatusPending).Count(&pending).Error; err != nil {
				return err
			}
			if w.WalletQuota != 0 || w.WalletReserved != 0 {
				return common.NewMessage("Spend the workspace balance before closing it")
			}
			if pending == 0 {
				if err := tx.Model(&TopUp{}).Where("workspace_id = ? AND status = ?", id, common.TopUpStatusPending).Count(&pending).Error; err != nil {
					return err
				}
			}
			if pending > 0 {
				return common.NewMessage("Pending payment")
			}
			if err := tx.Where("workspace_id = ?", id).Delete(&Token{}).Error; err != nil {
				return err
			}
			if err := tx.Where("workspace_id = ?", id).Delete(&WorkspaceInvite{}).Error; err != nil {
				return err
			}
			if err := tx.Model(&WorkspaceMember{}).Where("workspace_id = ?", id).Update("disabled", true).Error; err != nil {
				return err
			}
			return tx.Model(w).Update("closed", true).Error
		case "revoke":
			return tx.Where("workspace_id = ? AND id = ?", id, op.Target).Delete(&WorkspaceInvite{}).Error
		case "remove", "update":
			var m WorkspaceMember
			if err := tx.Where("workspace_id = ? AND user_id = ?", id, op.Target).First(&m).Error; err != nil {
				return ErrWorkspaceAccess
			}
			if m.Role == WorkspaceOwner {
				if uid != w.OwnerId || op.Action != "update" || op.Role != WorkspaceOwner || op.Disabled {
					return ErrWorkspaceAccess
				}
			} else if actor.Role != WorkspaceOwner && (m.Role != WorkspaceMemberRole || op.Action == "update" && op.Role != WorkspaceMemberRole) {
				return ErrWorkspaceAccess
			}
			if op.Action == "remove" || op.Disabled || m.Role != op.Role {
				if err := tx.Where("workspace_id = ? AND invited_by = ?", id, m.UserId).Delete(&WorkspaceInvite{}).Error; err != nil {
					return err
				}
			}
			if op.Action == "remove" {
				if err := tx.Where("workspace_id = ? AND user_id = ?", id, m.UserId).Delete(&Token{}).Error; err != nil {
					return err
				}
				return tx.Delete(&m).Error
			}
			if m.Role != WorkspaceOwner && op.Role != WorkspaceAdmin && op.Role != WorkspaceMemberRole {
				return ErrWorkspaceAccess
			}
			l := op.Limits
			if l == nil || min(l.Daily, l.Weekly, l.Monthly) < 0 ||
				max(l.Daily, l.Weekly, l.Monthly) > common.MaxWalletQuota ||
				min(l.RPM, l.Concurrency) < 0 || max(l.RPM, l.Concurrency) > 100000 ||
				len(l.Models) > 8192 || len(l.Groups) > 2048 {
				return common.NewMessage("Invalid parameters")
			}
			m.WorkspaceLimits = *l
			m.Role, m.Disabled = op.Role, op.Disabled
			return tx.Save(&m).Error
		}
		return common.NewMessage("Invalid parameters")
	})
}

func (m WorkspaceMember) AllowsGroup(group string) bool {
	return group != "" && group != "auto" && (m.Groups == "" || slices.Contains(strings.Split(m.Groups, ","), group))
}

func CreateWorkspaceKey(id, uid int, name, group string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 50 || len(group) > 64 {
		return "", common.NewMessage("Invalid parameters")
	}
	raw := "ws_" + workspaceSecret()
	secret, err := encryptWorkspaceKeySecret(raw)
	if err != nil {
		return "", err
	}
	err = DB.Transaction(func(tx *gorm.DB) error {
		if _, err := lockWorkspace(tx, id); err != nil {
			return err
		}
		m, err := workspaceMember(tx, id, uid)
		if err != nil || !m.AllowsGroup(group) {
			return ErrWorkspaceAccess
		}
		var n int64
		if err := tx.Model(&Token{}).Where("user_id = ?", uid).Count(&n).Error; err != nil {
			return err
		}
		if n >= int64(operation_setting.GetMaxUserTokens()) {
			return common.NewMessage("Maximum number of tokens reached ({{max}})", map[string]any{"max": operation_setting.GetMaxUserTokens()})
		}
		return tx.Create(&Token{
			WorkspaceId: id, UserId: uid, Name: name, Group: group,
			Key: "ws_" + workspaceDigest(raw), WorkspaceKeySecret: secret, CreatedTime: common.GetTimestamp(),
			ExpiredTime: -1, UnlimitedQuota: true, Status: common.TokenStatusEnabled,
		}).Error
	})
	if err != nil {
		return "", err
	}
	return "sk-" + raw, nil
}

func GetWorkspaceKey(id, uid, tid int) (string, error) {
	if id <= 0 || uid <= 0 || tid <= 0 {
		return "", ErrWorkspaceAccess
	}
	if _, err := workspaceMember(DB, id, uid); err != nil {
		return "", err
	}
	var workspace Workspace
	if err := DB.Where("id = ? AND closed = ?", id, false).First(&workspace).Error; err != nil {
		return "", ErrWorkspaceAccess
	}
	var token Token
	if err := DB.Where("id = ? AND workspace_id = ? AND user_id = ?", tid, id, uid).First(&token).Error; err != nil {
		return "", ErrWorkspaceAccess
	}
	secret, err := decryptWorkspaceKeySecret(token.WorkspaceKeySecret)
	if err != nil {
		return "", ErrWorkspaceKeyUnavailable
	}
	return "sk-" + secret, nil
}

func RevokeWorkspaceKey(id, uid, tid int) error {
	return DB.Where("workspace_id = ? AND user_id = ? AND id = ? AND workspace_id > 0", id, uid, tid).Delete(&Token{}).Error
}

type WorkspaceAccessInfo struct {
	Member       *WorkspaceMember
	Subscription *WorkspaceSubscription
	GroupRatios  string
}

func WorkspaceAccess(id, uid int) (*WorkspaceAccessInfo, error) {
	m, err := workspaceMember(DB, id, uid)
	if err != nil {
		return nil, err
	}
	now := common.GetTimestamp()
	s, err := activeWorkspaceSubscription(DB, id, now)
	if err != nil {
		return nil, err
	}
	if s != nil && !s.withinWindow(now) {
		s = nil
	}
	var w Workspace
	if DB.Where("id = ? AND closed = ?", id, false).First(&w).Error != nil {
		return nil, ErrWorkspaceAccess
	}
	if s == nil && common.NormalizeBillingPreference(w.BillingPreference) == "subscription_only" {
		return nil, ErrWorkspaceAccess
	}
	return &WorkspaceAccessInfo{Member: m, Subscription: s, GroupRatios: w.GroupRatios}, nil
}

// A positive seat count marks a team-only plan. Count pending checkouts too,
// so two administrators cannot exceed the purchase limit concurrently.
func CheckWorkspacePurchase(tx *gorm.DB, id, uid int, plan *SubscriptionPlan) error {
	if plan.WorkspaceSeats <= 0 || !plan.Enabled || plan.TotalAmount < 0 || plan.TotalAmount > common.MaxWalletQuota {
		return ErrWorkspaceSeats
	}
	m, err := workspaceMember(tx, id, uid)
	if err != nil || !m.CanManage() {
		return ErrWorkspaceAccess
	}
	if err := checkWorkspaceSeats(tx, id, 0, plan.WorkspaceSeats); err != nil {
		return err
	}
	if plan.MaxPurchasePerUser > 0 {
		var count int64
		if err := tx.Model(&SubscriptionOrder{}).Where("workspace_id = ? AND plan_id = ? AND status IN ?", id, plan.Id, []string{common.TopUpStatusPending, common.TopUpStatusSuccess}).Count(&count).Error; err != nil {
			return err
		}
		if count >= int64(plan.MaxPurchasePerUser) {
			return common.NewMessage("Purchase limit for this plan has been reached")
		}
	}
	return nil
}

// The payer is recorded on the order. A workspace never changes a payer's
// personal subscription or group. Paid renewals start when the current term ends.
func fulfillSubscription(tx *gorm.DB, uid, id int, p *SubscriptionPlan, source string) (*UserSubscription, error) {
	if id == 0 {
		return CreateUserSubscriptionFromPlanTx(tx, uid, p, source)
	}
	if _, err := lockWorkspace(tx, id); err != nil {
		return nil, err
	}
	if source == PaymentMethodBalance {
		if err := CheckWorkspacePurchase(tx, id, uid, p); err != nil {
			return nil, err
		}
	}
	if p.WorkspaceSeats <= 0 {
		return nil, ErrWorkspaceSeats
	}
	start := common.GetTimestamp()
	var last int64
	if err := tx.Model(&WorkspaceSubscription{}).Where("workspace_id = ?", id).Select("COALESCE(MAX(end_time),0)").Scan(&last).Error; err != nil {
		return nil, err
	}
	start = max(start, last)
	end, err := calcPlanEndTime(time.Unix(start, 0), p)
	if err != nil || end <= start {
		return nil, ErrWorkspaceSeats
	}
	group := strings.TrimSpace(p.UpgradeGroup)
	if group == "" {
		group = "default"
	}
	s := WorkspaceSubscription{
		WorkspaceId: id, PlanId: p.Id, Title: p.Title, Seats: p.WorkspaceSeats,
		UserGroup: group, AmountTotal: p.TotalAmount, StartTime: start, EndTime: end,
		ResetPeriod: p.QuotaResetPeriod, ResetSeconds: p.QuotaResetCustomSeconds,
		WindowStart: p.UsageWindowStart, WindowEnd: p.UsageWindowEnd, WindowTimezone: p.UsageWindowTimezone,
	}
	if err := tx.Create(&s).Error; err != nil {
		return nil, err
	}
	return nil, nil
}
