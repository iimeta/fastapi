package util

import (
	"bytes"
	"fmt"
	"net"
	"slices"
	"strings"
	"sync/atomic"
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

// 判断IP是否在白名单中, 白名单包含0.0.0.0时表示允许所有IP
func IsIpWhitelisted(clientIp string, values []string) bool {

	for _, value := range values {
		if strings.TrimSpace(value) == "0.0.0.0" {
			return true
		}
	}

	return IpListContains(clientIp, values)
}

// 已解析的全局IP黑名单, 每个请求都需判断, 解析结果缓存在内存中, 配置变更后重新解析
type ipBlacklist struct {
	values []string
	rules  []*ipRule
}

var ipBlacklistCache atomic.Pointer[ipBlacklist]

// 判断IP是否在全局IP黑名单中, 本机IP始终放行
func IsIpBlacklisted(clientIp string, values []string) bool {

	if len(values) == 0 {
		return false
	}

	// 命中后再判断是否本机, 避免每个请求都读取网卡信息
	return matchIpRules(clientIp, getIpBlacklistRules(values)) && !IsLocalIp(clientIp)
}

// 获取已解析的规则, 列表内容未变化时使用缓存, 变化后重新解析
func getIpBlacklistRules(values []string) []*ipRule {

	if cache := ipBlacklistCache.Load(); cache != nil && slices.Equal(cache.values, values) {
		return cache.rules
	}

	rules := parseIpRules(values)

	// 复制一份保存, 避免原切片被原地修改后缓存内容随之变化而无法识别
	ipBlacklistCache.Store(&ipBlacklist{
		values: slices.Clone(values),
		rules:  rules,
	})

	return rules
}
