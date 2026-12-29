package common

import (
	smodel "github.com/iimeta/fastapi-sdk/v2/model"
)

type Pricing struct {
	CurrencySymbol  string                    `bson:"currency_symbol,omitempty"   json:"currency_symbol,omitempty"`   // 货币符号
	BillingRule     int                       `bson:"billing_rule,omitempty"      json:"billing_rule,omitempty"`      // 计费规则[1:按官方, 2:按系统]
	BillingMethods  []int                     `bson:"billing_methods,omitempty"   json:"billing_methods,omitempty"`   // 计费方式[1:按Tokens, 2:按次]
	BillingItems    []string                  `bson:"billing_items,omitempty"     json:"billing_items,omitempty"`     // 计费项[text:文本, text_cache:文本缓存, tiered_text:阶梯文本, tiered_text_cache:阶梯文本缓存, image:图像, image_generation:图像生成, layer_decomp:图层拆分, image_cache:图像缓存, vision:识图, audio:音频, audio_cache:音频缓存, video:视频, video_generation:视频生成, video_cache:视频缓存, search:搜索, once:一次]
	Text            []*TextPricing            `bson:"text,omitempty"              json:"text,omitempty"`              // 文本
	TextCache       []*CachePricing           `bson:"text_cache,omitempty"        json:"text_cache,omitempty"`        // 文本缓存
	TieredText      []*TextPricing            `bson:"tiered_text,omitempty"       json:"tiered_text,omitempty"`       // 阶梯文本
	TieredTextCache []*CachePricing           `bson:"tiered_text_cache,omitempty" json:"tiered_text_cache,omitempty"` // 阶梯文本缓存
	Image           *ImagePricing             `bson:"image,omitempty"             json:"image,omitempty"`             // 图像
	ImageGeneration []*ImageGenerationPricing `bson:"image_generation,omitempty"  json:"image_generation,omitempty"`  // 图像生成
	LayerDecomp     []*LayerDecompPricing     `bson:"layer_decomp,omitempty"      json:"layer_decomp,omitempty"`      // 图层拆分
	ImageCache      *CachePricing             `bson:"image_cache,omitempty"       json:"image_cache,omitempty"`       // 图像缓存
	Vision          []*VisionPricing          `bson:"vision,omitempty"            json:"vision,omitempty"`            // 识图
	Audio           *AudioPricing             `bson:"audio,omitempty"             json:"audio,omitempty"`             // 音频
	AudioCache      *CachePricing             `bson:"audio_cache,omitempty"       json:"audio_cache,omitempty"`       // 音频缓存
	Video           *VideoPricing             `bson:"video,omitempty"             json:"video,omitempty"`             // 视频
	VideoGeneration []*VideoGenerationPricing `bson:"video_generation,omitempty"  json:"video_generation,omitempty"`  // 视频生成
	VideoCache      *CachePricing             `bson:"video_cache,omitempty"       json:"video_cache,omitempty"`       // 视频缓存
	Search          []*SearchPricing          `bson:"search,omitempty"            json:"search,omitempty"`            // 搜索
	Once            *OncePricing              `bson:"once,omitempty"              json:"once,omitempty"`              // 一次
}

type TimeRule struct {
	TimeType  string   `bson:"time_type,omitempty"  json:"time_type,omitempty"`  // 时段类型[all:全天, weekday:工作日, weekend:周末, custom:自定义]
	Name      string   `bson:"name,omitempty"       json:"name,omitempty"`       // 时段名称
	StartTime int64    `bson:"start_time,omitempty" json:"start_time,omitempty"` // 开始时间
	EndTime   int64    `bson:"end_time,omitempty"   json:"end_time,omitempty"`   // 结束时间
	Discount  float64  `bson:"discount,omitempty"   json:"discount,omitempty"`   // 折扣
	Days      []int    `bson:"days,omitempty"       json:"days,omitempty"`       // 适用日
	DayMode   string   `bson:"day_mode,omitempty"   json:"day_mode,omitempty"`   // 日期模式[week:按周, month:按月]
	Priority  int      `bson:"priority,omitempty"   json:"priority,omitempty"`   // 优先级, 数字越大越优先
	Models    []string `bson:"models,omitempty"     json:"models,omitempty"`     // 模型
}

type TextPricing struct {
	ServiceTier    string  `bson:"service_tier,omitempty"    json:"service_tier,omitempty"`    // 服务层[all:全部, default:默认, priority:优先, flex:弹性, fast:快速]
	InputRatio     float64 `bson:"input_ratio,omitempty"     json:"input_ratio,omitempty"`     // 输入倍率
	OutputRatio    float64 `bson:"output_ratio,omitempty"    json:"output_ratio,omitempty"`    // 输出倍率
	ReasoningRatio float64 `bson:"reasoning_ratio,omitempty" json:"reasoning_ratio,omitempty"` // 思考倍率
	Mode           string  `bson:"mode,omitempty"            json:"mode,omitempty"`            // 模式[all:全部, thinking:思考, non_thinking:非思考]
	Gt             int     `bson:"gt,omitempty"              json:"gt,omitempty"`              // 大于, 单位: k
	Lte            int     `bson:"lte,omitempty"             json:"lte,omitempty"`             // 小于等于, 单位: k
}

type CachePricing struct {
	ServiceTier   string  `bson:"service_tier,omitempty"   json:"service_tier,omitempty"`     // 服务层[all:全部, default:默认, priority:优先, flex:弹性, fast:快速]
	ReadRatio     float64 `bson:"read_ratio,omitempty"     json:"read_ratio,omitempty"`       // 读取/命中倍率
	WriteRatio    float64 `bson:"write_ratio,omitempty"    json:"write_ratio,omitempty"`      // 写入倍率
	Write5MRatio  float64 `bson:"write_5m_ratio,omitempty" json:"write_5m_ratio,omitempty"`   // 5分钟缓存写入倍率
	Write1HRatio  float64 `bson:"write_1h_ratio,omitempty" json:"write_1h_ratio,omitempty"`   // 1小时缓存写入倍率
	Write30MRatio float64 `bson:"write_30m_ratio,omitempty" json:"write_30m_ratio,omitempty"` // OpenAI 30分钟缓存写入倍率
	Write12HRatio float64 `bson:"write_12h_ratio,omitempty" json:"write_12h_ratio,omitempty"` // OpenAI 12小时缓存写入倍率
	Mode          string  `bson:"mode,omitempty"           json:"mode,omitempty"`             // 模式[all:全部, thinking:思考, non_thinking:非思考]
	Gt            int     `bson:"gt,omitempty"             json:"gt,omitempty"`               // 大于, 单位: k
	Lte           int     `bson:"lte,omitempty"            json:"lte,omitempty"`              // 小于等于, 单位: k
}

type ImagePricing struct {
	InputRatio  float64 `bson:"input_ratio,omitempty"  json:"input_ratio,omitempty"`  // 输入倍率
	OutputRatio float64 `bson:"output_ratio,omitempty" json:"output_ratio,omitempty"` // 输出倍率
}

type ImageGenerationPricing struct {
	Mode      string  `bson:"mode,omitempty"       json:"mode,omitempty"`       // 模式[size:按尺寸, pixel:按像素], 空为按尺寸
	Quality   string  `bson:"quality,omitempty"    json:"quality,omitempty"`    // 质量[high, medium, low, hd, standard]
	Width     int     `bson:"width,omitempty"      json:"width,omitempty"`      // 宽度
	Height    int     `bson:"height,omitempty"     json:"height,omitempty"`     // 高度
	PixelGte  string  `bson:"pixel_gte,omitempty"  json:"pixel_gte,omitempty"`  // 像素大于等于, 如 1024x1024
	PixelLte  string  `bson:"pixel_lte,omitempty"  json:"pixel_lte,omitempty"`  // 像素小于等于, 如 2048x2048, 空为不限制
	OnceRatio float64 `bson:"once_ratio,omitempty" json:"once_ratio,omitempty"` // 一次倍率
	IsDefault bool    `bson:"is_default,omitempty" json:"is_default,omitempty"` // 是否默认选项
}

type LayerDecompPricing struct {
	Mode      string  `bson:"mode,omitempty"       json:"mode,omitempty"`       // 模式[size:按尺寸, pixel:按像素], 空为按尺寸
	Quality   string  `bson:"quality,omitempty"    json:"quality,omitempty"`    // 质量[high, medium, low, hd, standard]
	Width     int     `bson:"width,omitempty"      json:"width,omitempty"`      // 宽度
	Height    int     `bson:"height,omitempty"     json:"height,omitempty"`     // 高度
	PixelGte  string  `bson:"pixel_gte,omitempty"  json:"pixel_gte,omitempty"`  // 像素大于等于, 如 1024x1024
	PixelLte  string  `bson:"pixel_lte,omitempty"  json:"pixel_lte,omitempty"`  // 像素小于等于, 如 2048x2048, 空为不限制
	OnceRatio float64 `bson:"once_ratio,omitempty" json:"once_ratio,omitempty"` // 一次倍率
	IsDefault bool    `bson:"is_default,omitempty" json:"is_default,omitempty"` // 是否默认选项
}

type VisionPricing struct {
	Mode      string  `bson:"mode,omitempty"       json:"mode,omitempty"`       // 模式[low, high, auto]
	OnceRatio float64 `bson:"once_ratio,omitempty" json:"once_ratio,omitempty"` // 一次倍率
	IsDefault bool    `bson:"is_default,omitempty" json:"is_default,omitempty"` // 是否默认选项
}

type AudioPricing struct {
	InputRatio          float64              `bson:"input_ratio,omitempty"           json:"input_ratio,omitempty"`           // 输入倍率
	OutputRatio         float64              `bson:"output_ratio,omitempty"          json:"output_ratio,omitempty"`          // 输出倍率
	IsRequestCharacters bool                 `bson:"is_request_characters,omitempty" json:"is_request_characters,omitempty"` // 始终按请求文本的字符数计费, 不采用上游返回的字符费用
	CharacterRate       float64              `bson:"character_rate,omitempty"        json:"character_rate,omitempty"`        // 每字符费用, 上游未返回字符费用时使用, 默认 1
	MinCharacters       int                  `bson:"min_characters,omitempty"        json:"min_characters,omitempty"`        // 最低计费字符数
	MinSeconds          float64              `bson:"min_seconds,omitempty"           json:"min_seconds,omitempty"`           // 最低计费时长, 单位: 秒
	Addons              []*AudioAddonPricing `bson:"addons,omitempty"                json:"addons,omitempty"`                // 附加项
}

type VideoPricing struct {
	InputRatio  float64 `bson:"input_ratio"  json:"input_ratio,omitempty"`  // 输入倍率
	OutputRatio float64 `bson:"output_ratio" json:"output_ratio,omitempty"` // 输出倍率
}

type VideoGenerationPricing struct {
	Mode       string  `bson:"mode,omitempty"       json:"mode,omitempty"`       // 模式[all:全部, no_video_input:不含视频, has_video_input:包含视频, resolution:按分辨率]
	Width      int     `bson:"width,omitempty"      json:"width,omitempty"`      // 宽度
	Height     int     `bson:"height,omitempty"     json:"height,omitempty"`     // 高度
	Resolution string  `bson:"resolution,omitempty" json:"resolution,omitempty"` // 分辨率
	OnceRatio  float64 `bson:"once_ratio"           json:"once_ratio,omitempty"` // 一次倍率
	IsDefault  bool    `bson:"is_default,omitempty" json:"is_default,omitempty"` // 是否默认选项

	// 以下为可选的细分条件, 为空表示不限; 多个档位同时满足时取条件最多的, 相同则取靠前的
	VideoInput   string `bson:"video_input,omitempty"   json:"video_input,omitempty"`   // 是否含输入视频[no_video_input:不含视频, has_video_input:包含视频], 用于按分辨率定价时区分
	DynamicRange string `bson:"dynamic_range,omitempty" json:"dynamic_range,omitempty"` // 动态范围[sdr, hdr]
	Audio        string `bson:"audio,omitempty"         json:"audio,omitempty"`         // 有无声音[on:有声, off:无声]
	ServedModel  string `bson:"served_model,omitempty"  json:"served_model,omitempty"`  // 上游实际服务型号

	InputRatio     float64 `bson:"input_ratio,omitempty"      json:"input_ratio,omitempty"`      // 输入视频每秒的倍率, 0为输入视频不单独计费
	IsExactSeconds bool    `bson:"is_exact_seconds,omitempty" json:"is_exact_seconds,omitempty"` // 按实际小数秒计费, 默认输出秒数向上取整

	IsInputMinOutput bool `bson:"is_input_min_output,omitempty" json:"is_input_min_output,omitempty"` // 有输入视频时, 输入秒数不足输出秒数的按输出秒数计费
}

// VideoPricingQuery 匹配视频生成价格档位的条件, 零值表示未知
type VideoPricingQuery struct {
	Width        int    `bson:"width,omitempty"         json:"width,omitempty"`         // 宽度
	Height       int    `bson:"height,omitempty"        json:"height,omitempty"`        // 高度
	Resolution   string `bson:"resolution,omitempty"    json:"resolution,omitempty"`    // 分辨率
	Mode         string `bson:"mode,omitempty"          json:"mode,omitempty"`          // 是否含输入视频[no_video_input:不含视频, has_video_input:包含视频]
	DynamicRange string `bson:"dynamic_range,omitempty" json:"dynamic_range,omitempty"` // 动态范围
	Audio        string `bson:"audio,omitempty"         json:"audio,omitempty"`         // 有无声音[on:有声, off:无声]
	ServedModel  string `bson:"served_model,omitempty"  json:"served_model,omitempty"`  // 上游实际服务型号
}

// VideoPricingSnapshot 创建任务时的全部价格档位和匹配条件, 任务完成后按上游实际用量重新匹配
type VideoPricingSnapshot struct {
	Pricings []*VideoGenerationPricing `bson:"pricings,omitempty" json:"pricings,omitempty"` // 价格档位
	Query    VideoPricingQuery         `bson:"query,omitempty"    json:"query,omitempty"`    // 创建时的匹配条件
}

type SearchPricing struct {
	ContextSize string  `bson:"context_size,omitempty" json:"context_size,omitempty"` // 上下文大小[high, medium, low]
	OnceRatio   float64 `bson:"once_ratio,omitempty"   json:"once_ratio,omitempty"`   // 一次倍率
	IsDefault   bool    `bson:"is_default,omitempty"   json:"is_default,omitempty"`   // 是否默认选项
}

type OncePricing struct {
	OnceRatio float64 `bson:"once_ratio,omitempty" json:"once_ratio,omitempty"` // 一次倍率
}

type BillingData struct {
	Path                   string
	ChatCompletionRequest  smodel.ChatCompletionRequest
	ImageGenerationRequest smodel.ImageGenerationRequest
	ImageEditRequest       smodel.ImageEditRequest
	ImageResponse          *smodel.ImageResponse
	ImageOutputCount       int // 流式生图已返回的最终图像数量(不含中间预览图), 中止计费时按此数量计费
	Completion             string
	ServiceTier            string
	AudioInput             string
	AudioMinute            float64
	AudioUsage             *AudioUsage
	EmbeddingRequest       smodel.EmbeddingRequest
	ModerationRequest      smodel.ModerationRequest
	Seconds                int
	Size                   string
	Resolution             string
	VideoMode              string
	DynamicRange           string // 视频动态范围[sdr, hdr]
	VideoAudio             string // 视频有无声音[on, off]
	Usage                  *smodel.Usage
	IsAborted              bool
	IsVolcEngine           bool
	VolcVideoCreateReq     *smodel.VolcVideoCreateReq
	IsAsync                bool
}

type Spend struct {
	CurrencySymbol       string                `bson:"currency_symbol,omitempty"         json:"currency_symbol,omitempty"`         // 货币符号
	ModelTimeRule        *TimeRule             `bson:"model_time_rule,omitempty"         json:"model_time_rule,omitempty"`         // 模型时段规则
	BillingRule          int                   `bson:"billing_rule,omitempty"            json:"billing_rule,omitempty"`            // 计费规则[1:按官方, 2:按系统]
	BillingMethods       []int                 `bson:"billing_methods,omitempty"         json:"billing_methods,omitempty"`         // 计费方式[1:按Tokens, 2:按次]
	BillingItems         []string              `bson:"billing_items,omitempty"           json:"billing_items,omitempty"`           // 计费项[text:文本, text_cache:文本缓存, tiered_text:阶梯文本, tiered_text_cache:阶梯文本缓存, image:图像, image_generation:图像生成, layer_decomp:图层拆分, image_cache:图像缓存, vision:识图, audio:音频, audio_cache:音频缓存, video:视频, video_generation:视频生成, video_cache:视频缓存, search:搜索, once:一次]
	Text                 *TextSpend            `bson:"text,omitempty"                    json:"text,omitempty"`                    // 文本
	TextCache            *CacheSpend           `bson:"text_cache,omitempty"              json:"text_cache,omitempty"`              // 文本缓存
	TieredText           *TextSpend            `bson:"tiered_text,omitempty"             json:"tiered_text,omitempty"`             // 阶梯文本
	TieredTextCache      *CacheSpend           `bson:"tiered_text_cache,omitempty"       json:"tiered_text_cache,omitempty"`       // 阶梯文本缓存
	Image                *ImageSpend           `bson:"image,omitempty"                   json:"image,omitempty"`                   // 图像
	ImageGeneration      *ImageGenerationSpend `bson:"image_generation,omitempty"        json:"image_generation,omitempty"`        // 图像生成
	LayerDecomp          *LayerDecompSpend     `bson:"layer_decomp,omitempty"            json:"layer_decomp,omitempty"`            // 图层拆分
	ImageCache           *CacheSpend           `bson:"image_cache,omitempty"             json:"image_cache,omitempty"`             // 图像缓存
	Vision               *VisionSpend          `bson:"vision,omitempty"                  json:"vision,omitempty"`                  // 识图
	Audio                *AudioSpend           `bson:"audio,omitempty"                   json:"audio,omitempty"`                   // 音频
	AudioCache           *CacheSpend           `bson:"audio_cache,omitempty"             json:"audio_cache,omitempty"`             // 音频缓存
	Video                *VideoSpend           `bson:"video,omitempty"                   json:"video,omitempty"`                   // 视频
	VideoGeneration      *VideoGenerationSpend `bson:"video_generation,omitempty"        json:"video_generation,omitempty"`        // 视频生成
	VideoCache           *CacheSpend           `bson:"video_cache,omitempty"             json:"video_cache,omitempty"`             // 视频缓存
	Search               *SearchSpend          `bson:"search,omitempty"                  json:"search,omitempty"`                  // 搜索
	Once                 *OnceSpend            `bson:"once,omitempty"                    json:"once,omitempty"`                    // 一次
	GroupId              string                `bson:"group_id,omitempty"                json:"group_id,omitempty"`                // 分组ID
	GroupName            string                `bson:"group_name,omitempty"              json:"group_name,omitempty"`              // 分组名称
	GroupTimeRule        *TimeRule             `bson:"group_time_rule,omitempty"         json:"group_time_rule,omitempty"`         // 分组时段规则
	GroupBillingMethods  []int                 `bson:"group_billing_methods,omitempty"   json:"group_billing_methods,omitempty"`   // 分组计费方式[1:按Tokens, 2:按次]
	AppKeyBillingMethods []int                 `bson:"app_key_billing_methods,omitempty" json:"app_key_billing_methods,omitempty"` // 密钥计费方式[1:按Tokens, 2:按次]
	IsUsageEstimated     bool                  `bson:"is_usage_estimated,omitempty"      json:"is_usage_estimated,omitempty"`      // 上游未返回有效用量, 按输入内容估算
	TotalSpendTokens     int                   `bson:"total_spend_tokens,omitempty"      json:"total_spend_tokens,omitempty"`      // 总花费Token数
}

type TextSpend struct {
	Pricing         *TextPricing `bson:"pricing,omitempty"          json:"pricing,omitempty"`          // 定价
	InputTokens     int          `bson:"input_tokens,omitempty"     json:"input_tokens,omitempty"`     // 输入Token数
	OutputTokens    int          `bson:"output_tokens,omitempty"    json:"output_tokens,omitempty"`    // 输出Token数
	ReasoningTokens int          `bson:"reasoning_tokens,omitempty" json:"reasoning_tokens,omitempty"` // 思考Token数
	SpendTokens     int          `bson:"spend_tokens,omitempty"     json:"spend_tokens,omitempty"`     // 花费Token数
}

type CacheSpend struct {
	Pricing        *CachePricing `bson:"pricing,omitempty"         json:"pricing,omitempty"`           // 定价
	ReadTokens     int           `bson:"read_tokens,omitempty"     json:"read_tokens,omitempty"`       // 读取/命中Token数
	WriteTokens    int           `bson:"write_tokens,omitempty"    json:"write_tokens,omitempty"`      // 写入Token数
	Write5MTokens  int           `bson:"write_5m_tokens,omitempty" json:"write_5m_tokens,omitempty"`   // 5分钟缓存写入Token数
	Write1HTokens  int           `bson:"write_1h_tokens,omitempty" json:"write_1h_tokens,omitempty"`   // 1小时缓存写入Token数
	Write30MTokens int           `bson:"write_30m_tokens,omitempty" json:"write_30m_tokens,omitempty"` // OpenAI 30分钟缓存写入Token数, 已包含在写入Token数里
	Write12HTokens int           `bson:"write_12h_tokens,omitempty" json:"write_12h_tokens,omitempty"` // OpenAI 12小时缓存写入Token数, 已包含在写入Token数里
	SpendTokens    int           `bson:"spend_tokens,omitempty"    json:"spend_tokens,omitempty"`      // 花费Token数
}

type ImageSpend struct {
	Pricing      *ImagePricing `bson:"pricing,omitempty"       json:"pricing,omitempty"`       // 定价
	InputTokens  int           `bson:"input_tokens,omitempty"  json:"input_tokens,omitempty"`  // 输入Token数
	OutputTokens int           `bson:"output_tokens,omitempty" json:"output_tokens,omitempty"` // 输出Token数
	SpendTokens  int           `bson:"spend_tokens,omitempty"  json:"spend_tokens,omitempty"`  // 花费Token数
}

type ImageGenerationSpend struct {
	Pricing     *ImageGenerationPricing `bson:"pricing,omitempty"      json:"pricing,omitempty"`      // 定价
	N           int                     `bson:"n,omitempty"            json:"n,omitempty"`            // 图像数
	SpendTokens int                     `bson:"spend_tokens,omitempty" json:"spend_tokens,omitempty"` // 花费Token数
}

type LayerDecompSpend struct {
	Pricing     *LayerDecompPricing `bson:"pricing,omitempty"      json:"pricing,omitempty"`      // 定价
	N           int                 `bson:"n,omitempty"            json:"n,omitempty"`            // 图像数
	SpendTokens int                 `bson:"spend_tokens,omitempty" json:"spend_tokens,omitempty"` // 花费Token数
}

type VisionSpend struct {
	Pricing     *VisionPricing `bson:"pricing,omitempty"      json:"pricing,omitempty"`      // 定价
	SpendTokens int            `bson:"spend_tokens,omitempty" json:"spend_tokens,omitempty"` // 花费Token数
}

type AudioSpend struct {
	Pricing      *AudioPricing `bson:"pricing,omitempty"       json:"pricing,omitempty"`       // 定价
	InputTokens  int           `bson:"input_tokens,omitempty"  json:"input_tokens,omitempty"`  // 输入Token数
	OutputTokens int           `bson:"output_tokens,omitempty" json:"output_tokens,omitempty"` // 输出Token数
	AddonTokens  int           `bson:"addon_tokens,omitempty"  json:"addon_tokens,omitempty"`  // 附加项花费Token数, 已包含在花费Token数中
	SpendTokens  int           `bson:"spend_tokens,omitempty"  json:"spend_tokens,omitempty"`  // 花费Token数
}

type VideoSpend struct {
	Pricing      *VideoPricing `bson:"pricing,omitempty"       json:"pricing,omitempty"`       // 定价
	InputTokens  int           `bson:"input_tokens,omitempty"  json:"input_tokens,omitempty"`  // 输入Token数
	OutputTokens int           `bson:"output_tokens,omitempty" json:"output_tokens,omitempty"` // 输出Token数
	SpendTokens  int           `bson:"spend_tokens,omitempty"  json:"spend_tokens,omitempty"`  // 花费Token数
}

type VideoGenerationSpend struct {
	Pricing     *VideoGenerationPricing `bson:"pricing,omitempty"      json:"pricing,omitempty"`      // 定价
	Seconds     int                     `bson:"seconds,omitempty"      json:"seconds,omitempty"`      // 秒数
	SpendTokens int                     `bson:"spend_tokens,omitempty" json:"spend_tokens,omitempty"` // 花费Token数

	InputSeconds  float64           `bson:"input_seconds,omitempty"  json:"input_seconds,omitempty"`  // 计费的输入视频秒数
	OutputSeconds float64           `bson:"output_seconds,omitempty" json:"output_seconds,omitempty"` // 计费的输出视频秒数
	Query         VideoPricingQuery `bson:"-" json:"-"`                                               // 匹配价格档位的条件
	IsUnpriced    bool              `bson:"-" json:"-"`                                               // 没有匹配的价格档位, 也没有默认档位

	IsEstimated bool `bson:"is_estimated,omitempty"   json:"is_estimated,omitempty"` // 上游没有返回用量, 按估算值计费
}

type SearchSpend struct {
	Pricing     *SearchPricing `bson:"pricing,omitempty"      json:"pricing,omitempty"`      // 定价
	SpendTokens int            `bson:"spend_tokens,omitempty" json:"spend_tokens,omitempty"` // 花费Token数
}

type OnceSpend struct {
	Pricing      *OncePricing `bson:"pricing,omitempty"       json:"pricing,omitempty"`       // 定价
	SpendTokens  int          `bson:"spend_tokens,omitempty"  json:"spend_tokens,omitempty"`  // 花费Token数
	InputTokens  int          `bson:"input_tokens,omitempty"  json:"input_tokens,omitempty"`  // 输入Token数
	OutputTokens int          `bson:"output_tokens,omitempty" json:"output_tokens,omitempty"` // 输出Token数
}
