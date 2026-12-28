package do

import (
	"github.com/gogf/gf/v2/util/gmeta"
	smodel "github.com/iimeta/fastapi-sdk/v2/model"
	"github.com/iimeta/fastapi/v2/internal/model/common"
)

type TaskVideo struct {
	gmeta.Meta         `collection:"task_video" bson:"-"`
	TraceId            string             `bson:"trace_id,omitempty"`              // 日志ID
	UserId             int                `bson:"user_id,omitempty"`               // 用户ID
	AppId              int                `bson:"app_id,omitempty"`                // 应用ID
	Model              string             `bson:"model,omitempty"`                 // 模型
	Action             string             `bson:"action,omitempty"`                // 接口
	VideoId            string             `bson:"video_id,omitempty"`              // 视频ID
	JobId              string             `bson:"job_id,omitempty"`                // 上游任务ID
	Width              int                `bson:"width,omitempty"`                 // 宽度
	Height             int                `bson:"height,omitempty"`                // 高度
	Seconds            int                `bson:"seconds,omitempty"`               // 秒数
	Prompt             string             `bson:"prompt,omitempty"`                // 提示
	Progress           int                `bson:"progress,omitempty"`              // 进度
	RemixedFromVideoId string             `bson:"remixed_from_video_id,omitempty"` // 混合ID
	Status             string             `bson:"status,omitempty"`                // 状态[queued:排队中, in_progress:进行中, completed:已完成, failed:已失败, expired:已过期, cancelled:已取消, deleted:已删除]
	CompletedAt        int64              `bson:"completed_at,omitempty"`          // 完成时间
	ExpiresAt          int64              `bson:"expires_at,omitempty"`            // 过期时间
	VideoUrl           string             `bson:"video_url,omitempty"`             // 视频地址
	FileName           string             `bson:"file_name,omitempty"`             // 文件名
	FilePath           string             `bson:"file_path,omitempty"`             // 文件路径
	InputFilePaths     []string           `bson:"input_file_paths,omitempty"`      // 输入文件路径列表
	RequestData        map[string]any     `bson:"request_data,omitempty"`          // 请求数据
	ResponseData       map[string]any     `bson:"response_data,omitempty"`         // 响应数据
	Error              *smodel.VideoError `bson:"error,omitempty"`                 // 错误信息
	ModelAgentId       string             `bson:"model_agent_id,omitempty"`        // 模型代理ID
	ModelAgent         *ModelAgent        `bson:"model_agent,omitempty"`           // 模型代理信息
	ProviderCode       string             `bson:"provider_code,omitempty"`         // 提交时渠道的厂商代码, 用于解析任务号和选择查询接口
	Format             string             `bson:"format,omitempty"`                // 请求数据的格式[openai:OpenAI格式, official:厂商官方格式], 旧任务为空
	Key                string             `bson:"key,omitempty"`                   // 提交时使用的上游密钥, 后续查询、取消固定使用
	SubmittedAt        int64              `bson:"submitted_at,omitempty"`          // 向上游提交的时间, 有值但没有上游任务ID表示提交结果不明, 不能自动重提
	VideoMode          string             `bson:"video_mode,omitempty"`            // 是否含输入视频[no_video_input:不含视频, has_video_input:包含视频]
	Rid                int                `bson:"rid,omitempty"`                   // 代理商ID
	Creator            string             `bson:"creator,omitempty"`               // 创建人
	Updater            string             `bson:"updater,omitempty"`               // 更新人
	CreatedAt          int64              `bson:"created_at,omitempty"`            // 创建时间
	UpdatedAt          int64              `bson:"updated_at,omitempty"`            // 更新时间

	Pricing *common.VideoPricingSnapshot `bson:"pricing,omitempty"` // 创建任务时的价格档位, 完成后按实际用量重新匹配

	LastFrameUrl  string `bson:"last_frame_url,omitempty"`  // 尾帧图地址
	LastFramePath string `bson:"last_frame_path,omitempty"` // 尾帧图文件路径

	CallbackUrl     string `bson:"callback_url,omitempty"`     // 客户端的回调地址, 由后台在任务状态变化时通知
	CallbackStatus  string `bson:"callback_status,omitempty"`  // 最近一次已通知的状态
	CallbackRetry   int    `bson:"callback_retry,omitempty"`   // 当前状态通知失败次数
	CallbackPending bool   `bson:"callback_pending,omitempty"` // 是否还有需要通知的状态

	ExternalTaskId string              `bson:"external_task_id,omitempty"` // 客户端自定义的任务ID, 同一密钥下唯一
	ExtraFiles     []*common.VideoFile `bson:"extra_files,omitempty"`      // 除主视频外转存的文件, 如水印视频、多个输出
	RefreshedAt    int64               `bson:"refreshed_at,omitempty"`     // 最近一次向上游刷新文件地址的时间
}
