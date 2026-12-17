package util

import (
	"context"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
	"github.com/gogf/gf/v2/net/gipv4"
	"github.com/gogf/gf/v2/os/gctx"
	"github.com/gogf/gf/v2/text/gstr"
	"github.com/iimeta/fastapi/v2/internal/config"
	"github.com/iimeta/fastapi/v2/utility/logger"
)

var localIp = "127.0.0.1"

func init() {

	ctx := gctx.New()

	if len(config.Cfg.Local.PublicIp) > 0 {

		for _, url := range config.Cfg.Local.PublicIp {

			response, _ := g.Client().Timeout(30*time.Second).Get(ctx, url)
			if response != nil {

				result := gstr.Trim(response.ReadAllString())
				if result != "" && gipv4.Validate(result) {
					localIp = result
					_ = response.Close()
					break
				}

				_ = response.Close()
			}
		}

	} else {
		if ip, err := gipv4.GetIntranetIp(); err != nil {
			logger.Error(ctx, err)
		} else {
			localIp = ip
		}
	}

	logger.Infof(ctx, "LOCAL_IP: %s", localIp)
}

func GetLocalIp() string {
	return localIp
}

// 从请求上下文获取真实客户端 IP.
func GetClientIpFromCtx(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	return GetClientIp(g.RequestFromCtx(ctx))
}

// 获取客户端 IP, 用于日志记录等, IP名单校验使用 GetClientIps
func GetClientIp(r *ghttp.Request) string {

	if ips := GetClientIps(r); len(ips) > 0 {
		return ips[0]
	}

	return ""
}

// 获取客户端候选 IP, 用于IP名单校验, 仅可信代理的转发头有效, X-Forwarded-For 与 X-Real-IP 不一致时都作为候选
func GetClientIps(r *ghttp.Request) []string {

	if r == nil {
		return nil
	}

	return resolveClientIps(r.GetRemoteIp(), forwardedForHeader(r.Header), realIpHeader(r.Header), getTrustedProxyRules())
}

// 从请求上下文获取客户端候选 IP
func GetClientIpsFromCtx(ctx context.Context) []string {

	if ctx == nil {
		return nil
	}

	return GetClientIps(g.RequestFromCtx(ctx))
}

// 合并所有 X-Forwarded-For 请求头. 部分代理(如 HAProxy option forwardfor)会新增一行而不是追加到已有请求头,
// Header.Get 只取第一行, 取到的是客户端伪造的值, 因此按顺序合并后再从右往左解析.
func forwardedForHeader(header http.Header) string {
	return strings.Join(header.Values("X-Forwarded-For"), ",")
}

// 取最后一个 X-Real-IP 请求头, 存在多个时最后一个才是离服务最近的代理添加的, 前面的可能由客户端伪造.
func realIpHeader(header http.Header) string {

	values := header.Values("X-Real-IP")
	if len(values) == 0 {
		return ""
	}

	return values[len(values)-1]
}

// 获取可信代理规则, 未配置时仅信任回环地址和本机IP
func getTrustedProxyRules() []*ipRule {

	if cfg := config.Cfg; cfg != nil && cfg.SysConfig != nil && cfg.TrustedProxy != nil {
		return trustedProxyCache.get(cfg.TrustedProxy.Ips)
	}

	return nil
}

// 判断是否为本机地址(回环或本机网卡 IP).
func IsLocalIp(ipStr string) bool {

	ip := parseForwardedIP(ipStr)
	if ip == nil {
		return false
	}

	if ip.IsLoopback() {
		return true
	}

	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return false
	}

	for _, addr := range addrs {

		ipnet, ok := addr.(*net.IPNet)
		if !ok || ipnet.IP.IsLoopback() {
			continue
		}

		if ipnet.IP.Equal(ip) {
			return true
		}
	}

	return false
}

func resolveClientIps(remoteIp, xForwardedFor, xRealIP string, trustedProxies []*ipRule) []string {

	remote := parseForwardedIP(remoteIp)
	if remote == nil {
		return nil
	}

	// TCP 对端不是可信代理时, 转发头可由客户端任意伪造, 一律忽略
	if !isTrustedProxy(remote, trustedProxies) {
		return []string{formatIP(remote)}
	}

	forwarded := clientIpFromForwarded(xForwardedFor, trustedProxies)
	realIp := parseForwardedIP(xRealIP)

	// 值为可信代理时不是客户端IP, 以另一个请求头为准
	forwardedIsClient := forwarded != nil && !isTrustedProxy(forwarded, trustedProxies)
	realIpIsClient := realIp != nil && !isTrustedProxy(realIp, trustedProxies)

	switch {
	case forwardedIsClient && realIpIsClient:
		if forwarded.Equal(realIp) {
			return []string{formatIP(forwarded)}
		}
		// 不一致时无法判断哪个是伪造的, 都作为候选
		return []string{formatIP(forwarded), formatIP(realIp)}
	case forwardedIsClient:
		return []string{formatIP(forwarded)}
	case realIpIsClient:
		return []string{formatIP(realIp)}
	case forwarded != nil:
		// 全部为可信代理, 如本机经反代访问
		return []string{formatIP(forwarded)}
	case realIp != nil:
		return []string{formatIP(realIp)}
	}

	return []string{formatIP(remote)}
}

// 从右往左跳过可信代理, 返回第一个不可信的 IP.
// 遇到非法值即停止, 其左侧内容不可信, 返回已确认的最远一跳; 全部都是可信代理时返回最左侧的 IP.
func clientIpFromForwarded(xForwardedFor string, trustedProxies []*ipRule) net.IP {

	var clientIp net.IP
	parts := strings.Split(xForwardedFor, ",")

	for i := len(parts) - 1; i >= 0; i-- {

		ip := parseForwardedIP(parts[i])
		if ip == nil {
			break
		}

		clientIp = ip

		if !isTrustedProxy(ip, trustedProxies) {
			break
		}
	}

	return clientIp
}

// 判断是否为可信代理, 回环地址和本机网卡 IP 始终可信, 其余按可信代理配置判断.
func isTrustedProxy(ip net.IP, trustedProxies []*ipRule) bool {

	if ip == nil {
		return false
	}

	ip16 := ip.To16()
	for _, rule := range trustedProxies {
		if rule.contains(ip16) {
			return true
		}
	}

	return IsLocalIp(ip.String())
}

func parseForwardedIP(s string) net.IP {

	s = strings.TrimSpace(s)
	if s == "" || strings.EqualFold(s, "unknown") {
		return nil
	}

	if strings.HasPrefix(s, "[") {
		end := strings.LastIndex(s, "]")
		if end > 1 {
			s = s[1:end]
		}
	} else if ip := net.ParseIP(s); ip != nil {
		return ip
	} else if host, _, err := net.SplitHostPort(s); err == nil {
		s = host
	}

	return net.ParseIP(s)
}

func formatIP(ip net.IP) string {

	if ip == nil {
		return ""
	}

	if v4 := ip.To4(); v4 != nil {
		return v4.String()
	}

	return ip.String()
}
