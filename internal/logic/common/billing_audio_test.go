//go:build integration

// 数据库连接在包初始化时建立, 运行前需要准备 MongoDB 和 Redis, 并用环境变量指定配置文件目录:
// GF_GCFG_PATH=/path/to/config go test -tags integration ./internal/logic/common/

package common

import (
	"context"
	"strings"
	"testing"

	"github.com/iimeta/fastapi/v2/internal/model"
	mcommon "github.com/iimeta/fastapi/v2/internal/model/common"
)

// 文生语音按字符计费, 不是按 UTF-8 字节
func TestAudioInputCountsCharacters(t *testing.T) {

	mak := &MAK{ReqModel: &model.Model{Pricing: mcommon.Pricing{
		BillingItems: []string{"audio"},
		Audio:        &mcommon.AudioPricing{InputRatio: 15},
	}}}

	for input, want := range map[string]int{
		strings.Repeat("a", 100): 100,
		strings.Repeat("你", 100): 100,
		"你好, world":              9,
		"é":                      1,
		"😀":                      1,
	} {
		spend := Billing(context.Background(), mak, &mcommon.BillingData{AudioInput: input})
		if spend.Audio.InputTokens != want || spend.TotalSpendTokens != want*15 {
			t.Errorf("input %q: tokens = %d, spend = %d, want %d and %d", input, spend.Audio.InputTokens, spend.TotalSpendTokens, want, want*15)
		}
	}
}
