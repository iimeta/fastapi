package do

import (
	"github.com/gogf/gf/v2/util/gmeta"
)

// SandAsset Sand.ai 素材, 主键为返回给客户端的素材号
type SandAsset struct {
	gmeta.Meta   `collection:"sand_asset" bson:"-"`
	Id           string      `bson:"_id,omitempty"`            // ID
	TraceId      string      `bson:"trace_id,omitempty"`       // 日志ID
	UserId       int         `bson:"user_id,omitempty"`        // 用户ID
	AppId        int         `bson:"app_id,omitempty"`         // 应用ID
	Model        string      `bson:"model,omitempty"`          // 上传时用于选择渠道的模型
	UpstreamId   string      `bson:"upstream_id,omitempty"`    // 上游素材号
	Bytes        int         `bson:"bytes,omitempty"`          // 表单大小
	ModelAgentId string      `bson:"model_agent_id,omitempty"` // 模型代理ID
	ModelAgent   *ModelAgent `bson:"model_agent,omitempty"`    // 模型代理信息
	Key          string      `bson:"key,omitempty"`            // 上传时使用的密钥
	Rid          int         `bson:"rid,omitempty"`            // 代理商ID
	Creator      string      `bson:"creator,omitempty"`        // 创建人
	Updater      string      `bson:"updater,omitempty"`        // 更新人
	CreatedAt    int64       `bson:"created_at,omitempty"`     // 创建时间
	UpdatedAt    int64       `bson:"updated_at,omitempty"`     // 更新时间
}
