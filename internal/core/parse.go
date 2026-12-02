package core

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
)

func ParseNodeURL(raw string) (ParseResult, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ParseResult{}, errors.New("链接为空")
	}
	scheme := strings.ToLower(strings.SplitN(raw, "://", 2)[0])
	switch scheme {
	case "trojan":
		return ParseTrojanURL(raw)
	case "vless":
		return parseVLESS(raw)
	case "vmess":
		return parseVMess(raw)
	case "ss":
		return parseShadowsocks(raw)
	case "ssr":
		return ParseResult{}, errors.New("sing-box 1.14 已移除 ShadowsocksR，无法导入 ssr://")
	case "hysteria2", "hy2":
		return parseHysteria2(raw)
	case "tuic":
		return parseTUIC(raw)
	case "socks", "socks5":
		return parseSocks(raw)
	case "http", "https":
		return parseHTTPProxy(raw)
	default:
		return ParseResult{}, fmt.Errorf("不支持的链接协议: %s", scheme)
	}
}

func parseVLESS(raw string) (ParseResult, error) {
	parts, err := url.Parse(raw)
	if err != nil {
		return ParseResult{}, err
	}
	server, port, err := endpoint(parts)
	if err != nil {
		return ParseResult{}, err
	}
	uuid := parts.User.Username()
	if uuid == "" {
		return ParseResult{}, errors.New("VLESS 链接缺少 UUID")
	}
	q := parts.Query()
	if enc := strings.ToLower(q.Get("encryption")); enc != "" && enc != "none" {
		return ParseResult{}, errors.New("VLESS encryption 只支持 none")
	}
	security := strings.ToLower(q.Get("security"))
	if security != "" && security != "none" && security != "tls" && security != "reality" {
		return ParseResult{}, errors.New("VLESS security 只支持 none/tls/reality")
	}
	tls := TLS{ServerName: firstNonEmpty(q.Get("sni"), q.Get("peer"), server)}
	tls.Fingerprint = strings.ToLower(firstNonEmpty(q.Get("fp"), q.Get("fingerprint")))
	tls.Insecure = boolQuery(q, "allowinsecure", "insecure", "skipcertverify")
	tls.Reality = security == "reality"
	tls.PublicKey = q.Get("pbk")
	tls.ShortID = q.Get("sid")
	if security == "reality" {
		if tls.PublicKey == "" {
			return ParseResult{}, errors.New("Reality 链接缺少 pbk")
		}
	} else if security == "" || security == "none" {
		tls = TLS{}
	}
	if alpn := q.Get("alpn"); alpn != "" {
		for _, item := range strings.Split(alpn, ",") {
			if item = strings.TrimSpace(item); item != "" {
				tls.ALPN = append(tls.ALPN, item)
			}
		}
	}
	transport, err := transportFromQuery(q)
	if err != nil {
		return ParseResult{}, err
	}
	node := Node{
		Protocol: "vless", Name: parts.Fragment, Server: server, Port: port,
		UUID: uuid, Flow: q.Get("flow"), TLS: tls, Transport: transport,
	}
	return ParseResult{Node: node, Transport: transport.Type}, nil
}

func parseVMess(raw string) (ParseResult, error) {
	payload := strings.TrimPrefix(raw, "vmess://")
	if idx := strings.IndexByte(payload, '#'); idx >= 0 {
		payload = payload[:idx]
	}
	data, err := decodeBase64(strings.TrimSpace(payload))
	if err != nil {
		return ParseResult{}, fmt.Errorf("vmess 链接不是有效 Base64: %w", err)
	}
	var fields map[string]any
	if err := json.Unmarshal(data, &fields); err != nil {
		return ParseResult{}, fmt.Errorf("vmess JSON 无效: %w", err)
	}
	server := normalizeServer(jsonString(fields, "add"))
	if server == "" {
		return ParseResult{}, errors.New("vmess 缺少 add")
	}
	var errHost error
	server, errHost = normalizeHost(server)
	if errHost != nil {
		return ParseResult{}, errHost
	}
	port := jsonInt(fields, "port")
	if port < 1 || port > 65535 {
		return ParseResult{}, errors.New("vmess port 无效")
	}
	uuid := jsonString(fields, "id")
	if uuid == "" {
		return ParseResult{}, errors.New("vmess 缺少 id")
	}
	tls := TLS{}
	if strings.EqualFold(jsonString(fields, "tls"), "tls") || strings.EqualFold(jsonString(fields, "tls"), "reality") {
		tls.ServerName = firstNonEmpty(jsonString(fields, "sni"), server)
		tls.Fingerprint = strings.ToLower(jsonString(fields, "fp"))
		tls.Insecure = boolString(jsonString(fields, "allowInsecure"))
		for _, item := range strings.Split(jsonString(fields, "alpn"), ",") {
			if item = strings.TrimSpace(item); item != "" {
				tls.ALPN = append(tls.ALPN, item)
			}
		}
	}
	transport := transportFromValues(jsonString(fields, "net"), jsonString(fields, "host"), jsonString(fields, "path"), jsonString(fields, "serviceName"))
	node := Node{
		Protocol: "vmess", Name: jsonString(fields, "ps"), Server: server, Port: port,
		UUID: uuid, Security: jsonString(fields, "scy"), AlterID: jsonInt(fields, "aid"),
		TLS: tls, Transport: transport,
	}
	if node.Security == "" {
		node.Security = "auto"
	}
	return ParseResult{Node: node, Transport: transport.Type}, nil
}

func parseShadowsocks(raw string) (ParseResult, error) {
	payload := strings.TrimPrefix(raw, "ss://")
	name := ""
	if idx := strings.IndexByte(payload, '#'); idx >= 0 {
		if decoded, err := url.QueryUnescape(payload[idx+1:]); err == nil {
			name = decoded
		} else {
			name = payload[idx+1:]
		}
		payload = payload[:idx]
	}
	query := ""
	if idx := strings.IndexByte(payload, '?'); idx >= 0 {
		query = payload[idx+1:]
		payload = payload[:idx]
	}
	if !strings.Contains(payload, "@") {
		decoded, err := decodeBase64(payload)
		if err != nil {
			return ParseResult{}, fmt.Errorf("ss 链接 Base64 无效: %w", err)
		}
		payload = string(decoded)
	}
	at := strings.LastIndexByte(payload, '@')
	if at < 0 {
		return ParseResult{}, errors.New("ss 链接缺少密码或服务器")
	}
	userinfo := payload[:at]
	hostport := payload[at+1:]
	if decoded, err := decodeBase64(userinfo); err == nil {
		userinfo = string(decoded)
	} else if decoded, err := url.QueryUnescape(userinfo); err == nil {
		userinfo = decoded
	}
	method, password, ok := strings.Cut(userinfo, ":")
	if !ok || method == "" {
		return ParseResult{}, errors.New("ss 缺少 method:password")
	}
	server, port, err := splitHostPort(hostport)
	if err != nil {
		return ParseResult{}, err
	}
	node := Node{Protocol: "shadowsocks", Name: name, Server: server, Port: port, Method: method, Password: password}
	if query != "" {
		q, err := url.ParseQuery(query)
		if err == nil && q.Get("plugin") != "" {
			plugin := q.Get("plugin")
			parts := strings.SplitN(plugin, ";", 2)
			node.Plugin = parts[0]
			if len(parts) > 1 {
				node.PluginOpts = parts[1]
			}
		}
	}
	return ParseResult{Node: node, Transport: "tcp"}, nil
}

func parseHysteria2(raw string) (ParseResult, error) {
	parts, err := url.Parse(raw)
	if err != nil {
		return ParseResult{}, err
	}
	server, port, err := endpoint(parts)
	if err != nil {
		return ParseResult{}, err
	}
	password := parts.User.Username()
	if password == "" {
		return ParseResult{}, errors.New("Hysteria2 缺少密码")
	}
	q := parts.Query()
	tls := TLS{
		ServerName: firstNonEmpty(q.Get("sni"), q.Get("peer"), server),
		Insecure:   boolQuery(q, "insecure", "allowinsecure"),
	}
	for _, item := range strings.Split(q.Get("alpn"), ",") {
		if item = strings.TrimSpace(item); item != "" {
			tls.ALPN = append(tls.ALPN, item)
		}
	}
	node := Node{
		Protocol: "hysteria2", Name: parts.Fragment, Server: server, Port: port,
		Password: password, TLS: tls, Obfs: q.Get("obfs"), ObfsPassword: q.Get("obfs-password"),
	}
	return ParseResult{Node: node, Transport: "tcp"}, nil
}

func parseTUIC(raw string) (ParseResult, error) {
	parts, err := url.Parse(raw)
	if err != nil {
		return ParseResult{}, err
	}
	server, port, err := endpoint(parts)
	if err != nil {
		return ParseResult{}, err
	}
	uuid := parts.User.Username()
	password, _ := parts.User.Password()
	if uuid == "" || password == "" {
		return ParseResult{}, errors.New("TUIC 需要 uuid:password")
	}
	q := parts.Query()
	tls := TLS{
		ServerName: firstNonEmpty(q.Get("sni"), server),
		Insecure:   boolQuery(q, "insecure", "allowinsecure"),
	}
	for _, item := range strings.Split(firstNonEmpty(q.Get("alpn"), "h3"), ",") {
		if item = strings.TrimSpace(item); item != "" {
			tls.ALPN = append(tls.ALPN, item)
		}
	}
	node := Node{
		Protocol: "tuic", Name: parts.Fragment, Server: server, Port: port,
		UUID: uuid, Password: password, Congestion: firstNonEmpty(q.Get("congestion_control"), "bbr"), TLS: tls,
	}
	return ParseResult{Node: node, Transport: "tcp"}, nil
}

func parseSocks(raw string) (ParseResult, error) {
	parts, err := url.Parse(raw)
	if err != nil {
		return ParseResult{}, err
	}
	server, port, err := endpoint(parts)
	if err != nil {
		return ParseResult{}, err
	}
	password, _ := parts.User.Password()
	node := Node{
		Protocol: "socks", Name: parts.Fragment, Server: server, Port: port,
		Username: parts.User.Username(), Password: password,
	}
	return ParseResult{Node: node, Transport: "tcp"}, nil
}

func parseHTTPProxy(raw string) (ParseResult, error) {
	parts, err := url.Parse(raw)
	if err != nil {
		return ParseResult{}, err
	}
	server, port, err := endpoint(parts)
	if err != nil {
		return ParseResult{}, err
	}
	password, _ := parts.User.Password()
	node := Node{
		Protocol: "http", Name: parts.Fragment, Server: server, Port: port,
		Username: parts.User.Username(), Password: password,
	}
	return ParseResult{Node: node, Transport: "tcp"}, nil
}

func endpoint(parts *url.URL) (string, int, error) {
	server, err := normalizeHost(parts.Hostname())
	if err != nil {
		return "", 0, err
	}
	port, err := strconv.Atoi(parts.Port())
	if err != nil || port < 1 || port > 65535 {
		return "", 0, errors.New("端口必须在 1-65535 之间")
	}
	return server, port, nil
}

func splitHostPort(value string) (string, int, error) {
	host, portText, err := net.SplitHostPort(value)
	if err != nil {
		return "", 0, fmt.Errorf("主机端口格式错误: %w", err)
	}
	server, err := normalizeHost(host)
	if err != nil {
		return "", 0, err
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 {
		return "", 0, errors.New("端口无效")
	}
	return server, port, nil
}

func transportFromQuery(q url.Values) (Transport, error) {
	kind := strings.ToLower(firstNonEmpty(q.Get("type"), q.Get("network")))
	return transportFromValues(kind, q.Get("host"), q.Get("path"), q.Get("serviceName")), nil
}

func transportFromValues(kind, host, path, service string) Transport {
	switch strings.ToLower(kind) {
	case "", "tcp", "raw":
		return Transport{Type: "tcp"}
	case "websocket", "ws":
		return Transport{Type: "ws", Host: host, Path: firstNonEmpty(path, "/")}
	case "grpc":
		return Transport{Type: "grpc", ServiceName: service}
	case "httpupgrade":
		return Transport{Type: "httpupgrade", Host: host, Path: firstNonEmpty(path, "/")}
	case "http", "h2":
		return Transport{Type: "http", Host: host, Path: firstNonEmpty(path, "/")}
	default:
		return Transport{Type: kind}
	}
}

func boolQuery(q url.Values, names ...string) bool {
	for _, name := range names {
		if boolString(q.Get(name)) {
			return true
		}
	}
	return false
}

func boolString(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func decodeBase64(value string) ([]byte, error) {
	value = strings.TrimSpace(value)
	value = strings.TrimRight(value, "=")
	for _, encoding := range []*base64.Encoding{base64.RawURLEncoding, base64.RawStdEncoding} {
		if data, err := encoding.DecodeString(value); err == nil {
			return data, nil
		}
	}
	return nil, errors.New("invalid base64")
}

func jsonString(fields map[string]any, key string) string {
	switch value := fields[key].(type) {
	case string:
		return value
	case float64:
		return strconv.FormatInt(int64(value), 10)
	case json.Number:
		return value.String()
	default:
		return ""
	}
}

func jsonInt(fields map[string]any, key string) int {
	switch value := fields[key].(type) {
	case float64:
		return int(value)
	case string:
		parsed, _ := strconv.Atoi(value)
		return parsed
	case json.Number:
		parsed, _ := value.Int64()
		return int(parsed)
	default:
		return 0
	}
}

func normalizeServer(value string) string {
	return strings.TrimSpace(value)
}
