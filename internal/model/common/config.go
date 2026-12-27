package common

import "time"

type Core struct {
	SecretKeyPrefix      string   `bson:"secret_key_prefix"      json:"secret_key_prefix"`      // 密钥前缀
	ErrorPrefix          string   `bson:"error_prefix"           json:"error_prefix"`           // 错误码前缀
	ReplaceErrorPrefixes []string `bson:"replace_error_prefixes" json:"replace_error_prefixes"` // 替换错误码前缀
	ChannelPrefix        string   `bson:"channel_prefix"         json:"channel_prefix"`         // 通道前缀
}

type Http struct {
	Timeout  time.Duration `bson:"timeout"   json:"timeout"`   // 超时时间, 单位: 秒
	ProxyUrl string        `bson:"proxy_url" json:"proxy_url"` // 代理地址
}

type Email struct {
	Open     bool          `bson:"open"      json:"open"`      // 开关
	Host     string        `bson:"host"      json:"host"`      // smtp.xxx.com
	Port     int           `bson:"port"      json:"port"`      // 端口号
	UserName string        `bson:"user_name" json:"user_name"` // 登录账号
	Password string        `bson:"password"  json:"password"`  // 登录密码
	FromName string        `bson:"from_name" json:"from_name"` // 发送人名称
	Interval time.Duration `bson:"interval"  json:"interval"`  // 发信间隔时间, 单位: 毫秒
}

type Statistics struct {
	Open        bool          `bson:"open"         json:"open"`         // 开关
	Cron        string        `bson:"cron"         json:"cron"`         // CRON表达式
	Limit       int64         `bson:"limit"        json:"limit"`        // 查询条数
	LockMinutes time.Duration `bson:"lock_minutes" json:"lock_minutes"` // 锁定时长, 单位: 分钟
}

type Base struct {
	ErrRetry                int           `bson:"err_retry"                   json:"err_retry"`                   // 错误重试次数
	ModelKeyErrDisable      int64         `bson:"model_key_err_disable"       json:"model_key_err_disable"`       // 模型密钥禁用次数
	ModelAgentErrDisable    int64         `bson:"model_agent_err_disable"     json:"model_agent_err_disable"`     // 模型代理禁用次数
	ModelAgentKeyErrDisable int64         `bson:"model_agent_key_err_disable" json:"model_agent_key_err_disable"` // 模型代理密钥禁用次数
	ShortTimeout            time.Duration `bson:"short_timeout"               json:"short_timeout"`               // 短连接超时时间, 单位: 秒
	LongTimeout             time.Duration `bson:"long_timeout"                json:"long_timeout"`                // 长连接超时时间, 单位: 秒
	AllowRequestAbort       bool          `bson:"allow_request_abort"         json:"allow_request_abort"`         // 允许请求中止
	IsCheckStreamEnd        bool          `bson:"is_check_stream_end" json:"is_check_stream_end"`                 // 是否检查流式结束标记, 开启后缺少结束标记的流按失败处理
	StreamFailedBillingRule int           `bson:"stream_failed_billing_rule" json:"stream_failed_billing_rule"`   // 流式失败计费规则[1:照常计费, 2:不计费, 3:上游返回usage才计费]
}

type Log struct {
	Open           bool          `bson:"open"            json:"open"`            // 开关
	TextRecords    []string      `bson:"text_records"    json:"text_records"`    // 文本日志记录内容
	TextReserve    time.Duration `bson:"text_reserve"    json:"text_reserve"`    // 文本日志保留天数
	ImageReserve   time.Duration `bson:"image_reserve"   json:"image_reserve"`   // 绘图日志保留天数
	AudioReserve   time.Duration `bson:"audio_reserve"   json:"audio_reserve"`   // 音频日志保留天数
	VideoReserve   time.Duration `bson:"video_reserve"   json:"video_reserve"`   // 视频日志保留天数
	FileReserve    time.Duration `bson:"file_reserve"    json:"file_reserve"`    // 文件日志保留天数
	BatchReserve   time.Duration `bson:"batch_reserve"   json:"batch_reserve"`   // 批处理日志保留天数
	GeneralReserve time.Duration `bson:"general_reserve" json:"general_reserve"` // 通用日志保留天数
	Status         []int         `bson:"status"          json:"status"`          // 删除日志状态
	Cron           string        `bson:"cron"            json:"cron"`            // CRON表达式
	Privacy        *LogPrivacy   `bson:"privacy"         json:"privacy"`         // 日志隐私
}

type UserLoginRegister struct {
	AccountLogin  bool `bson:"account_login"  json:"account_login"`  // 账密登录
	EmailLogin    bool `bson:"email_login"    json:"email_login"`    // 邮箱登录
	EmailRegister bool `bson:"email_register" json:"email_register"` // 邮箱注册
	EmailRetrieve bool `bson:"email_retrieve" json:"email_retrieve"` // 找回密码
	SessionExpire int  `bson:"session_expire" json:"session_expire"` // 会话过期, 单位: 秒
}

type UserShieldError struct {
	Open   bool     `bson:"open"   json:"open"`   // 开关
	Errors []string `bson:"errors" json:"errors"` // 错误
}

type AdminLogin struct {
	AccountLogin  bool `bson:"account_login"  json:"account_login"`  // 账密登录
	EmailLogin    bool `bson:"email_login"    json:"email_login"`    // 邮箱登录
	EmailRetrieve bool `bson:"email_retrieve" json:"email_retrieve"` // 找回密码
	SessionExpire int  `bson:"session_expire" json:"session_expire"` // 会话过期, 单位: 秒
}

type AutoDisabledError struct {
	Open   bool     `bson:"open"   json:"open"`   // 开关
	Errors []string `bson:"errors" json:"errors"` // 错误
}

type AutoEnableError struct {
	Open         bool          `bson:"open"          json:"open"`          // 开关
	EnableErrors []EnableError `bson:"enable_errors" json:"enable_errors"` // 启用错误
}

type EnableError struct {
	Cron       string        `bson:"cron"        json:"cron"`        // CRON表达式
	EnableTime time.Duration `bson:"enable_time" json:"enable_time"` // 启用时间, 单位: 秒
	Error      string        `bson:"error"       json:"error"`       // 错误
}

type AutoRetryError struct {
	Open   bool     `bson:"open"   json:"open"`   // 开关
	Errors []string `bson:"errors" json:"errors"` // 错误
}

type NotRetryError struct {
	Open   bool     `bson:"open"   json:"open"`   // 开关
	Errors []string `bson:"errors" json:"errors"` // 错误
}

type NotShieldError struct {
	Open             bool     `bson:"open"               json:"open"`                         // 开关
	Errors           []string `bson:"errors"             json:"errors"`                       // 错误
	WhitelistUserIds []int    `bson:"whitelist_user_ids" json:"whitelist_user_ids,omitempty"` // 白名单用户ID
	WhitelistKeys    []string `bson:"whitelist_keys"     json:"whitelist_keys,omitempty"`     // 白名单用户请求密钥
}

type Quota struct {
	Warning           bool          `bson:"warning"             json:"warning"`             // 额度预警开关
	Thresholds        []int         `bson:"thresholds"          json:"thresholds"`          // 额度预警档位, 单位: $
	ExpiredWarning    bool          `bson:"expired_warning"     json:"expired_warning"`     // 额度过期预警开关
	ExpiredThresholds []int         `bson:"expired_thresholds"  json:"expired_thresholds"`  // 额度过期预警档位, 单位: 天
	ExhaustedNotice   bool          `bson:"exhausted_notice"    json:"exhausted_notice"`    // 额度耗尽通知开关
	ExpiredNotice     bool          `bson:"expired_notice"      json:"expired_notice"`      // 额度过期通知开关
	ExpiredClear      bool          `bson:"expired_clear"       json:"expired_clear"`       // 额度过期清零开关
	ExpiredClearDefer time.Duration `bson:"expired_clear_defer" json:"expired_clear_defer"` // 额度过期清零延迟, 单位: 分钟
}

type ImageTask struct {
	Open                 bool          `bson:"open"                   json:"open"`                         // 开关
	Cron                 string        `bson:"cron"                   json:"cron"`                         // CRON表达式
	LockMinutes          time.Duration `bson:"lock_minutes"           json:"lock_minutes"`                 // 锁定时长, 单位: 分钟
	Timeout              time.Duration `bson:"timeout"                json:"timeout"`                      // 生成超时, 单位: 秒
	RetryCount           int           `bson:"retry_count"            json:"retry_count"`                  // 重试次数
	ConcurrencyLimit     int           `bson:"concurrency_limit"      json:"concurrency_limit"`            // 进行中数量限制, 0为不限制
	SubmitMode           int           `bson:"submit_mode"            json:"submit_mode"`                  // 提交模式: 1-同步 2-异步
	DataFormat           int           `bson:"data_format"            json:"data_format"`                  // 数据格式: 1-旧格式(form-data下载文件) 2-新格式(json传URL)
	IsEnableStorage      bool          `bson:"is_enable_storage"      json:"is_enable_storage"`            // 是否启用存储
	StorageDir           string        `bson:"storage_dir"            json:"storage_dir"`                  // 存储目录
	StorageBaseUrl       string        `bson:"storage_base_url"       json:"storage_base_url"`             // 访问地址
	StorageExpiresAt     time.Duration `bson:"storage_expires_at"     json:"storage_expires_at,omitempty"` // 存储过期时间, 单位: 分钟
	StorageExpiredDelete bool          `bson:"storage_expired_delete" json:"storage_expired_delete"`       // 存储过期删除开关
}

type ImageStorage struct {
	Open                 bool          `bson:"open"                   json:"open"`                         // 开关
	Cron                 string        `bson:"cron"                   json:"cron"`                         // CRON表达式
	LockMinutes          time.Duration `bson:"lock_minutes"           json:"lock_minutes"`                 // 锁定时长, 单位: 分钟
	DownloadTimeout      time.Duration `bson:"download_timeout"       json:"download_timeout"`             // 下载图片超时时间, 单位: 秒
	RetryCount           int           `bson:"retry_count"            json:"retry_count"`                  // 重试次数
	StorageDir           string        `bson:"storage_dir"            json:"storage_dir"`                  // 存储目录
	StorageBaseUrl       string        `bson:"storage_base_url"       json:"storage_base_url"`             // 访问地址
	StorageExpiresAt     time.Duration `bson:"storage_expires_at"     json:"storage_expires_at,omitempty"` // 存储过期时间, 单位: 分钟
	StorageExpiredDelete bool          `bson:"storage_expired_delete" json:"storage_expired_delete"`       // 存储过期删除开关
	IsReturnBase64       bool          `bson:"is_return_base64"       json:"is_return_base64"`             // 是否返回base64, 关闭后按用户response_format控制
	RawUserIds           []int         `bson:"raw_user_ids"           json:"raw_user_ids,omitempty"`       // 返回原始base64的用户ID名单: 命中后仍落盘并按URL记日志, 但回传体保留base64不替换
	RawKeys              []string      `bson:"raw_keys"               json:"raw_keys,omitempty"`           // 返回原始base64的用户请求密钥(sk-)名单: 命中后仍落盘并按URL记日志, 但回传体保留base64不替换
}

type ImageUrl struct {
	Open bool           `bson:"open" json:"open"` // 开关
	Urls []ImageUrlItem `bson:"urls" json:"urls"` // 图像URL替换列表
}

type ImageUrlItem struct {
	ReplaceUrl string `bson:"replace_url" json:"replace_url"` // 替换URL
	TargetUrl  string `bson:"target_url"  json:"target_url"`  // 目标URL
}

type VideoUrl struct {
	Open bool           `bson:"open" json:"open"` // 开关
	Urls []VideoUrlItem `bson:"urls" json:"urls"` // 视频URL替换列表
}

type VideoUrlItem struct {
	ReplaceUrl string `bson:"replace_url" json:"replace_url"` // 替换URL
	TargetUrl  string `bson:"target_url"  json:"target_url"`  // 目标URL
}

type VideoTask struct {
	Open                 bool          `bson:"open"                   json:"open"`                         // 开关
	Cron                 string        `bson:"cron"                   json:"cron"`                         // CRON表达式
	LockMinutes          time.Duration `bson:"lock_minutes"           json:"lock_minutes"`                 // 锁定时长, 单位: 分钟
	IsEnableStorage      bool          `bson:"is_enable_storage"      json:"is_enable_storage"`            // 是否启用存储
	StorageDir           string        `bson:"storage_dir"            json:"storage_dir"`                  // 存储目录
	StorageBaseUrl       string        `bson:"storage_base_url"       json:"storage_base_url"`             // 访问地址
	StorageExpiresAt     time.Duration `bson:"storage_expires_at"     json:"storage_expires_at,omitempty"` // 存储过期时间, 单位: 分钟
	StorageExpiredDelete bool          `bson:"storage_expired_delete" json:"storage_expired_delete"`       // 存储过期删除开关
}

type FileTask struct {
	Open                 bool          `bson:"open"                   json:"open"`                         // 开关
	Cron                 string        `bson:"cron"                   json:"cron"`                         // CRON表达式
	LockMinutes          time.Duration `bson:"lock_minutes"           json:"lock_minutes"`                 // 锁定时长, 单位: 分钟
	IsEnableStorage      bool          `bson:"is_enable_storage"      json:"is_enable_storage"`            // 是否启用存储
	StorageDir           string        `bson:"storage_dir"            json:"storage_dir"`                  // 存储目录
	StorageBaseUrl       string        `bson:"storage_base_url"       json:"storage_base_url"`             // 访问地址
	StorageExpiresAt     time.Duration `bson:"storage_expires_at"     json:"storage_expires_at,omitempty"` // 存储过期时间, 单位: 分钟
	StorageExpiredDelete bool          `bson:"storage_expired_delete" json:"storage_expired_delete"`       // 存储过期删除开关
}

type ModelAgentHealthCheckTask struct {
	Open              bool          `bson:"open"                json:"open"`                // 开关
	Cron              string        `bson:"cron"                json:"cron"`                // CRON表达式
	LockMinutes       time.Duration `bson:"lock_minutes"        json:"lock_minutes"`        // 锁定时长, 单位: 分钟
	ModelAgents       []string      `bson:"model_agents"        json:"model_agents"`        // 模型代理
	Models            []string      `bson:"models"              json:"models"`              // 测试模型
	DisableCount      int64         `bson:"disable_count"       json:"disable_count"`       // 失败禁用次数
	RemoveModelCount  int64         `bson:"remove_model_count"  json:"remove_model_count"`  // 模型移除次数
	AutoRecover       bool          `bson:"auto_recover"        json:"auto_recover"`        // 自动恢复
	RecoverCount      int64         `bson:"recover_count"       json:"recover_count"`       // 成功恢复次数
	RecoverModelCount int64         `bson:"recover_model_count" json:"recover_model_count"` // 模型恢复次数
	StatPeriod        time.Duration `bson:"stat_period"         json:"stat_period"`         // 统计周期, 单位: 分钟
	SmartCheck        bool          `bson:"smart_check"         json:"smart_check"`         // 智能检查
	TestMethod        int           `bson:"test_method"         json:"test_method"`         // 测试方式[1:FastAPI, 2:代理直连, 3:自定义]
	BaseUrl           string        `bson:"base_url"            json:"base_url"`            // API接口地址
	Key               string        `bson:"key"                 json:"key"`                 // API接口密钥
}

type ModelAgentSessionKeep struct {
	Open                   bool              `bson:"open"                      json:"open"`                      // 开关
	Mode                   string            `bson:"mode"                      json:"mode"`                      // 模式[rule:按规则, user:按用户]
	Ttl                    time.Duration     `bson:"ttl"                       json:"ttl"`                       // 会话保持时长, 单位: 秒
	FailTtl                time.Duration     `bson:"fail_ttl"                  json:"fail_ttl"`                  // 失败保持时长, 单位: 秒
	FailSwitchThreshold    int64             `bson:"fail_switch_threshold"     json:"fail_switch_threshold"`     // 失败切换阈值
	UserLimit              int64             `bson:"user_limit"                json:"user_limit"`                // 单用户上限
	AgentLimit             int64             `bson:"agent_limit"               json:"agent_limit"`               // 单代理上限
	GlobalLimit            int64             `bson:"global_limit"              json:"global_limit"`              // 全局总上限
	Rules                  []SessionKeepRule `bson:"rules"                     json:"rules"`                     // Mode="rule"时的规则列表
	EnableSystemPromptHash bool              `bson:"enable_system_prompt_hash" json:"enable_system_prompt_hash"` // Mode="rule"时, 无规则命中则用SystemPrompt哈希兜底
}

type SessionKeepRule struct {
	Name       string                 `bson:"name"        json:"name"`        // 规则名称
	ModelRegex []string               `bson:"model_regex" json:"model_regex"` // 模型名正则过滤
	PathRegex  []string               `bson:"path_regex"  json:"path_regex"`  // 请求路径正则过滤
	KeySources []SessionKeepKeySource `bson:"key_sources" json:"key_sources"` // Key提取源(有序, 首个命中生效)
	Transform  string                 `bson:"transform"   json:"transform"`   // 值转换[none, md5, prefix:N]
}

type SessionKeepKeySource struct {
	Type string `bson:"type" json:"type"` // body | header
	Key  string `bson:"key"  json:"key"`  // gjson路径 / Header名
}

type SessionKey struct {
	Raw    string // 完整Key字符串, 用于Redis key拼接和ZSET member
	UserId int    // 用户ID
	Mode   string // user | rule
}

type IpBlacklist struct {
	Ips []string `bson:"ips" json:"ips"` // IP黑名单
}

type TrustedProxy struct {
	Ips []string `bson:"ips" json:"ips"` // 可信代理
}

type ServiceUnavailable struct {
	Open        bool     `bson:"open"         json:"open"`         // 开关
	IpWhitelist []string `bson:"ip_whitelist" json:"ip_whitelist"` // IP白名单
}

type GeneralApi struct {
	Open        bool     `bson:"open"         json:"open"`         // 开关
	IpWhitelist []string `bson:"ip_whitelist" json:"ip_whitelist"` // IP白名单
}

type Debug struct {
	Open bool `bson:"open" json:"open"` // 开关
}

type Logger struct {
	Admin *LoggerConfig `bson:"admin,omitempty" json:"admin,omitempty"` // 管理端
	Api   *LoggerConfig `bson:"api,omitempty"   json:"api,omitempty"`   // API端
}

type LoggerConfig struct {
	Path   string `bson:"path"   json:"path"`   // 日志文件路径
	File   string `bson:"file"   json:"file"`   // 日志文件格式
	Level  string `bson:"level"  json:"level"`  // 日志输出级别
	Stdout bool   `bson:"stdout" json:"stdout"` // 是否同时输出到终端
}
