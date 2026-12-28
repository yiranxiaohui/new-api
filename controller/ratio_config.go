package controller

import (
	"maps"
	"net/http"
	"slices"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"

	"github.com/gin-gonic/gin"
)

func GetRatioConfig(c *gin.Context) {
	if !ratio_setting.IsExposeRatioEnabled() {
		common.ApiErrorStatus(c, http.StatusForbidden, common.NewMessage("The ratio config API is not enabled"))
		return
	}

	data := billing_setting.GetPricingSyncData(map[string]any(ratio_setting.GetExposedData()))
	names := make(map[string]struct{})
	for _, entries := range data {
		for name := range valueMap(entries) {
			names[name] = struct{}{}
		}
	}
	data["model_capabilities"] = model.ResolveModelCapabilities(slices.Collect(maps.Keys(names)), automaticModelCapabilities())
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    data,
	})
}
