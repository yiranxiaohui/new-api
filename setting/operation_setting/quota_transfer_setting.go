package operation_setting

import "github.com/QuantumNous/new-api/setting/config"

// QuotaTransferSetting controls wallet transfers between users.
type QuotaTransferSetting struct {
	Enabled  bool `json:"enabled"`
	MinQuota int  `json:"min_quota"` // smallest amount of one transfer, in quota units
}

var quotaTransferSetting = QuotaTransferSetting{
	Enabled:  false,
	MinQuota: 500000,
}

func init() {
	config.GlobalConfig.Register("quota_transfer_setting", &quotaTransferSetting)
}

func GetQuotaTransferSetting() *QuotaTransferSetting {
	return &quotaTransferSetting
}

// IsQuotaTransferEnabled also requires the payment compliance confirmation that
// every other way of moving wallet funds depends on.
func IsQuotaTransferEnabled() bool {
	return quotaTransferSetting.Enabled && IsPaymentComplianceConfirmed()
}
