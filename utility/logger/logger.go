package logger

import (
	"context"
	"encoding/json"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/os/gctx"
	"github.com/gogf/gf/v2/os/glog"
	"github.com/gogf/gf/v2/os/grpool"
	"github.com/iimeta/fastapi-sdk/v2/mask"
	"github.com/iimeta/fastapi/v2/internal/model/common"
)

func Debug(ctx context.Context, v ...any) {
	_ = grpool.AddWithRecover(gctx.NeverDone(ctx), func(ctx context.Context) {
		var compactV []any
		for _, item := range v {
			switch val := item.(type) {
			case string:
				var jsonObj any
				if err := json.Unmarshal([]byte(val), &jsonObj); err == nil {
					if compactJSON, err := json.Marshal(jsonObj); err == nil {
						compactV = append(compactV, string(compactJSON))
					} else {
						compactV = append(compactV, val)
					}
				} else {
					compactV = append(compactV, val)
				}
			case []byte:
				var jsonObj any
				if err := json.Unmarshal(val, &jsonObj); err == nil {
					if compactJSON, err := json.Marshal(jsonObj); err == nil {
						compactV = append(compactV, string(compactJSON))
					} else {
						compactV = append(compactV, val)
					}
				} else {
					compactV = append(compactV, val)
				}
			default:
				compactV = append(compactV, item)
			}
		}
		g.Log().Debug(ctx, mask.Args(compactV)...)
	}, nil)
}

func Info(ctx context.Context, v ...any) {
	g.Log().Info(ctx, mask.Args(v)...)
}

func Error(ctx context.Context, v ...any) {
	g.Log().Error(ctx, mask.Args(v)...)
}

func Debugf(ctx context.Context, format string, v ...any) {
	_ = grpool.AddWithRecover(gctx.NeverDone(ctx), func(ctx context.Context) {
		var compactV []any
		for _, item := range v {
			switch val := item.(type) {
			case string:
				var jsonObj any
				if err := json.Unmarshal([]byte(val), &jsonObj); err == nil {
					if compactJSON, err := json.Marshal(jsonObj); err == nil {
						compactV = append(compactV, string(compactJSON))
					} else {
						compactV = append(compactV, val)
					}
				} else {
					compactV = append(compactV, val)
				}
			case []byte:
				var jsonObj any
				if err := json.Unmarshal(val, &jsonObj); err == nil {
					if compactJSON, err := json.Marshal(jsonObj); err == nil {
						compactV = append(compactV, string(compactJSON))
					} else {
						compactV = append(compactV, val)
					}
				} else {
					compactV = append(compactV, val)
				}
			default:
				compactV = append(compactV, item)
			}
		}
		g.Log().Debugf(ctx, format, mask.Args(compactV)...)
	}, nil)
}

func Infof(ctx context.Context, format string, v ...any) {
	g.Log().Infof(ctx, format, mask.Args(v)...)
}

func Errorf(ctx context.Context, format string, v ...any) {
	g.Log().Errorf(ctx, format, mask.Args(v)...)
}

func Apply(ctx context.Context, cfg *common.LoggerConfig) {

	if cfg == nil {
		return
	}

	if cfg.Path != "" {
		if err := g.Log().SetPath(cfg.Path); err != nil {
			Errorf(ctx, "logger SetPath error: %v", err)
		}
	}

	if cfg.File != "" {
		g.Log().SetFile(cfg.File)
	}

	g.Log().SetStdoutPrint(cfg.Stdout)
	Infof(ctx, "logger applied, path: %s, file: %s, level: %s, stdout: %v", cfg.Path, cfg.File, cfg.Level, cfg.Stdout)

	if cfg.Level != "" {
		if err := g.Log().SetLevelStr(cfg.Level); err != nil {
			Errorf(ctx, "logger SetLevelStr error: %v", err)
		}
	}
}

// 服务器自身的访问日志和错误日志不经过上面的方法, 用处理器脱敏
func MaskHandler(ctx context.Context, in *glog.HandlerInput) {
	in.Content = mask.Text(in.Content)
	in.Values = mask.Args(in.Values)
	in.Stack = mask.Text(in.Stack)
	in.Next(ctx)
}
