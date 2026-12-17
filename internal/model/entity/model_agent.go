package entity

import "github.com/iimeta/fastapi/v2/internal/model/common"

type ModelAgent struct {
	Id                       string                        `bson:"_id,omitempty"`                         // ID
	ProviderId               string                        `bson:"provider_id,omitempty"`                 // 提供商ID
	Name                     string                        `bson:"name,omitempty"`                        // 模型代理名称
	BaseUrl                  string                        `bson:"base_url,omitempty"`                    // 模型代理地址
	Path                     string                        `bson:"path,omitempty"`                        // 模型代理地址路径
	Endpoints                []string                      `bson:"endpoints,omitempty"`                   // 支持的端点, 空表示不限制
	Weight                   int                           `bson:"weight,omitempty"`                      // 权重
	BillingMethods           []int                         `bson:"billing_methods,omitempty"`             // 计费方式[1:按Tokens, 2:按次]
	Models                   []string                      `bson:"models,omitempty"`                      // 绑定模型
	IsEnableModelReplace     bool                          `bson:"is_enable_model_replace,omitempty"`     // 是否启用模型替换
	ReplaceModels            []string                      `bson:"replace_models,omitempty"`              // 替换模型
	TargetModels             []string                      `bson:"target_models,omitempty"`               // 目标模型
	IsEnableHealthCheck      bool                          `bson:"is_enable_health_check,omitempty"`      // 是否启用健康检查
	IsRemoveAbnormalModel    bool                          `bson:"is_remove_abnormal_model,omitempty"`    // 是否移除异常模型
	AbnormalModels           []string                      `bson:"abnormal_models,omitempty"`             // 异常模型
	IsEnableSessionKeep      bool                          `bson:"is_enable_session_keep,omitempty"`      // 是否启用会话保持
	SessionKeepConfig        *common.ModelAgentSessionKeep `bson:"session_keep_config,omitempty"`         // 会话保持配置
	IsNeverDisable           bool                          `bson:"is_never_disable,omitempty"`            // 是否永不禁用
	LbStrategy               int                           `bson:"lb_strategy,omitempty"`                 // 密钥负载均衡策略[1:轮询, 2:权重]
	IsEnableDataPassthrough  bool                          `bson:"is_enable_data_passthrough,omitempty"`  // 是否启用数据透传
	IsDisableReasoning       bool                          `bson:"is_disable_reasoning,omitempty"`        // 是否关闭推理
	ReqPassthroughParams     []string                      `bson:"req_passthrough_params,omitempty"`      // 请求透传参数
	ReqHeaderPassthroughMode int                           `bson:"req_header_passthrough_mode,omitempty"` // 请求头透传模式[1:全量, 2:指定]
	ReqHeaderPassthroughList []string                      `bson:"req_header_passthrough_list,omitempty"` // 请求头透传白名单
	ResPassthroughParams     []string                      `bson:"res_passthrough_params,omitempty"`      // 响应透传参数
	ResHeaderPassthroughMode int                           `bson:"res_header_passthrough_mode,omitempty"` // 响应头透传模式[1:全量, 2:指定]
	ResHeaderPassthroughList []string                      `bson:"res_header_passthrough_list,omitempty"` // 响应头透传白名单
	Remark                   string                        `bson:"remark,omitempty"`                      // 备注
	Status                   int                           `bson:"status,omitempty"`                      // 状态[1:正常, 2:禁用, -1:删除]
	IsAutoDisabled           bool                          `bson:"is_auto_disabled,omitempty"`            // 是否自动禁用
	AutoDisabledReason       string                        `bson:"auto_disabled_reason,omitempty"`        // 自动禁用原因
	Creator                  string                        `bson:"creator,omitempty"`                     // 创建人
	Updater                  string                        `bson:"updater,omitempty"`                     // 更新人
	CreatedAt                int64                         `bson:"created_at,omitempty"`                  // 创建时间
	UpdatedAt                int64                         `bson:"updated_at,omitempty"`                  // 更新时间
}
