package common

import (
	"bytes"
	"encoding/json"

	"github.com/iimeta/fastapi/v2/internal/config"
)

// 上游账号的真实扣费和账户信息, 不属于用户的用量
var upstreamCostFields = map[string]bool{
	"billing":                 true,
	"final_unit_deduction":    true,
	"final_balance_deduction": true,
	"cost_in_usd_ticks":       true,
	"cost_in_nano_usd":        true,
}

// HideUpstreamCost 去掉响应中的上游成本字段, 默认不透给用户, 可在视频任务配置中放开
func HideUpstreamCost(data []byte) []byte {

	if config.Cfg.VideoTask != nil && config.Cfg.VideoTask.IsShowUpstreamCost {
		return data
	}

	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()

	var value any
	if err := decoder.Decode(&value); err != nil || !removeUpstreamCost(value) {
		return data
	}

	result, err := json.Marshal(value)
	if err != nil {
		return data
	}

	return result
}

func removeUpstreamCost(value any) (removed bool) {

	switch v := value.(type) {
	case map[string]any:
		for key, item := range v {
			if upstreamCostFields[key] {
				delete(v, key)
				removed = true
			} else if removeUpstreamCost(item) {
				removed = true
			}
		}
	case []any:
		for _, item := range v {
			if removeUpstreamCost(item) {
				removed = true
			}
		}
	}

	return removed
}
