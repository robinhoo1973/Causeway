package core

import "testing"

func TestParseTrojanURL(t *testing.T) {
	result, err := ParseTrojanURL("trojan://secret@node.example.net:443?type=ws&path=%2Fws&sni=cdn.example.net&fp=chrome#Demo")
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	if result.Node.Server != "node.example.net" || result.Node.Port != 443 {
		t.Fatalf("unexpected endpoint: %+v", result.Node)
	}
	if result.Node.Password != "secret" {
		t.Fatalf("unexpected password")
	}
	if result.Transport != "ws" || result.Node.Transport.Path != "/ws" {
		t.Fatalf("unexpected transport: %+v", result.Node.Transport)
	}
	if result.Node.TLS.ServerName != "cdn.example.net" || result.Node.TLS.Fingerprint != "chrome" {
		t.Fatalf("unexpected tls: %+v", result.Node.TLS)
	}
	if result.Node.Name != "Demo" {
		t.Fatalf("unexpected name: %s", result.Node.Name)
	}
}

func TestParseTrojanRejectsInsecure(t *testing.T) {
	if _, err := ParseTrojanURL("trojan://secret@node.example.net:443?allowInsecure=1"); err == nil {
		t.Fatal("expected insecure link rejection")
	}
	if _, err := ParseTrojanURL("https://node.example.net"); err == nil {
		t.Fatal("expected non-trojan rejection")
	}
}

func TestBuildRuntimeConfig(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Node = Node{
		Server: "node.example.net", Port: 443, Password: "secret",
		Transport: Transport{Type: "ws", Path: "/ws", Host: "node.example.net"},
		TLS:       TLS{ServerName: "node.example.net"},
	}
	cfg.DNS.Enabled = false
	data, err := MarshalRuntimeConfig(&cfg, RuntimeOptions{NetworkMode: NetworkOffice, StateDir: t.TempDir()})
	if err != nil {
		t.Fatalf("build failed: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("empty config")
	}
}
