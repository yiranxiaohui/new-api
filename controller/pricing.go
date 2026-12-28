package controller

import (
	"net/http"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"

	"github.com/gin-gonic/gin"
)

func GetPricing(c *gin.Context) {
	pricing := model.GetPricing()
	userGroup := common.GetContextKeyString(c, constant.ContextKeyUserGroup)
	groupRatio := ratio_setting.GetGroupRatioCopy()
	if id := c.GetInt("id"); id > 0 {
		if user, err := model.GetUserCache(id); err == nil {
			userGroup = user.Group
			userRatio, overrides := user.GetRatio(), user.GetGroupRatios()
			for group := range groupRatio {
				groupRatio[group] = service.GetUserEffectiveGroupRatio(userGroup, group, userRatio, overrides)
			}
		}
	}
	// The fork lists the full catalogue. Token group eligibility is checked separately.
	usableGroup := service.GetUserUsableGroups(userGroup)
	for group := range groupRatio {
		if _, ok := usableGroup[group]; ok {
			continue
		}
		desc := setting.GetUsableGroupDescription(group)
		if desc == "" {
			desc = group
		}
		usableGroup[group] = desc
	}

	type pricedModel struct {
		model.Pricing
		model.ModelCapabilities
	}
	names := make([]string, len(pricing))
	for i := range pricing {
		names[i] = pricing[i].ModelName
	}
	capabilities := model.ResolveModelCapabilities(names, automaticModelCapabilities())
	rows := make([]pricedModel, len(pricing))
	for i, item := range pricing {
		rows[i] = pricedModel{item, capabilities[item.ModelName]}
	}
	c.JSON(200, gin.H{
		"success":            true,
		"data":               rows,
		"vendors":            model.GetVendors(),
		"group_ratio":        groupRatio,
		"usable_group":       usableGroup,
		"supported_endpoint": model.GetSupportedEndpointMap(),
		"auto_groups":        service.GetUserAutoGroup(userGroup),
		"model_order":        service.BuildModelSquareOrder(pricing),
		"pricing_version":    "a42d372ccf0b5dd13ecf71203521f9d2",
	})
}

type modelSquareUsage struct {
	ModelName  string `json:"model_name"`
	Icon       string `json:"icon,omitempty"`
	VendorName string `json:"vendor_name,omitempty"`
	VendorIcon string `json:"vendor_icon,omitempty"`
	Requests   int64  `json:"requests"`
	Tokens     int64  `json:"tokens"`
}

// GetModelSquareUsage lists every model of the model square, whichever group
// can see it, with its usage for the order preview.
func GetModelSquareUsage(c *gin.Context) {
	days := c.DefaultQuery("days", "7")
	if err := operation_setting.ValidateModelSquareOption("model_square_setting.sort_days", days); err != nil {
		common.ApiErrorStatus(c, http.StatusBadRequest, err)
		return
	}
	dayCount, _ := strconv.Atoi(days)
	totals, err := service.GetModelUsageTotals(dayCount)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	usage := make(map[string]model.ModelUsageTotal, len(totals))
	for _, total := range totals {
		usage[total.ModelName] = total
	}
	pricing := model.GetPricing()
	vendors := make(map[int]model.PricingVendor)
	for _, vendor := range model.GetVendors() {
		vendors[vendor.ID] = vendor
	}
	rows := make([]modelSquareUsage, 0, len(pricing))
	for _, item := range pricing {
		vendor := vendors[item.VendorID]
		total := usage[item.ModelName]
		rows = append(rows, modelSquareUsage{
			ModelName:  item.ModelName,
			Icon:       item.Icon,
			VendorName: vendor.Name,
			VendorIcon: vendor.Icon,
			Requests:   total.Requests,
			Tokens:     total.Tokens,
		})
	}
	common.ApiSuccess(c, rows)
}

func ResetModelRatio(c *gin.Context) {
	defaultStr := ratio_setting.DefaultModelRatio2JSONString()
	err := model.UpdateOption("ModelRatio", defaultStr)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	err = ratio_setting.UpdateModelRatioByJSONString(defaultStr)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccessT(c, "Model ratios reset", nil)
}
