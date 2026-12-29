package consts

const (
	TRACE_ID               = "Trace-Id"
	FASTAPI_REQUEST_ID     = "X-Fastapi-Request-Id"
	HOST_KEY               = "host"
	RECEIVE_TIME_KEY       = "receive_time"
	ATTEMPT_START_KEY      = "attempt_start"
	ATTEMPT_INDEX_KEY      = "attempt_index"
	RID_KEY                = "rid"
	USER_ID_KEY            = "user_id"
	APP_ID_KEY             = "app_id"
	SECRET_KEY             = "sk"
	APP_IS_LIMIT_QUOTA_KEY = "app_is_limit_quota"
	KEY_IS_LIMIT_QUOTA_KEY = "key_is_limit_quota"
)

const (
	SESSION_RESELLER                   = "session_reseller"
	SESSION_USER                       = "session_user"
	SESSION_APP                        = "session_app"
	SESSION_APP_KEY                    = "session_app_key"
	SESSION_ERROR_MODEL_AGENTS         = "session_error_model_agents"
	SESSION_ERROR_KEYS                 = "session_error_keys"
	SESSION_MODEL_AGENT_BILLING_METHOD = "session_model_agent_billing_method"
	SESSION_KEEP_PREFERRED_KEY         = "session_keep_preferred_key"
	SESSION_KEEP_HIT                   = "session_keep_hit"
	SESSION_ENDPOINT                   = "session_endpoint"
	SESSION_MODEL_AGENT_FILTER         = "session_model_agent_filter"
)

// 会话保持Redis Key — fastapi-admin内对应常量: internal/consts/consts.go SESSION_KEEP_*
const (
	SESSION_KEEP_VALUE_PREFIX     = "session:agent:v:%s"                  // sk.Raw
	SESSION_KEEP_FAIL_PREFIX      = "session:agent:fail:%s:a:%s"          // sk.Raw, agentId
	SESSION_KEEP_KEY_FAIL_PREFIX  = "session:agent:key:fail:%s:a:%s:k:%s" // sk.Raw, agentId, keyId
	SESSION_KEEP_AGENT_SET_PREFIX = "session:agent:set:%s"                // agentId
	SESSION_KEEP_USER_AGENT_SET   = "session:agent:user:set:%d:a:%s"      // sk.UserId, agentId
	SESSION_KEEP_GLOBAL_SET       = "session:agent:global"
	SESSION_KEEP_LOCAL_KEY_PREFIX = "session_keep:%s" // sk.Raw

	CTX_SESSION_KEY = "ctx_session_key"
)

const (
	DEFAULT_MODEL       = "gpt-3.5-turbo"
	QUOTA_DEFAULT_UNIT  = 1000000.0 // $1 = 1M Tokens
	MAX_SPEND_TOKENS    = 1_000_000_000_000
	SERVERS_KEY         = "CORE:SERVERS"
	HEALTH_CHECK_HEADER = "X-Health-Check"
	MODEL_AGENT_HEADER  = "X-Model-Agent"
)

const (
	CHANGE_CHANNEL_CONFIG   = "admin:change:channel:config"
	CHANGE_CHANNEL_RESELLER = "admin:change:channel:reseller"
	CHANGE_CHANNEL_USER     = "admin:change:channel:user"
	CHANGE_CHANNEL_APP      = "admin:change:channel:app"
	CHANGE_CHANNEL_APP_KEY  = "admin:change:channel:app:key"
	CHANGE_CHANNEL_PROVIDER = "admin:change:channel:provider"
	CHANGE_CHANNEL_MODEL    = "admin:change:channel:model"
	CHANGE_CHANNEL_KEY      = "admin:change:channel:key"
	CHANGE_CHANNEL_AGENT    = "admin:change:channel:agent"
	CHANGE_CHANNEL_GROUP    = "admin:change:channel:group"
)

const (
	REFRESH_CHANNEL_API = "admin:refresh:channel:api"
)

const (
	SMART_HEALTH_AGENT_SUCCESS_KEY = "smart:health:agent:%s:success"    // 代理成功计数
	SMART_HEALTH_AGENT_FAIL_KEY    = "smart:health:agent:%s:fail"       // 代理失败计数
	SMART_HEALTH_MODEL_SUCCESS_KEY = "smart:health:model:%s:%s:success" // 模型成功计数
	SMART_HEALTH_MODEL_FAIL_KEY    = "smart:health:model:%s:%s:fail"    // 模型失败计数
)

const (
	VIDEO_FORMAT_OPENAI   = "openai"               // 视频任务请求数据为OpenAI格式, 提交时由适配器转换
	VIDEO_FORMAT_OFFICIAL = "official"             // 视频任务请求数据为厂商官方格式, 提交时原样发送
	VIDEO_TASK_NOT_FOUND  = "video_task_not_found" // 视频任务不存在
)

// 与后台共用, 修改时需要同步
const (
	SAND_LIMIT_KEY       = "sand:limit:{%s:%s}"       // Sand.ai 渠道的上游调用次数
	SAND_LIMIT_BLOCK_KEY = "sand:limit:{%s:%s}:block" // Sand.ai 渠道被上游限流后的退避
	SAND_LIMIT_RETRY_KEY = "sand:limit:{%s:%s}:retry" // Sand.ai 渠道连续被上游限流的次数
	SAND_NO_URL_KEY      = "sand:no_url:%s"           // Sand.ai 任务在上游已没有视频链接
)

const (
	ACTION_CREATE         = "create"
	ACTION_UPDATE         = "update"
	ACTION_DELETE         = "delete"
	ACTION_STATUS         = "status"
	ACTION_MODELS         = "models"
	ACTION_CACHE          = "cache"
	ACTION_REMIX          = "remix"
	ACTION_LIST           = "list"
	ACTION_RETRIEVE       = "retrieve"
	ACTION_CONTENT        = "content"
	ACTION_UPLOAD         = "upload"
	ACTION_CANCEL         = "cancel"
	ACTION_GENERATIONS    = "generations"
	ACTION_EDITS          = "edits"
	ACTION_COMPLETIONS    = "completions"
	ACTION_RESPONSES      = "responses"
	ACTION_MESSAGES       = "messages"
	ACTION_INTERACTIONS   = "interactions"
	ACTION_EMBEDDINGS     = "embeddings"
	ACTION_COMPACT        = "compact"
	ACTION_MODERATIONS    = "moderations"
	ACTION_SPEECH         = "speech"
	ACTION_TRANSCRIPTIONS = "transcriptions"
	ACTION_REALTIME       = "realtime"
	ACTION_SYSTEMONE      = "systemone"
)

// 支持的端点[OpenAI风格用规范化路径, Google用action, general用请求路径]
const (
	ENDPOINT_CHAT_COMPLETIONS     = "/v1/chat/completions"
	ENDPOINT_RESPONSES            = "/v1/responses"
	ENDPOINT_RESPONSES_COMPACT    = "/v1/responses/compact"
	ENDPOINT_MESSAGES             = "/v1/messages"
	ENDPOINT_IMAGE_GENERATIONS    = "/v1/images/generations"
	ENDPOINT_IMAGE_EDITS          = "/v1/images/edits"
	ENDPOINT_AUDIO_SPEECH         = "/v1/audio/speech"
	ENDPOINT_AUDIO_TRANSCRIPTIONS = "/v1/audio/transcriptions"
	ENDPOINT_VIDEO_GENERATIONS    = "/v1/videos"
	ENDPOINT_EMBEDDINGS           = "/v1/embeddings"
	ENDPOINT_MODERATIONS          = "/v1/moderations"
	ENDPOINT_REALTIME             = "/v1/realtime"
	ENDPOINT_INTERACTIONS         = "interactions"
	ENDPOINT_TYPESAFE_SYSTEMONE   = "/typesafe/v1/systemone"
)

const (
	RESPONSE_STARTED_KEY = "response_started" // 已开始向客户端输出响应(流式)
	GROUP_ATTEMPT_KEY    = "group_attempt"    // 分组重试: 当前分组尝试
)
