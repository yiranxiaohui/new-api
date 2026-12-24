package model

import (
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/pkg/unipay"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"gorm.io/gorm"
)

var (
	ErrQuotaTransferDisabled  = common.NewMessage("Quota transfers are not enabled")
	ErrQuotaTransferInvalid   = common.NewMessage("Invalid parameters")
	ErrQuotaTransferSelf      = common.NewMessage("You cannot transfer quota to yourself")
	ErrQuotaTransferRecipient = common.NewMessage("Recipient not found. Check the user ID and username.")
	ErrQuotaTransferBalance   = common.NewMessage("Insufficient balance")
	ErrQuotaTransferLimit     = common.NewMessage("The recipient cannot receive this amount")
	ErrQuotaTransferMismatch  = common.NewMessage("This transfer was already submitted with different details. Start a new transfer.")
)

// QuotaTransfer is the immutable record of a committed transfer between two
// wallets. Usernames are kept as they were at the time of the transfer.
type QuotaTransfer struct {
	ID           string `json:"id" gorm:"primaryKey;type:varchar(64)"`
	FromUserId   int    `json:"from_user_id" gorm:"not null;index"`
	FromUsername string `json:"from_username" gorm:"type:varchar(255)"`
	ToUserId     int    `json:"to_user_id" gorm:"not null;index"`
	ToUsername   string `json:"to_username" gorm:"type:varchar(255)"`
	Quota        int    `json:"quota" gorm:"type:bigint;not null"`
	CreatedAt    int64  `json:"created_at" gorm:"type:bigint"`
}

// QuotaTransferRequest names the recipient by both ID and username, so a typo
// in either one cannot send funds to another account. The client generates ID
// once per transfer, which makes a retry after a lost response safe.
type QuotaTransferRequest struct {
	ID         string `json:"id"`
	ToUserId   int    `json:"to_user_id"`
	ToUsername string `json:"to_username"`
	Quota      int    `json:"quota"`
}

func (r QuotaTransferRequest) Valid() bool {
	return unipay.Identifier.MatchString(r.ID) && r.ToUserId > 0 &&
		r.ToUsername != "" && utf8.RuneCountInString(r.ToUsername) <= 255 &&
		r.Quota > 0 && r.Quota <= common.MaxWalletQuota
}

// committedQuotaTransfer returns the transfer already stored under the request
// ID, or nil when there is none.
func committedQuotaTransfer(tx *gorm.DB, fromUserId int, input QuotaTransferRequest) (*QuotaTransfer, error) {
	var transfer QuotaTransfer
	result := tx.Where("id = ?", input.ID).Limit(1).Find(&transfer)
	if result.Error != nil || result.RowsAffected == 0 {
		return nil, result.Error
	}
	if transfer.ID != input.ID || transfer.FromUserId != fromUserId || transfer.ToUserId != input.ToUserId ||
		transfer.ToUsername != input.ToUsername || transfer.Quota != input.Quota {
		return nil, ErrQuotaTransferMismatch
	}
	return &transfer, nil
}

// TransferUserQuota moves quota from one wallet to another.
func TransferUserQuota(fromUserId int, input QuotaTransferRequest) (*QuotaTransfer, error) {
	if !operation_setting.IsQuotaTransferEnabled() {
		return nil, ErrQuotaTransferDisabled
	}
	if !input.Valid() {
		return nil, ErrQuotaTransferInvalid
	}
	if input.ToUserId == fromUserId {
		return nil, ErrQuotaTransferSelf
	}
	if transfer, err := committedQuotaTransfer(DB, fromUserId, input); err != nil || transfer != nil {
		return transfer, err
	}
	if minQuota := operation_setting.GetQuotaTransferSetting().MinQuota; input.Quota < minQuota {
		return nil, common.NewMessage("The minimum transfer amount is {{quota}}", map[string]any{"quota": logger.FormatQuota(minQuota)})
	}

	// Relay deductions reach the cached balance first and may still be queued for
	// the database, so the cached balance has to cover the transfer as well.
	cacheReserved := false
	if common.RedisEnabled {
		result, err := reserveCachedUserQuota(fromUserId, input.Quota)
		if err == nil && result == cacheQuotaInsufficient {
			return nil, ErrQuotaTransferBalance
		}
		cacheReserved = err == nil && result == cacheQuotaOK
	}

	var transfer *QuotaTransfer
	replayed := false
	err := DB.Transaction(func(tx *gorm.DB) error {
		// Locking both rows in ID order keeps opposite transfers from deadlocking.
		var users []User
		if err := lockForUpdate(tx).Select("id", "username", "status", "quota").
			Where("id IN ?", []int{fromUserId, input.ToUserId}).Order("id").Find(&users).Error; err != nil {
			return err
		}
		committed, err := committedQuotaTransfer(tx, fromUserId, input)
		if err != nil {
			return err
		}
		if committed != nil {
			transfer, replayed = committed, true
			return nil
		}
		var from, to User
		for _, user := range users {
			if user.Id == fromUserId {
				from = user
			} else {
				to = user
			}
		}
		if from.Status != common.UserStatusEnabled {
			return gorm.ErrRecordNotFound
		}
		if to.Status != common.UserStatusEnabled || to.Username != input.ToUsername {
			return ErrQuotaTransferRecipient
		}
		if from.Quota < input.Quota {
			return ErrQuotaTransferBalance
		}
		if to.Quota > common.MaxWalletQuota-input.Quota {
			return ErrQuotaTransferLimit
		}
		debit := tx.Model(&User{}).Where("id = ? AND quota >= ?", from.Id, input.Quota).
			Update("quota", gorm.Expr("quota - ?", input.Quota))
		if debit.Error != nil {
			return debit.Error
		}
		if debit.RowsAffected != 1 {
			return ErrQuotaTransferBalance
		}
		credit := tx.Model(&User{}).Where("id = ?", to.Id).
			Update("quota", gorm.Expr("quota + ?", input.Quota))
		if credit.Error != nil {
			return credit.Error
		}
		if credit.RowsAffected != 1 {
			return ErrQuotaTransferRecipient
		}
		transfer = &QuotaTransfer{
			ID: input.ID, FromUserId: from.Id, FromUsername: from.Username,
			ToUserId: to.Id, ToUsername: to.Username, Quota: input.Quota, CreatedAt: common.GetTimestamp(),
		}
		return tx.Create(transfer).Error
	})
	if err != nil || replayed {
		if cacheReserved {
			releaseCachedUserQuota(fromUserId, input.Quota)
		}
		if err != nil {
			return nil, err
		}
		return transfer, nil
	}

	if !cacheReserved {
		if err := cacheDecrUserQuota(fromUserId, int64(input.Quota)); err != nil {
			common.SysLog(common.LogText("failed to decrease user quota: %s", err.Error()))
		}
	}
	syncCreditUserQuotaCache(transfer.ToUserId, transfer.Quota, "quota transfer")

	quota := logger.FormatQuota(transfer.Quota)
	RecordLog(transfer.FromUserId, LogTypeSystem, common.NewMessage("Transferred {{quota}} to user {{username}} (ID: {{id}})", map[string]any{"quota": quota, "username": transfer.ToUsername, "id": transfer.ToUserId}))
	RecordLog(transfer.ToUserId, LogTypeSystem, common.NewMessage("Received {{quota}} from user {{username}} (ID: {{id}})", map[string]any{"quota": quota, "username": transfer.FromUsername, "id": transfer.FromUserId}))
	return transfer, nil
}

// ListQuotaTransfers returns the transfers a user sent or received, newest first.
func ListQuotaTransfers(userId int, pageInfo *common.PageInfo) ([]QuotaTransfer, int64, error) {
	query := DB.Model(&QuotaTransfer{}).Where("from_user_id = ? OR to_user_id = ?", userId, userId)
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	transfers := []QuotaTransfer{}
	err := query.Order("created_at desc").Order("id desc").
		Limit(pageInfo.GetPageSize()).Offset(pageInfo.GetStartIdx()).Find(&transfers).Error
	return transfers, total, err
}
