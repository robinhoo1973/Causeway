package core

import "testing"

func TestParseCommonURLs(t *testing.T) {
	cases := []struct {
		raw      string
		protocol string
	}{
		{"vless://550e8400-e29b-41d4-a716-446655440000@example.com:443?security=tls&sni=example.com&type=ws&path=%2Fws#vless", "vless"},
		{"hysteria2://secret@example.com:443?sni=example.com#hy2", "hysteria2"},
		{"tuic://550e8400-e29b-41d4-a716-446655440000:secret@example.com:443?congestion_control=bbr&sni=example.com#tuic", "tuic"},
		{"socks5://user:pass@example.com:1080#socks", "socks"},
	}
	for _, item := range cases {
		result, err := ParseNodeURL(item.raw)
		if err != nil {
			t.Fatalf("%s: %v", item.protocol, err)
		}
		if result.Node.Protocol != item.protocol {
			t.Fatalf("%s: got %s", item.protocol, result.Node.Protocol)
		}
	}
}
