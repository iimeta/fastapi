package common

import (
	smodel "github.com/iimeta/fastapi-sdk/v2/model"
)

type BeforeHandler struct {
}

type AfterHandler struct {
	ChatCompletionReq      smodel.ChatCompletionRequest
	ImageGenerationRequest smodel.ImageGenerationRequest
	ImageEditRequest       smodel.ImageEditRequest
	ImageResponse          smodel.ImageResponse
	ImageOutputCount       int // 流式生图已返回的最终图像数量(不含中间预览图)
	AudioInput             string
	AudioMinute            float64
	AudioText              string
	AudioUsage             *AudioUsage // 按官方接口用量计费, 不为空时按音频处理
	EmbeddingReq           smodel.EmbeddingRequest
	ModerationReq          smodel.ModerationRequest
	ChatCompletionRes      smodel.ChatCompletionResponse
	Completion             string
	MsgId                  string
	ServiceTier            string
	Action                 string
	IsAsync                bool
	ImageId                string
	ImageFilePaths         []string
	ImageExpiresAt         int64
	InputFilePaths         []string
	VideoId                string
	RemixedFromVideoId     string
	VideoMode              string
	DynamicRange           string // 视频动态范围[sdr, hdr]
	VideoAudio             string // 视频有无声音[on, off]
	VideoFormat            string // 视频请求数据的格式[openai, official]
	ExternalTaskId         string // 客户端自定义的任务ID
	IsTaskSaved            bool   // 任务已在请求内同步落库, 后置处理不再重复插入
	IsBillError            bool   // 上游拒绝了任务但已经产生费用, 按 Usage 计费, 没有任务需要落库
	IsVolcEngine           bool
	VolcVideoCreateReq     *smodel.VolcVideoCreateReq
	IsFile                 bool
	FileId                 string
	FileRes                smodel.FileResponse
	IsBatch                bool
	BatchId                string
	Prompt                 string
	Seconds                int
	Size                   string
	Resolution             string
	RequestData            map[string]any
	ResponseData           map[string]any
	Usage                  *smodel.Usage
	IsUsageEstimated       bool // 用量是否为估算
	Error                  error
	RetryInfo              *Retry
	Spend                  Spend
	IsSmartMatch           bool
	ConnTime               int64
	Duration               int64
	TotalTime              int64
	InternalTime           int64
	EnterTime              int64
	RequestIds             map[string]string
}
