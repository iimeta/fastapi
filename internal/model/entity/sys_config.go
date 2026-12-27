package entity

import (
	"github.com/iimeta/fastapi/v2/internal/model/common"
)

type SysConfig struct {
	Id                        string                            `bson:"_id,omitempty"`                           // ID
	Core                      *common.Core                      `bson:"core,omitempty"`                          // 核心
	Http                      *common.Http                      `bson:"http,omitempty"`                          // HTTP
	Base                      *common.Base                      `bson:"base,omitempty"`                          // 基础
	Log                       *common.Log                       `bson:"log,omitempty"`                           // 日志
	AutoDisabledError         *common.AutoDisabledError         `bson:"auto_disabled_error,omitempty"`           // 自动禁用错误
	AutoRetryError            *common.AutoRetryError            `bson:"auto_retry_error,omitempty"`              // 自动重试错误
	NotRetryError             *common.NotRetryError             `bson:"not_retry_error,omitempty"`               // 不重试错误
	NotShieldError            *common.NotShieldError            `bson:"not_shield_error,omitempty"`              // 不屏蔽错误
	Quota                     *common.Quota                     `bson:"quota,omitempty"`                         // 额度
	ImageTask                 *common.ImageTask                 `bson:"image_task,omitempty"`                    // 绘图任务
	ImageStorage              *common.ImageStorage              `bson:"image_storage,omitempty"`                 // 绘图转储
	ImageUrl                  *common.ImageUrl                  `bson:"image_url,omitempty"`                     // 图像URL
	VideoUrl                  *common.VideoUrl                  `bson:"video_url,omitempty"`                     // 视频URL
	VideoTask                 *common.VideoTask                 `bson:"video_task,omitempty"`                    // 视频任务
	FileTask                  *common.FileTask                  `bson:"file_task,omitempty"`                     // 文件任务
	ModelAgentHealthCheckTask *common.ModelAgentHealthCheckTask `bson:"model_agent_health_check_task,omitempty"` // 模型代理健康检查任务
	ModelAgentSessionKeep     *common.ModelAgentSessionKeep     `bson:"model_agent_session_keep,omitempty"`      // 会话保持
	IpBlacklist               *common.IpBlacklist               `bson:"ip_blacklist,omitempty"`                  // IP黑名单
	TrustedProxy              *common.TrustedProxy              `bson:"trusted_proxy,omitempty"`                 // 可信代理
	ServiceUnavailable        *common.ServiceUnavailable        `bson:"service_unavailable,omitempty"`           // 暂停服务
	GeneralApi                *common.GeneralApi                `bson:"general_api,omitempty"`                   // 通用API
	ElevenLabs                *common.ElevenLabs                `bson:"elevenlabs,omitempty"`                    // ElevenLabs官方接口
	Debug                     *common.Debug                     `bson:"debug,omitempty"`                         // 调试
	Logger                    *common.Logger                    `bson:"logger,omitempty"`                        // 日志组件
	Creator                   string                            `bson:"creator,omitempty"`                       // 创建人
	Updater                   string                            `bson:"updater,omitempty"`                       // 更新人
	CreatedAt                 int64                             `bson:"created_at,omitempty"`                    // 创建时间
	UpdatedAt                 int64                             `bson:"updated_at,omitempty"`                    // 更新时间
}
