package cmd

import (
	"context"
	"fmt"
	"net/http"
	"runtime"
	"strings"

	"github.com/gogf/gf/v2/encoding/gjson"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
	"github.com/gogf/gf/v2/net/gtrace"
	"github.com/gogf/gf/v2/os/gcmd"
	"github.com/gogf/gf/v2/os/gctx"
	"github.com/gogf/gf/v2/os/gtime"
	"github.com/gogf/gf/v2/text/gstr"
	ssand "github.com/iimeta/fastapi-sdk/v2/sand"
	"github.com/iimeta/fastapi/v2/internal/config"
	"github.com/iimeta/fastapi/v2/internal/consts"
	"github.com/iimeta/fastapi/v2/internal/controller/anthropic"
	"github.com/iimeta/fastapi/v2/internal/controller/audio"
	"github.com/iimeta/fastapi/v2/internal/controller/bailian"
	"github.com/iimeta/fastapi/v2/internal/controller/batch"
	"github.com/iimeta/fastapi/v2/internal/controller/chat"
	"github.com/iimeta/fastapi/v2/internal/controller/dashboard"
	"github.com/iimeta/fastapi/v2/internal/controller/elevenlabs"
	"github.com/iimeta/fastapi/v2/internal/controller/embedding"
	"github.com/iimeta/fastapi/v2/internal/controller/file"
	"github.com/iimeta/fastapi/v2/internal/controller/general"
	"github.com/iimeta/fastapi/v2/internal/controller/google"
	"github.com/iimeta/fastapi/v2/internal/controller/health"
	"github.com/iimeta/fastapi/v2/internal/controller/image"
	"github.com/iimeta/fastapi/v2/internal/controller/kling"
	"github.com/iimeta/fastapi/v2/internal/controller/minimax"
	"github.com/iimeta/fastapi/v2/internal/controller/moderation"
	"github.com/iimeta/fastapi/v2/internal/controller/openai"
	"github.com/iimeta/fastapi/v2/internal/controller/sand"
	"github.com/iimeta/fastapi/v2/internal/controller/typesafe"
	"github.com/iimeta/fastapi/v2/internal/controller/video"
	"github.com/iimeta/fastapi/v2/internal/controller/volcengine"
	"github.com/iimeta/fastapi/v2/internal/controller/xai"
	"github.com/iimeta/fastapi/v2/internal/errors"
	"github.com/iimeta/fastapi/v2/internal/logic/common"
	"github.com/iimeta/fastapi/v2/internal/model"
	"github.com/iimeta/fastapi/v2/internal/service"
	"github.com/iimeta/fastapi/v2/utility/logger"
	"github.com/iimeta/fastapi/v2/utility/redis"
	"github.com/iimeta/fastapi/v2/utility/util"
)

var (
	Main = gcmd.Command{
		Name:  "main",
		Usage: "main",
		Brief: "start http server",
		Func: func(ctx context.Context, parser *gcmd.Parser) (err error) {

			s := g.Server()

			if config.Cfg.Debug.Open {
				runtime.SetMutexProfileFraction(1) // (非必需)开启对锁调用的跟踪
				runtime.SetBlockProfileRate(1)     // (非必需)开启对阻塞操作的跟踪
				s.EnablePProf()
			}

			s.BindHookHandler("/*", ghttp.HookBeforeServe, beforeServeHook)

			s.SetServerRoot("./resource/index/")

			s.AddStaticPath("/public", "./resource/public")

			s.Group("/", func(g *ghttp.RouterGroup) {
				g.Middleware(middlewareHandlerResponse)
				g.Bind(
					health.NewV1(),
				)
			})

			s.BindHandler("/v1/realtime", func(r *ghttp.Request) {
				middleware(r)
				if err := service.Realtime().Realtime(r.GetCtx(), r, model.RealtimeRequest{
					Model: r.FormValue("model"),
				}, nil, nil); err != nil {
					err := errors.Error(r.GetCtx(), err)
					r.Response.Header().Set("Content-Type", "application/json")
					r.Response.WriteStatus(err.Status(), gjson.MustEncodeString(err))
					r.Exit()
				}
			})

			s.Group("/v1", func(v1 *ghttp.RouterGroup) {

				v1.Middleware(middlewareHandlerResponse)
				v1.Middleware(middleware)

				v1.Group("/", func(g *ghttp.RouterGroup) {
					g.Bind(
						dashboard.NewV1(),
						openai.NewV1(),
						anthropic.NewV1(),
						google.NewV1(),
						embedding.NewV1(),
						moderation.NewV1(),
						elevenlabs.NewV1(),
						general.NewV1(),
					)
				})

				v1.Group("/dashboard", func(g *ghttp.RouterGroup) {
					g.Bind(
						dashboard.NewV1(),
					)
				})

				v1.Group("/chat", func(g *ghttp.RouterGroup) {
					g.Bind(
						chat.NewV1(),
					)
				})

				v1.Group("/images", func(g *ghttp.RouterGroup) {
					g.Bind(
						image.NewV1(),
					)
				})

				v1.Group("/audio", func(g *ghttp.RouterGroup) {
					g.Bind(
						audio.NewV1(),
					)
				})

				v1.Group("/videos/generations", func(g *ghttp.RouterGroup) {
					g.Bind(
						xai.NewV1(),
					)
				})

				v1.Group("/videos", func(g *ghttp.RouterGroup) {
					g.Bind(
						video.NewV1(),
					)
				})

				v1.Group("/files", func(g *ghttp.RouterGroup) {
					g.Bind(
						file.NewV1(),
					)
				})

				v1.Group("/batches", func(g *ghttp.RouterGroup) {
					g.Bind(
						batch.NewV1(),
					)
				})

				v1.Group("/contents/generations", func(g *ghttp.RouterGroup) {
					g.Bind(
						volcengine.NewV1(),
					)
				})
			})

			s.Group("/v1beta", func(v1 *ghttp.RouterGroup) {
				v1.Middleware(middlewareHandlerResponse)
				v1.Middleware(middleware)
				v1.Bind(
					google.NewV1(),
				)
			})

			s.Group("/api/v3", func(v1 *ghttp.RouterGroup) {
				v1.Middleware(middlewareHandlerResponse)
				v1.Middleware(middleware)
				v1.Bind(
					volcengine.NewV1(),
				)
			})

			s.Group("/api/v1", func(v1 *ghttp.RouterGroup) {
				v1.Middleware(middlewareHandlerResponse)
				v1.Middleware(middleware)
				v1.Bind(
					bailian.NewV1(),
				)
			})

			s.Group("/v2", func(v2 *ghttp.RouterGroup) {
				v2.Middleware(middlewareHandlerResponse)
				v2.Middleware(middleware)
				v2.Bind(
					minimax.NewV1(),
					elevenlabs.NewV2(),
				)
			})

			s.Group("/kling", func(v1 *ghttp.RouterGroup) {
				v1.Middleware(middlewareHandlerResponse)
				v1.Middleware(middleware)
				v1.Bind(
					kling.NewV1(),
				)
				// 没有支持的官方路径明确返回不支持, 不能落到其他路由
				v1.ALL("/*", func(r *ghttp.Request) {
					common.WriteVideoNativeError(r, errors.ERR_NOT_FOUND)
				})
			})

			s.Group("/", func(g *ghttp.RouterGroup) {
				g.Middleware(middlewareHandlerResponse)
				g.Middleware(middleware)
				g.Map(sand.Routes())
				// 官方对路径存在但方法不对的请求返回 405
				for path, allow := range common.SandRoutes {
					for _, method := range []string{"GET", "POST", "PUT", "PATCH", "DELETE"} {
						if !strings.Contains(allow, method) {
							g.Map(map[string]any{method + ":" + path: common.SandMethodNotAllowed(allow)})
						}
					}
				}
			})

			// 请求体可能是压缩的, 由控制器自行读取和解析
			s.Group("/typesafe/v1", func(v1 *ghttp.RouterGroup) {
				v1.Middleware(middlewareHandlerResponse)
				v1.Middleware(middleware)
				v1.POST("/systemone", typesafe.NewV1().SystemOne)
				v1.GET("/models", typesafe.NewV1().Models)
			})

			s.Group("/{provider}/v1", func(v1 *ghttp.RouterGroup) {

				v1.Middleware(middlewareHandlerResponse)
				v1.Middleware(middleware)

				v1.Group("/files", func(g *ghttp.RouterGroup) {
					g.Bind(
						file.NewV1(),
					)
				})

				v1.Group("/batches", func(g *ghttp.RouterGroup) {
					g.Bind(
						batch.NewV1(),
					)
				})
			})

			if config.Cfg.ApiServerAddress != "" {
				s.SetAddr(config.Cfg.ApiServerAddress)
			}

			if _, err = redis.HSet(ctx, consts.SERVERS_KEY, g.Map{fmt.Sprintf("api:%s", util.GetLocalIp()): s.GetListenedAddress()}); err != nil {
				logger.Error(ctx, err)
			}

			s.Run()

			return nil
		},
	}
)

func beforeServeHook(r *ghttp.Request) {

	ctx := gctx.WithSpan(r.GetCtx(), "gctx.WithSpan")

	if traceId := r.Header.Get(consts.TRACE_ID); traceId != "" {
		ctx, _ = gtrace.WithTraceID(ctx, traceId)
	} else if requestId := r.Header.Get(consts.FASTAPI_REQUEST_ID); requestId != "" {
		ctx, _ = gtrace.WithTraceID(ctx, requestId)
	}

	r.SetCtx(ctx)
	r.SetCtxVar(consts.HOST_KEY, r.GetHost())

	logger.Infof(r.GetCtx(), "beforeServeHook ClientIps: %v, RemoteIp: %s, IsFile: %t, URI: %s", util.GetClientIps(r), r.GetRemoteIp(), r.IsFileRequest(), r.RequestURI)

	r.Response.Header().Set(consts.FASTAPI_REQUEST_ID, gtrace.GetTraceID(ctx))

	r.Response.CORSDefault()

	// GoFrame会把请求头X-Url-Path当作路由路径, 但不会修改r.URL.Path, 带上它可以让实际执行的接口
	// 与按r.URL.Path所做的校验(如额度检查)、所取的上游路径不一致, 因此带该请求头的请求一律拒绝
	if r.Header.Get(ghttp.HeaderXUrlPath) != "" {
		logger.Errorf(r.GetCtx(), "beforeServeHook reject request with header %s: %s, URI: %s", ghttp.HeaderXUrlPath, r.Header.Get(ghttp.HeaderXUrlPath), r.RequestURI)
		r.Response.WriteStatus(http.StatusBadRequest)
		r.ExitAll()
	}

	// IP黑名单拦截所有请求
	// 配置重新加载时会整体替换, 先取出再判断, 避免两次读取之间被替换为空
	if ipBlacklist := config.Cfg.IpBlacklist; ipBlacklist != nil && util.IsIpBlacklisted(util.GetClientIps(r), ipBlacklist.Ips) {
		logger.Errorf(r.GetCtx(), "beforeServeHook reject request with ip blacklist, ClientIps: %v, URI: %s", util.GetClientIps(r), r.RequestURI)
		err := errors.Error(r.GetCtx(), errors.ERR_FORBIDDEN)
		r.Response.Header().Set("Content-Type", "application/json")
		r.Response.WriteStatus(err.Status(), gjson.MustEncodeString(err))
		r.ExitAll()
	}

	elevenLabsHook(r)
}

// 返回错误, 官方原生请求按官方格式
func writeError(r *ghttp.Request, e error) {

	if common.IsElevenLabsNative(r) {
		common.WriteElevenLabsError(r, e)
		return
	}

	// 视频官方路径按各家官方格式
	if common.WriteVideoNativeError(r, e) {
		return
	}

	err := errors.Error(r.GetCtx(), e)
	r.Response.Header().Set("Content-Type", "application/json")
	r.Response.WriteStatus(err.Status(), gjson.MustEncodeString(err))
}

func middleware(r *ghttp.Request) {

	if config.Cfg.ServiceUnavailable.Open && !util.IpListContainsAll(util.GetClientIps(r), config.Cfg.ServiceUnavailable.IpWhitelist) {
		writeError(r, errors.ERR_SERVICE_UNAVAILABLE)
		r.Exit()
		return
	}

	logger.Debugf(r.GetCtx(), "r.Header: %v", r.Header)

	secretKey := strings.TrimPrefix(r.GetHeader("Authorization"), "Bearer ")

	// ElevenLabs 官方 SDK 的鉴权头
	if secretKey == "" && config.Cfg.ElevenLabs.IsOpen() {
		secretKey = r.Header.Get(elevenLabsKeyHeader)
	}

	// 官方原生请求先读取请求体, 超出大小限制时按官方格式返回
	if common.IsElevenLabsNative(r) {
		if err := readElevenLabsBody(r); err != nil {
			writeError(r, err)
			r.Exit()
			return
		}
	}

	if secretKey == "" {
		if key := r.Get("key"); key != nil {
			secretKey = key.String()
		}
	}

	if secretKey == "" {
		if token := r.Get("token"); token != nil {
			secretKey = token.String()
		}
	}

	if secretKey == "" {
		secretKey = r.Header.Get("x-api-key")
	}

	if secretKey == "" {
		secretKey = r.Header.Get("api-key")
	}

	if secretKey == "" {
		secretKey = r.Header.Get("x-goog-api-key")
	}

	if secretKey == "" {
		swp := r.Header.Values("Sec-Websocket-Protocol")
		if len(swp) > 0 {
			values := gstr.Split(swp[0], ", ")
			for _, value := range values {
				if gstr.HasPrefix(value, "openai-insecure-api-key") {
					split := gstr.Split(value, ".")
					if len(split) == 2 {
						secretKey = split[1]
					} else {
						secretKey = value
					}
				}
			}
		}
	}

	if secretKey == "" {
		writeError(r, errors.ERR_NOT_API_KEY)
		r.Exit()
		return
	}

	logger.Infof(r.GetCtx(), "middleware secretKey: %s", secretKey)

	// 计算接收耗时
	calcReceiveTime(r)

	if err := service.Auth().Authenticator(r.GetCtx(), secretKey); err != nil {
		writeError(r, err)
		r.Exit()
		return
	}

	if config.Cfg.Debug.Open {
		if common.IsVideoLogQuiet(r.URL.Path) {
			logger.Debugf(r.GetCtx(), "middleware url: %s, Content-Type: %s, Content-Length: %d", r.URL.Path, r.GetHeader("Content-Type"), r.ContentLength)
		} else if r.URL.Path == consts.ENDPOINT_TYPESAFE_SYSTEMONE {
			// 请求体可能是压缩内容或包含图片 base64, 不写入日志
			logger.Debugf(r.GetCtx(), "middleware url: %s, Content-Encoding: %s, len(body): %d", r.URL.Path, r.GetHeader("Content-Encoding"), len(r.GetBody()))
		} else if gstr.HasPrefix(r.GetHeader("Content-Type"), "application/json") {
			logger.Debugf(r.GetCtx(), "middleware url: %s, request body: %s", r.GetUrl(), r.GetBodyString())
		} else {
			logger.Debugf(r.GetCtx(), "middleware url: %s, Content-Type: %s, form data: %+v", r.GetUrl(), r.GetHeader("Content-Type"), parseMultipartFormData(r))
		}
	}

	if !config.Cfg.Base.AllowRequestAbort {
		r.SetCtx(gctx.NeverDone(r.GetCtx()))
	}

	r.Middleware.Next()
}

type defaultHandlerResponse struct {
	Code    any    `json:"code"    dc:"Error code"`
	Message string `json:"message" dc:"Error message"`
	Data    any    `json:"data"    dc:"Result data for certain request according API definition"`
}

func middlewareHandlerResponse(r *ghttp.Request) {

	r.Middleware.Next()

	// There's custom buffer content, it then exits current handler.
	if r.Response.BufferLength() > 0 {
		if config.Cfg.Debug.Open && !common.IsVideoLogQuiet(r.URL.Path) {
			if gstr.HasPrefix(r.Response.Header().Get("Content-Type"), "application/json") {
				logger.Debugf(r.GetCtx(), "middlewareHandlerResponse url: %s, response: %s", r.GetUrl(), r.Response.BufferString())
			}
		}
		return
	}

	var (
		msg  string
		err  = r.GetError()
		res  = r.GetHandlerResponse()
		code = errors.Error(r.GetCtx(), err)
	)

	if err != nil {

		if code == errors.Error(r.GetCtx(), errors.ERR_NIL) {
			code = errors.Error(r.GetCtx(), errors.ERR_INTERNAL_ERROR)
		}

		msg = err.Error()

		if gstr.Contains(msg, "timeout") || gstr.Contains(msg, "tcp") || gstr.Contains(msg, "http") ||
			gstr.Contains(msg, "connection") || gstr.Contains(msg, "failed") {
			msg = "The server is busy, please try again later"
		}

	} else {

		if r.Response.Status > 0 && r.Response.Status != http.StatusOK {

			msg = http.StatusText(r.Response.Status)

			switch r.Response.Status {
			case http.StatusNotFound:
				code = errors.Error(r.GetCtx(), errors.ERR_NOT_FOUND)
			case http.StatusForbidden:
				code = errors.Error(r.GetCtx(), errors.ERR_NOT_AUTHORIZED)
			default:
				code = errors.Error(r.GetCtx(), errors.ERR_UNKNOWN)
			}

			err = code.Unwrap()
			r.SetError(err)

		} else {
			code = errors.Error(r.GetCtx(), errors.NewError(200, 0, "success", "success", nil))
			msg = code.ErrMessage()
		}
	}

	if err != nil {

		// 音频已开始输出后不能再追加内容
		if common.IsElevenLabsNative(r) || r.Response.IsHijacked() || r.GetCtxVar(consts.RESPONSE_STARTED_KEY).Bool() {
			if common.IsElevenLabsNative(r) {
				common.WriteElevenLabsError(r, err)
			}
			return
		}

		// SSE 响应头已刷出后不能再改成 JSON, 否则会在流末尾追加一行非 event/data 的错误体
		if gstr.Contains(r.Response.Header().Get("Content-Type"), "text/event-stream") {
			if config.Cfg.Debug.Open {
				logger.Debugf(r.GetCtx(), "middlewareHandlerResponse url: %s, skip json error for sse, error: %v", r.GetUrl(), gjson.MustEncodeString(err))
			}
			return
		}

		if common.WriteVideoNativeError(r, err) {
			return
		}

		err := errors.Error(r.GetCtx(), err)

		if config.Cfg.Debug.Open {
			logger.Debugf(r.GetCtx(), "middlewareHandlerResponse url: %s, response: %s", r.GetUrl(), gjson.MustEncodeString(err))
		}

		r.Response.Header().Set("Content-Type", "application/json")
		r.Response.WriteStatus(err.Status(), gjson.MustEncodeString(err))

	} else {

		stream := r.GetCtxVar("stream")
		if stream == nil || !stream.Bool() {

			content := defaultHandlerResponse{
				Code:    code.ErrCode(),
				Message: msg,
				Data:    res,
			}

			if config.Cfg.Debug.Open && !common.IsVideoLogQuiet(r.URL.Path) {
				logger.Debugf(r.GetCtx(), "middlewareHandlerResponse url: %s, response: %s", r.GetUrl(), gjson.MustEncodeString(content))
			}

			r.Response.WriteJson(content)
		}
	}
}

func parseMultipartFormData(r *ghttp.Request) map[string]interface{} {

	formData := make(map[string]interface{})

	for k, v := range r.GetFormMap() {
		formData[k] = sanitizeFormValue(v)
	}

	if form := r.GetMultipartForm(); form != nil {
		for field, files := range form.File {

			fileNames := make([]string, 0, len(files))
			for _, file := range files {
				if file == nil {
					fileNames = append(fileNames, "")
				} else {
					fileNames = append(fileNames, file.Filename)
				}
			}

			if existing, ok := formData[field].([]string); ok {
				formData[field] = append(existing, fileNames...)
			} else {
				formData[field] = fileNames
			}
		}
	}

	return formData
}

func sanitizeFormValue(v interface{}) interface{} {
	switch val := v.(type) {
	case string:
		return sanitizeLogString(val)
	case []string:
		res := make([]string, len(val))
		for i, s := range val {
			res[i] = sanitizeLogString(s)
		}
		return res
	default:
		return v
	}
}

func sanitizeLogString(s string) string {
	replacer := strings.NewReplacer("\r\n", "\\n", "\r", "\\n", "\n", "\\n")
	return replacer.Replace(s)
}

func calcReceiveTime(r *ghttp.Request) {
	// Sand.ai 素材上传需要原样转发表单, 不能先解析
	if gstr.Contains(r.Header.Get("Content-Type"), "multipart/") && r.URL.Path != ssand.ASSET_PATH {
		r.GetMultipartForm()
	} else {
		_ = r.GetBody()
	}
	r.SetCtxVar(consts.RECEIVE_TIME_KEY, gtime.TimestampMilli()-r.EnterTime.TimestampMilli())
}
