package model

import (
	"errors"
	"math"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

const (
	PaymentMethodWorkspace = "workspace_balance"
	WorkspaceTopUp         = "topup"
	WorkspacePurchase      = "purchase"
	WorkspaceUsage         = "usage"
	WorkspaceCredit        = "refund"
)

// Balances are in quota units. A reservation reduces available funds without
// appearing as a settled debit. Only committed movements create ledger rows.
type WorkspaceWalletEntry struct {
	Id           int    `json:"id"`
	WorkspaceId  int    `json:"workspace_id" gorm:"not null;index"`
	UserId       int    `json:"user_id" gorm:"not null"`
	Kind         string `json:"kind" gorm:"size:20;not null"`
	Reference    string `json:"reference" gorm:"size:255"`
	Method       string `json:"method" gorm:"size:50"`
	Delta        int64  `json:"delta" gorm:"not null"`
	BalanceAfter int64  `json:"balance_after" gorm:"not null"`
	CreatedAt    int64  `json:"created_at"`
}

func (w *Workspace) AvailableQuota() int64 { return w.WalletQuota - w.WalletReserved }

// Caller holds the workspace row lock and the enclosing order/charge transaction.
func (w *Workspace) postWallet(tx *gorm.DB, entry WorkspaceWalletEntry) error {
	if entry.Delta > common.MaxWalletQuota-w.WalletQuota {
		return ErrWalletQuotaLimitExceeded
	}
	if entry.Delta < -w.AvailableQuota() || w.WalletReserved < 0 {
		return common.NewMessage("Insufficient balance")
	}
	w.WalletQuota += entry.Delta
	if err := tx.Model(w).Select("wallet_quota", "wallet_reserved").Updates(w).Error; err != nil {
		return err
	}
	if entry.Delta == 0 {
		return nil
	}
	entry.WorkspaceId = w.Id
	entry.BalanceAfter = w.WalletQuota
	return tx.Create(&entry).Error
}

func CheckWorkspaceWalletAccess(tx *gorm.DB, id, uid int) error {
	m, err := workspaceMember(tx, id, uid)
	if err != nil || !m.CanManage() {
		return ErrWorkspaceAccess
	}
	return nil
}

func WorkspaceLedger(id, uid, before int) ([]WorkspaceWalletEntry, error) {
	if err := CheckWorkspaceWalletAccess(DB, id, uid); err != nil {
		return nil, err
	}
	q := DB.Where("workspace_id = ?", id)
	if before > 0 {
		q = q.Where("id < ?", before)
	}
	var entries []WorkspaceWalletEntry
	err := q.Order("id DESC").Limit(51).Find(&entries).Error
	return entries, err
}

func ValidateWorkspaceTopUp(tx *gorm.DB, id, uid, quota int) error {
	if err := CheckWorkspaceWalletAccess(tx, id, uid); err != nil {
		return err
	}
	maxCurrent, err := topUpQuotaMaxCurrent(quota)
	if err != nil {
		return err
	}
	var w Workspace
	if err := tx.Where("id = ? AND closed = ?", id, false).First(&w).Error; err != nil {
		return ErrWorkspaceAccess
	}
	// An earlier checkout can still be paid. Reserve enough headroom to
	// credit all pending orders even if their callbacks arrive out of order.
	var pending int64
	if err := tx.Model(&TopUp{}).Where("workspace_id = ? AND status = ?", id, common.TopUpStatusPending).
		Select("COALESCE(SUM(workspace_quota), 0)").Scan(&pending).Error; err != nil {
		return err
	}
	if pending > int64(maxCurrent)-w.WalletQuota {
		return ErrTopUpQuotaLimitExceeded
	}
	return nil
}

func (order *TopUp) insertWorkspaceTopUp() error {
	if order.Status != common.TopUpStatusPending || strings.TrimSpace(order.TradeNo) == "" {
		return ErrTopUpStatusInvalid
	}
	// Freeze the exact provider-specific credit before sending the checkout URL.
	// Manual completions and delayed callbacks must use exactly the same units.
	if math.IsInf(order.Money, 0) || math.IsNaN(order.Money) || order.Money < 0 || order.Amount <= 0 ||
		math.IsInf(common.QuotaPerUnit, 0) || math.IsNaN(common.QuotaPerUnit) || common.QuotaPerUnit <= 0 {
		return ErrInvalidTopUpQuota
	}
	amount := decimal.NewFromInt(order.Amount)
	switch order.PaymentProvider {
	case PaymentProviderStripe:
		amount = decimal.NewFromFloat(order.Money).Mul(decimal.NewFromFloat(common.QuotaPerUnit))
	case PaymentProviderCreem:
		// Product quota is already expressed in quota units.
	case PaymentProviderEpay, PaymentProviderWaffo, PaymentProviderWaffoPancake:
		amount = amount.Mul(decimal.NewFromFloat(common.QuotaPerUnit))
	default:
		return ErrPaymentMethodMismatch
	}
	credited, err := common.WalletQuotaFromDecimalStrict(amount)
	if err != nil || credited <= 0 {
		return ErrInvalidTopUpQuota
	}
	order.WorkspaceQuota = int64(credited)
	return DB.Transaction(func(tx *gorm.DB) error {
		if _, err := lockWorkspace(tx, order.WorkspaceId); err != nil {
			return err
		}
		if err := ValidateWorkspaceTopUp(tx, order.WorkspaceId, order.UserId, credited); err != nil {
			return err
		}
		return tx.Create(order).Error
	})
}

// The provider and pending status have already been checked under the order
// lock. Never take the destination from callback parameters or current roles.
func (order *TopUp) completeWorkspaceTopUp(tx *gorm.DB) error {
	if order.WorkspaceQuota <= 0 || order.WorkspaceQuota > common.MaxWalletQuota {
		return ErrInvalidTopUpQuota
	}
	w, err := lockWorkspace(tx, order.WorkspaceId)
	if err != nil {
		return err
	}
	result := tx.Model(order).Where("status = ?", common.TopUpStatusPending).Updates(map[string]any{
		"status": common.TopUpStatusSuccess, "complete_time": common.GetTimestamp(), "payment_method": order.PaymentMethod,
	})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrTopUpStatusInvalid
	}
	return w.postWallet(tx, WorkspaceWalletEntry{UserId: order.UserId, Kind: WorkspaceTopUp, Method: order.PaymentMethod, Reference: order.TradeNo, Delta: order.WorkspaceQuota})
}

func (w *Workspace) settleWalletCharge(tx *gorm.DB, c WorkspaceCharge, amount int64, action string) error {
	if c.Status == WorkspaceReserve {
		if c.Quota > w.WalletReserved {
			return errors.New("invalid workspace wallet reservation")
		}
		w.WalletReserved -= c.Quota
	}
	entry := WorkspaceWalletEntry{UserId: c.UserId, Reference: c.RequestId, Kind: WorkspaceUsage}
	if c.Status == WorkspaceSettle {
		entry.Delta = c.Quota
	}
	switch action {
	case WorkspaceReserve:
		w.WalletReserved += amount
	case WorkspaceSettle:
		entry.Delta -= amount
	}
	if entry.Delta > 0 {
		entry.Kind = WorkspaceCredit
	}
	return w.postWallet(tx, entry)
}

// Pick one funding source at the first reservation. Subsequent adjustments,
// late task failures and retries must never switch to a different account.
func selectWorkspaceFunding(tx *gorm.DB, w *Workspace, c *WorkspaceCharge, target int64) (*WorkspaceSubscription, error) {
	pref := common.NormalizeBillingPreference(w.BillingPreference)
	required := max(target, 1)
	canPay := w.AvailableQuota() >= required
	if canPay && (pref == "wallet_first" || pref == "wallet_only") {
		return nil, nil
	}
	if pref == "wallet_only" {
		return nil, ErrWorkspaceLimit
	}
	sub, err := activeWorkspaceSubscription(tx, w.Id, c.CreatedAt)
	if err != nil {
		return nil, err
	}
	if sub != nil && sub.withinWindow(c.CreatedAt) {
		cycle, _ := sub.cycleAt(c.CreatedAt)
		var budget WorkspaceBudget
		if sub.AmountTotal > 0 {
			bucket := subscriptionBucket(sub.Id, cycle)
			if err := tx.Where("bucket = ?", bucket).Limit(1).Find(&budget).Error; err != nil {
				return nil, err
			}
		}
		if sub.AmountTotal == 0 || sub.AmountTotal-budget.Used >= required {
			c.SubscriptionId, c.Cycle = sub.Id, cycle
			return sub, nil
		}
	}
	if pref == "subscription_first" && canPay {
		return nil, nil
	}
	return nil, ErrWorkspaceLimit
}
