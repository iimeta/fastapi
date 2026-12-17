package util

import (
	"bytes"
	"errors"
	"fmt"
	"math/big"
	"net"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/gogf/gf/v2/os/gctx"
	"github.com/iimeta/fastapi/v2/utility/logger"
)

// IP名单规则, 支持指定IP、IP段(CIDR)、区间范围, IP黑名单、IP白名单统一使用该规则
type ipRule struct {
	ipNet *net.IPNet // IP段
	start net.IP     // 区间起始IP或指定IP
	end   net.IP     // 区间结束IP或指定IP
}

func (r *ipRule) contains(ip net.IP) bool {

	if r.ipNet != nil {
		return r.ipNet.Contains(ip)
	}

	return bytes.Compare(ip, r.start) >= 0 && bytes.Compare(ip, r.end) <= 0
}

// 解析单条规则
func parseIpRule(value string) (*ipRule, error) {

	value = strings.TrimSpace(value)

	if strings.Contains(value, "/") {

		_, ipNet, err := net.ParseCIDR(value)
		if err != nil {
			return nil, err
		}

		return &ipRule{ipNet: ipNet}, nil
	}

	if strings.Contains(value, "-") {

		ipRange := strings.Split(value, "-")
		if len(ipRange) != 2 {
			return nil, fmt.Errorf("invalid ip range: %s", value)
		}

		start := net.ParseIP(strings.TrimSpace(ipRange[0]))
		end := net.ParseIP(strings.TrimSpace(ipRange[1]))

		if start == nil || end == nil || (start.To4() == nil) != (end.To4() == nil) {
			return nil, fmt.Errorf("invalid ip range: %s", value)
		}

		start, end = start.To16(), end.To16()
		if bytes.Compare(start, end) > 0 {
			return nil, fmt.Errorf("invalid ip range: %s", value)
		}

		return &ipRule{start: start, end: end}, nil
	}

	ip := net.ParseIP(value)
	if ip == nil {
		return nil, fmt.Errorf("invalid ip: %s", value)
	}

	return &ipRule{start: ip.To16(), end: ip.To16()}, nil
}

// 解析规则列表, 格式不正确的规则忽略
func parseIpRules(values []string) []*ipRule {

	rules := make([]*ipRule, 0, len(values))

	for _, value := range values {

		if strings.TrimSpace(value) == "" {
			continue
		}

		if rule, err := parseIpRule(value); err == nil {
			rules = append(rules, rule)
		}
	}

	return rules
}

// 判断IP是否命中规则列表
func matchIpRules(clientIp string, rules []*ipRule) bool {

	if len(rules) == 0 {
		return false
	}

	ip := parseForwardedIP(clientIp)
	if ip == nil {
		return false
	}

	ip = ip.To16()

	for _, rule := range rules {
		if rule.contains(ip) {
			return true
		}
	}

	return false
}

// 整理IP名单, 去除首尾空格、空行和重复项, 并校验格式, name为名单名称, 用于错误提示
func NormalizeIpList(name string, values []string) ([]string, error) {

	result := make([]string, 0, len(values))
	exists := make(map[string]bool, len(values))

	for i, value := range values {

		value = strings.TrimSpace(value)
		if value == "" || exists[value] {
			continue
		}

		if _, err := parseIpRule(value); err != nil {
			return nil, fmt.Errorf("%s第 %d 行格式不正确: %s", name, i+1, value)
		}

		exists[value] = true
		result = append(result, value)
	}

	return result, nil
}

// 整理一行一个的IP白名单和IP黑名单文本, 返回校验后的名单
func NormalizeIpWhiteBlackList(ipWhitelist, ipBlacklist string) ([]string, []string, error) {

	whitelist, err := NormalizeIpList("IP白名单", strings.Split(ipWhitelist, "\n"))
	if err != nil {
		return nil, nil, err
	}

	blacklist, err := NormalizeIpList("IP黑名单", strings.Split(ipBlacklist, "\n"))
	if err != nil {
		return nil, nil, err
	}

	return whitelist, blacklist, nil
}

// 判断IP名单是否已配置, 历史数据中空名单可能存为[""]
func HasIpList(values []string) bool {

	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return true
		}
	}

	return false
}

// 判断IP是否在名单中, 格式不正确的规则忽略
func IpListContains(clientIp string, values []string) bool {
	return matchIpRules(clientIp, parseIpRules(values))
}

// 判断候选IP是否有任一在名单中, 用于黑名单
func IpListContainsAny(clientIps []string, values []string) bool {

	rules := parseIpRules(values)

	for _, clientIp := range clientIps {
		if matchIpRules(clientIp, rules) {
			return true
		}
	}

	return false
}

// 判断候选IP是否全部在名单中, 用于白名单
func IpListContainsAll(clientIps []string, values []string) bool {

	if len(clientIps) == 0 {
		return false
	}

	rules := parseIpRules(values)

	for _, clientIp := range clientIps {
		if !matchIpRules(clientIp, rules) {
			return false
		}
	}

	return true
}

// 判断候选IP是否全部在白名单中, 白名单包含0.0.0.0时表示允许所有IP
func IsIpWhitelisted(clientIps []string, values []string) bool {

	for _, value := range values {
		if strings.TrimSpace(value) == "0.0.0.0" {
			return true
		}
	}

	return IpListContainsAll(clientIps, values)
}

// 可信代理单条规则的最大范围
const (
	trustedProxyMinPrefixV4 = 8
	trustedProxyMinPrefixV6 = 24
)

// 计算规则的等效前缀长度
func ipRulePrefix(rule *ipRule) (isV4 bool, prefix int) {

	if rule.ipNet != nil {

		ones, bits := rule.ipNet.Mask.Size()

		if rule.ipNet.IP.To4() == nil {
			return false, ones
		}

		// IPv4映射的IPv6网段按IPv4计算
		if bits == net.IPv6len*8 {
			ones -= 96
		}

		return true, max(ones, 0)
	}

	start, end, bits := rule.start, rule.end, net.IPv6len*8
	if s4, e4 := start.To4(), end.To4(); s4 != nil && e4 != nil {
		start, end, bits, isV4 = s4, e4, net.IPv4len*8, true
	}

	// 区间范围按地址数量换算
	diff := new(big.Int).Sub(new(big.Int).SetBytes(end), new(big.Int).SetBytes(start))

	return isV4, bits - diff.BitLen()
}

// 校验可信代理规则, 不允许范围过大
func checkTrustedProxyRule(rule *ipRule) error {

	if rule.contains(net.IPv4zero.To16()) || rule.contains(net.IPv6unspecified) {
		return errors.New("不能包含 0.0.0.0 或 ::")
	}

	isV4, prefix := ipRulePrefix(rule)

	if isV4 && prefix < trustedProxyMinPrefixV4 {
		return fmt.Errorf("范围过大, IPv4 最大支持 /%d", trustedProxyMinPrefixV4)
	}

	if !isV4 && prefix < trustedProxyMinPrefixV6 {
		return fmt.Errorf("范围过大, IPv6 最大支持 /%d", trustedProxyMinPrefixV6)
	}

	return nil
}

// 整理可信代理名单, 不允许范围过大的规则
func NormalizeTrustedProxyList(name string, values []string) ([]string, error) {

	result, err := NormalizeIpList(name, values)
	if err != nil {
		return nil, err
	}

	for _, value := range result {

		rule, err := parseIpRule(value)
		if err != nil {
			return nil, err
		}

		if err = checkTrustedProxyRule(rule); err != nil {
			return nil, fmt.Errorf("%s%v, 规则: %s", name, err, value)
		}
	}

	return result, nil
}

// 解析可信代理规则, 跳过格式不正确或范围过大的规则
func parseTrustedProxyRules(values []string) []*ipRule {

	rules := make([]*ipRule, 0, len(values))

	for _, value := range values {

		if strings.TrimSpace(value) == "" {
			continue
		}

		rule, err := parseIpRule(value)
		if err == nil {
			err = checkTrustedProxyRule(rule)
		}

		if err != nil {
			logger.Errorf(gctx.New(), "可信代理规则已忽略: %s, error: %v", value, err)
			continue
		}

		rules = append(rules, rule)
	}

	return rules
}

// 已解析的IP名单缓存, 用于每个请求都需判断的名单(全局IP黑名单、可信代理), 配置变更后重新解析
type ipRulesCache struct {
	parse func(values []string) []*ipRule
	entry atomic.Pointer[ipRulesCacheEntry]
}

type ipRulesCacheEntry struct {
	values []string
	rules  []*ipRule
}

// 获取已解析的规则, 列表内容未变化时使用缓存, 变化后重新解析
func (c *ipRulesCache) get(values []string) []*ipRule {

	if entry := c.entry.Load(); entry != nil && slices.Equal(entry.values, values) {
		return entry.rules
	}

	rules := c.parse(values)

	// 复制一份保存, 避免原切片被原地修改后缓存内容随之变化而无法识别
	c.entry.Store(&ipRulesCacheEntry{
		values: slices.Clone(values),
		rules:  rules,
	})

	return rules
}

var (
	ipBlacklistCache  = ipRulesCache{parse: parseIpRules}
	trustedProxyCache = ipRulesCache{parse: parseTrustedProxyRules}
)

// 判断候选IP是否有任一在全局IP黑名单中, 本机IP始终放行
func IsIpBlacklisted(clientIps []string, values []string) bool {

	if len(values) == 0 {
		return false
	}

	rules := ipBlacklistCache.get(values)

	for _, clientIp := range clientIps {
		// 命中后再判断是否本机, 避免每个请求都读取网卡信息
		if matchIpRules(clientIp, rules) && !IsLocalIp(clientIp) {
			return true
		}
	}

	return false
}
