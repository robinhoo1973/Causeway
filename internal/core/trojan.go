package core

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var (
	hostLabelRE = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?$`)
	paramNameRE = regexp.MustCompile(`^[a-z0-9]{1,48}$`)
)

type ParseResult struct {
	Node      Node
	Transport string
}

var allowedTrojanParams = map[string]bool{
	"type": true, "network": true, "transport": true, "security": true, "tls": true,
	"sni": true, "peer": true, "allowinsecure": true, "insecure": true, "skipcertverify": true,
	"fp": true, "fingerprint": true, "alpn": true, "host": true, "path": true,
	"servicename": true, "mode": true, "headertype": true, "encryption": true,
	"flow": true, "ed": true, "earlydata": true, "eh": true, "earlydataheadername": true,
	"remarks": true, "name": true, "plugin": true,
}

// UTLSFingerprints lists the uTLS client fingerprints that sing-box accepts.
var UTLSFingerprints = []string{"chrome", "firefox", "edge", "safari", "ios", "android", "360", "qq", "random", "randomized"}

var fingerprints = func() map[string]bool {
	set := make(map[string]bool, len(UTLSFingerprints))
	for _, name := range UTLSFingerprints {
		set[name] = true
	}
	return set
}()

func ParseTrojanURL(raw string) (ParseResult, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 32768 {
		return ParseResult{}, errors.New("链接为空或过长")
	}
	if strings.ContainsAny(raw, "\r\n\x00") {
		return ParseResult{}, errors.New("链接包含控制字符")
	}
	parts, err := url.Parse(raw)
	if err != nil {
		return ParseResult{}, fmt.Errorf("链接格式错误: %w", err)
	}
	if strings.ToLower(parts.Scheme) != "trojan" {
		return ParseResult{}, errors.New("只接受单节点 trojan:// 链接，不接受订阅 URL")
	}
	server := parts.Hostname()
	if server == "" {
		return ParseResult{}, errors.New("链接缺少服务器地址")
	}
	port := 0
	if value := parts.Port(); value != "" {
		port, err = strconv.Atoi(value)
		if err != nil || port < 1 || port > 65535 {
			return ParseResult{}, errors.New("端口必须在 1-65535 之间")
		}
	}
	if port == 0 {
		return ParseResult{}, errors.New("链接缺少 TCP 端口")
	}
	if parts.User == nil {
		return ParseResult{}, errors.New("链接缺少 Trojan 密码")
	}
	password := parts.User.Username()
	if password == "" || hasControl(password) {
		return ParseResult{}, errors.New("Trojan 密码为空或包含控制字符")
	}
	if parts.Path != "" && parts.Path != "/" {
		return ParseResult{}, errors.New("链接路径异常；传输路径应放在 path 参数")
	}
	server, err = normalizeHost(server)
	if err != nil {
		return ParseResult{}, err
	}

	fields := map[string]string{}
	query := parts.Query()
	keys := make([]string, 0, len(query))
	for key := range query {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		normalized := strings.ToLower(strings.NewReplacer("-", "", "_", "").Replace(key))
		if !paramNameRE.MatchString(normalized) {
			return ParseResult{}, fmt.Errorf("参数名非法: %s", key)
		}
		if !allowedTrojanParams[normalized] {
			return ParseResult{}, fmt.Errorf("不支持的链接参数: %s", normalized)
		}
		values := query[key]
		if len(values) != 1 {
			return ParseResult{}, fmt.Errorf("重复的链接参数: %s", normalized)
		}
		value := values[0]
		if hasControl(value) {
			return ParseResult{}, fmt.Errorf("参数 %s 包含控制字符", normalized)
		}
		fields[normalized] = value
	}

	option := func(names ...string) (string, error) {
		var found []string
		seen := map[string]bool{}
		for _, name := range names {
			if value := fields[name]; value != "" {
				if !seen[value] {
					seen[value] = true
					found = append(found, value)
				}
			}
		}
		if len(found) > 1 {
			return "", fmt.Errorf("参数冲突: %s", strings.Join(names, ", "))
		}
		if len(found) == 1 {
			return found[0], nil
		}
		return "", nil
	}

	security, err := option("security", "tls")
	if err != nil {
		return ParseResult{}, err
	}
	switch strings.ToLower(security) {
	case "", "tls", "true", "1":
	default:
		return ParseResult{}, errors.New("只支持 TLS 加密的 Trojan 节点")
	}
	for _, key := range []string{"allowinsecure", "insecure", "skipcertverify"} {
		switch strings.ToLower(fields[key]) {
		case "", "0", "false", "no":
		default:
			return ParseResult{}, errors.New("链接要求关闭证书校验，拒绝导入")
		}
	}
	if value := strings.ToLower(fields["encryption"]); value != "" && value != "none" {
		return ParseResult{}, errors.New("不支持的 Trojan encryption 参数")
	}
	if fields["flow"] != "" {
		return ParseResult{}, errors.New("不支持 flow 参数")
	}
	if value := strings.ToLower(fields["headertype"]); value != "" && value != "none" {
		return ParseResult{}, errors.New("不支持 TCP header 伪装")
	}

	transport, err := option("type", "network", "transport")
	if err != nil {
		return ParseResult{}, err
	}
	transport = strings.ToLower(transport)
	switch transport {
	case "raw":
		transport = "tcp"
	case "websocket":
		transport = "ws"
	case "h2":
		transport = "http"
	}
	pluginOptions := map[string]string{}
	if plugin := fields["plugin"]; plugin != "" {
		parts := strings.Split(plugin, ";")
		if !strings.EqualFold(parts[0], "obfs-local") {
			return ParseResult{}, errors.New("只支持 obfs-local WebSocket 插件格式")
		}
		for _, item := range parts[1:] {
			key, value, ok := strings.Cut(item, "=")
			key = strings.ToLower(key)
			if !ok || (key != "obfs" && key != "obfs-host" && key != "obfs-uri") {
				return ParseResult{}, errors.New("不支持或格式错误的 obfs-local 选项")
			}
			if _, exists := pluginOptions[key]; exists {
				return ParseResult{}, fmt.Errorf("重复的 obfs-local 选项: %s", key)
			}
			pluginOptions[key] = value
		}
		if !strings.EqualFold(pluginOptions["obfs"], "websocket") {
			return ParseResult{}, errors.New("只支持 obfs-local WebSocket 模式")
		}
		if transport != "" && transport != "ws" {
			return ParseResult{}, errors.New("插件与传输参数冲突")
		}
		transport = "ws"
	}
	if transport == "" {
		transport = "tcp"
	}
	switch transport {
	case "tcp", "ws", "grpc", "httpupgrade", "http":
	default:
		return ParseResult{}, errors.New("不支持的传输方式；支持 TCP、WebSocket、gRPC、HTTPUpgrade、HTTP/2")
	}

	host := fields["host"]
	path := fields["path"]
	for _, pair := range []struct {
		name   string
		value  string
		plugin string
	}{
		{"host", host, pluginOptions["obfs-host"]},
		{"path", path, pluginOptions["obfs-uri"]},
	} {
		if pair.value != "" && pair.plugin != "" && pair.value != pair.plugin {
			return ParseResult{}, fmt.Errorf("插件与 %s 参数冲突", pair.name)
		}
	}
	if host == "" {
		host = pluginOptions["obfs-host"]
	}
	if path == "" {
		path = pluginOptions["obfs-uri"]
	}
	serviceName := fields["servicename"]
	mode := strings.ToLower(fields["mode"])
	if transport == "tcp" && (host != "" || path != "" || serviceName != "" || mode != "") {
		return ParseResult{}, errors.New("纯 TCP 传输不能携带 host/path/serviceName/mode")
	}
	if transport != "grpc" && (serviceName != "" || mode != "") {
		return ParseResult{}, errors.New("serviceName/mode 只适用于 gRPC")
	}
	if transport == "grpc" && (host != "" || path != "" || (mode != "" && mode != "gun" && mode != "single")) {
		return ParseResult{}, errors.New("不支持的 gRPC host/path/mode")
	}
	if path != "" && !strings.HasPrefix(path, "/") {
		return ParseResult{}, errors.New("传输路径必须以 / 开头")
	}

	earlyDataText, err := option("ed", "earlydata")
	if err != nil {
		return ParseResult{}, err
	}
	earlyHeader, err := option("eh", "earlydataheadername")
	if err != nil {
		return ParseResult{}, err
	}
	earlyData := 0
	if earlyDataText != "" {
		earlyData, err = strconv.Atoi(earlyDataText)
		if err != nil || earlyData < 0 || earlyData > 65535 {
			return ParseResult{}, errors.New("WebSocket early-data 必须是 0-65535 的整数")
		}
	}
	if (earlyDataText != "" || earlyHeader != "") && transport != "ws" {
		return ParseResult{}, errors.New("early-data 仅支持 WebSocket")
	}
	if earlyHeader != "" && earlyData == 0 {
		return ParseResult{}, errors.New("early-data header 需要非零 early-data 大小")
	}
	if transport == "ws" && regexp.MustCompile(`(?:[?&])ed=`).MatchString(path) {
		return ParseResult{}, errors.New("不支持 path 内嵌 early-data，请使用 ed 参数")
	}

	sni, err := option("sni", "peer")
	if err != nil {
		return ParseResult{}, err
	}
	if sni == "" {
		sni = server
	}
	sni, err = normalizeHost(sni)
	if err != nil {
		return ParseResult{}, fmt.Errorf("TLS SNI: %w", err)
	}
	tls := TLS{ServerName: sni}
	fingerprint := strings.ToLower(mustOption(fields, "fp", "fingerprint"))
	if fingerprint != "" && fingerprint != "none" {
		if !fingerprints[fingerprint] {
			return ParseResult{}, errors.New("不支持的 TLS 指纹")
		}
		tls.Fingerprint = fingerprint
	}
	if alpn := fields["alpn"]; alpn != "" {
		for _, item := range strings.Split(alpn, ",") {
			item = strings.TrimSpace(item)
			if item == "" || len(item) > 255 {
				return ParseResult{}, errors.New("ALPN 列表非法")
			}
			if strings.EqualFold(item, "default") {
				if len(strings.Split(alpn, ",")) != 1 {
					return ParseResult{}, errors.New("default ALPN 不能与其他协议混用")
				}
				break
			}
			tls.ALPN = append(tls.ALPN, item)
		}
	}

	node := Node{
		Protocol:  "trojan",
		Name:      firstNonEmpty(parts.Fragment, fields["remarks"], fields["name"]),
		Server:    server,
		Port:      port,
		Password:  password,
		Transport: Transport{Type: transport},
		TLS:       tls,
	}
	switch transport {
	case "ws":
		node.Transport.Path = path
		if node.Transport.Path == "" {
			node.Transport.Path = "/"
		}
		node.Transport.Host = host
		node.Transport.EarlyData = earlyData
		if earlyData > 0 {
			node.Transport.EarlyHeader = firstNonEmpty(earlyHeader, "Sec-WebSocket-Protocol")
		}
	case "grpc":
		node.Transport.ServiceName = serviceName
	case "httpupgrade":
		node.Transport.Host = host
		node.Transport.Path = path
		if node.Transport.Path == "" {
			node.Transport.Path = "/"
		}
	case "http":
		node.Transport.Host = host
		node.Transport.Path = path
		if node.Transport.Path == "" {
			node.Transport.Path = "/"
		}
	}
	return ParseResult{Node: node, Transport: transport}, nil
}

func mustOption(fields map[string]string, names ...string) string {
	var found []string
	seen := map[string]bool{}
	for _, name := range names {
		if value := fields[name]; value != "" && !seen[value] {
			seen[value] = true
			found = append(found, value)
		}
	}
	if len(found) == 1 {
		return found[0]
	}
	return ""
}

func normalizeHost(value string) (string, error) {
	value = strings.TrimSuffix(strings.TrimSpace(value), ".")
	if value == "" {
		return "", errors.New("主机名为空")
	}
	if ip := net.ParseIP(value); ip != nil {
		return ip.String(), nil
	}
	if len(value) > 253 {
		return "", errors.New("主机名过长")
	}
	value = strings.ToLower(value)
	for _, label := range strings.Split(value, ".") {
		if len(label) == 0 || len(label) > 63 || !hostLabelRE.MatchString(label) {
			return "", fmt.Errorf("主机名非法: %s", value)
		}
	}
	return value, nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func hasControl(value string) bool {
	for _, r := range value {
		if r < 32 || r == 127 {
			return true
		}
	}
	return false
}
