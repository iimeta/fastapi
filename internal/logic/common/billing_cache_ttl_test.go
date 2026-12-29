//go:build integration

// 运行方式见 billing_audio_test.go

package common

import (
	"context"
	"encoding/json"
	"testing"

	smodel "github.com/iimeta/fastapi-sdk/v2/model"
	"github.com/iimeta/fastapi/v2/internal/model"
	mcommon "github.com/iimeta/fastapi/v2/internal/model/common"
)

const (
	// 倍率取整数方便核对: 输入 10, 输出 50, 读取 1, 30 分钟写入 13, 12 小时写入 25
	textPrice   = `"text":[{"input_ratio":10,"output_ratio":50}]`
	tieredPrice = `"tiered_text":[{"mode":"all","lte":272000,"input_ratio":10,"output_ratio":50},{"mode":"all","gt":272000,"lte":9999999,"input_ratio":20,"output_ratio":75}]`
)

func cacheTTLSpend(t *testing.T, pricing, request, usage string) mcommon.Spend {

	t.Helper()

	reqModel, billingData := &model.Model{Model: "gpt-6.2-sol", Type: 1}, &mcommon.BillingData{Usage: new(smodel.Usage)}

	for data, v := range map[string]any{pricing: &reqModel.Pricing, request: &billingData.ChatCompletionRequest, usage: billingData.Usage} {
		if err := json.Unmarshal([]byte(data), v); err != nil {
			t.Fatal(err, data)
		}
	}

	return Billing(context.Background(), &MAK{ReqModel: reqModel}, billingData)
}

func TestCacheWriteTTLBilling(t *testing.T) {

	const (
		items     = `"billing_items":["text","text_cache"],` + textPrice + `,"text_cache":`
		ttl       = `{` + items + `[{"read_ratio":1,"write_30m_ratio":13,"write_12h_ratio":25}]}`
		ttlWrite  = `{` + items + `[{"read_ratio":1,"write_ratio":13,"write_12h_ratio":25}]}`
		only30M   = `{` + items + `[{"read_ratio":1,"write_30m_ratio":13}]}`
		legacy    = `{` + items + `[{"read_ratio":1,"write_ratio":13}]}`
		claude    = `{` + items + `[{"read_ratio":1,"write_5m_ratio":13,"write_1h_ratio":20}]}`
		tierItems = `"billing_items":["tiered_text","tiered_text_cache"],` + tieredPrice + `,"tiered_text_cache":`
		tiered    = `{` + tierItems + `[{"mode":"all","lte":272000,"read_ratio":1,"write_30m_ratio":13,"write_12h_ratio":25},{"mode":"all","gt":272000,"lte":9999999,"read_ratio":2,"write_30m_ratio":26,"write_12h_ratio":50}]}`
		tierOld   = `{` + tierItems + `[{"mode":"all","lte":272000,"read_ratio":1,"write_ratio":13},{"mode":"all","gt":272000,"lte":9999999,"read_ratio":2,"write_ratio":26}]}`
		services  = `{` + items + `[{"service_tier":"all","read_ratio":1,"write_30m_ratio":13,"write_12h_ratio":25},{"service_tier":"flex","read_ratio":1,"write_30m_ratio":7,"write_12h_ratio":12}]}`

		// 官方文档的例子: 输入 12000, 读取 4000, 30 分钟写入 3000, 12 小时写入 4000, 普通输入 1000
		mixed    = `{"prompt_tokens":12000,"completion_tokens":100,"total_tokens":12100,"prompt_tokens_details":{"cached_tokens":4000,"cache_write_tokens":7000,"cache_write_tokens_details":{"ttl_30m_tokens":3000,"ttl_12h_tokens":4000}}}`
		noDetail = `{"prompt_tokens":12000,"completion_tokens":100,"total_tokens":12100,"prompt_tokens_details":{"cached_tokens":4000,"cache_write_tokens":7000}}`
		long     = `{"prompt_tokens":300000,"completion_tokens":100,"total_tokens":300100,"prompt_tokens_details":{"cached_tokens":4000,"cache_write_tokens":7000,"cache_write_tokens_details":{"ttl_30m_tokens":3000,"ttl_12h_tokens":4000}}}`

		base = 1000*10 + 100*50 + 4000*1 // 普通输入 + 输出 + 读取
	)

	for _, c := range []struct {
		name, pricing, request, usage string
		want                          int
	}{
		{"混合", ttl, `{}`, mixed, base + 3000*13 + 4000*25},
		{"全部30分钟", ttl, `{}`, `{"prompt_tokens":8000,"total_tokens":8000,"prompt_tokens_details":{"cache_write_tokens":7000,"cache_write_tokens_details":{"ttl_30m_tokens":7000,"ttl_12h_tokens":0}}}`, 1000*10 + 7000*13},
		{"全部12小时", ttl, `{}`, `{"prompt_tokens":8000,"total_tokens":8000,"prompt_tokens_details":{"cache_write_tokens":7000,"cache_write_tokens_details":{"ttl_30m_tokens":0,"ttl_12h_tokens":7000}}}`, 1000*10 + 7000*25},
		{"写入价兜底30分钟", ttlWrite, `{}`, mixed, base + 3000*13 + 4000*25},
		{"只配30分钟价", only30M, `{}`, mixed, base + 7000*13},

		// 上游没有返回分档: 按请求里的时长, 没写就是官方默认的 30 分钟
		{"无分档默认", ttl, `{}`, noDetail, base + 7000*13},
		{"无分档请求30m", ttl, `{"prompt_cache_options":{"ttl":"30m"}}`, noDetail, base + 7000*13},
		{"无分档请求12h", ttl, `{"prompt_cache_options":{"mode":"implicit","ttl":"12h"}}`, noDetail, base + 7000*25},
		{"有分档时不看请求", ttl, `{"prompt_cache_options":{"ttl":"12h"}}`, mixed, base + 3000*13 + 4000*25},
		{"分档加起来少于总数", ttl, `{}`, `{"prompt_tokens":12000,"completion_tokens":100,"total_tokens":12100,"prompt_tokens_details":{"cached_tokens":4000,"cache_write_tokens":7000,"cache_write_tokens_details":{"ttl_12h_tokens":4000}}}`, base + 3000*13 + 4000*25},
		{"只有分档没有总数", ttl, `{}`, `{"prompt_tokens":12000,"completion_tokens":100,"total_tokens":12100,"prompt_tokens_details":{"cached_tokens":4000,"cache_write_tokens_details":{"ttl_30m_tokens":3000,"ttl_12h_tokens":4000}}}`, base + 3000*13 + 4000*25},
		{"输入全部写入缓存", ttl, `{}`, `{"prompt_tokens":7000,"total_tokens":7000,"prompt_tokens_details":{"cache_write_tokens":7000,"cache_write_tokens_details":{"ttl_30m_tokens":3000,"ttl_12h_tokens":4000}}}`, 3000*13 + 4000*25},
		{"没有写入", ttl, `{"prompt_cache_options":{"ttl":"12h"}}`, `{"prompt_tokens":5000,"completion_tokens":100,"total_tokens":5100,"prompt_tokens_details":{"cached_tokens":4000}}`, base},

		{"阶梯短上下文", tiered, `{}`, mixed, base + 3000*13 + 4000*25},
		{"阶梯长上下文", tiered, `{}`, long, 289000*20 + 100*75 + 4000*2 + 3000*26 + 4000*50},
		{"服务层flex", services, `{"service_tier":"flex"}`, mixed, base + 3000*7 + 4000*12},

		// 没配新价格的旧配置, 和以前一样
		{"旧配置有分档", legacy, `{}`, mixed, base + 7000*13},
		{"旧配置请求12h", legacy, `{"prompt_cache_options":{"ttl":"12h"}}`, noDetail, base + 7000*13},
		{"旧配置全部写入", legacy, `{}`, `{"prompt_tokens":7000,"total_tokens":7000,"prompt_tokens_details":{"cache_write_tokens":7000,"cache_write_tokens_details":{"ttl_30m_tokens":7000,"ttl_12h_tokens":0}}}`, 7000*10 + 7000*13},
		{"旧阶梯配置", tierOld, `{}`, mixed, base + 7000*13},
		{"旧阶梯长上下文", tierOld, `{}`, long, 289000*20 + 100*75 + 4000*2 + 7000*26},

		// Claude 的 5 分钟/1 小时不受影响
		{"Claude", claude, `{}`, `{"prompt_tokens":1000,"completion_tokens":100,"total_tokens":1100,"cache_creation_input_tokens":7000,"cache_read_input_tokens":4000,"cache_creation_5m_input_tokens":3000,"cache_creation_1h_input_tokens":4000}`, base + 3000*13 + 4000*20},
		{"Claude旧配置", legacy, `{}`, `{"prompt_tokens":1000,"completion_tokens":100,"total_tokens":1100,"cache_creation_input_tokens":7000,"cache_read_input_tokens":4000,"cache_creation_5m_input_tokens":3000,"cache_creation_1h_input_tokens":4000}`, base + 7000*13},
	} {
		t.Run(c.name, func(t *testing.T) {
			if spend := cacheTTLSpend(t, c.pricing, c.request, c.usage); spend.TotalSpendTokens != c.want {
				data, _ := json.Marshal(spend)
				t.Errorf("spend = %d, want %d\n%s", spend.TotalSpendTokens, c.want, data)
			}
		})
	}
}
