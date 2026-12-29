package common

import (
	"bytes"
	"encoding/json"

	"github.com/iimeta/fastapi/v2/internal/model/entity"
)

// VideoUpstreamResponse 复制任务最近一次的上游原始响应, 作为组装官方格式响应的底稿.
// 这样上游新增的字段不会丢失; 调用方只需替换任务号、模型名、文件地址等网关自己的值. 上游成本字段已去除
func VideoUpstreamResponse(task *entity.TaskVideo) map[string]any {

	data := make(map[string]any)

	if len(task.ResponseData) == 0 {
		return data
	}

	raw, err := json.Marshal(task.ResponseData)
	if err != nil {
		return data
	}

	decoder := json.NewDecoder(bytes.NewReader(HideUpstreamCost(raw)))
	decoder.UseNumber()

	if err = decoder.Decode(&data); err != nil {
		return make(map[string]any)
	}

	return data
}
