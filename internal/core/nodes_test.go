package core

import "testing"

func TestNormalizeBuildsNodeLibrary(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Node = Node{Name: "active", Protocol: "trojan", Server: "node.example.net", Port: 443, Password: "secret"}
	cfg.Normalize()
	if len(cfg.Nodes) != 1 || cfg.Nodes[0].Name != "active" {
		t.Fatalf("active node not added to library: %#v", cfg.Nodes)
	}
	views := cfg.NodeViews()
	if len(views) != 1 || !views[0].Active {
		t.Fatalf("active marker missing: %#v", views)
	}
	if views[0].Password != "***" {
		t.Fatalf("password not masked: %q", views[0].Password)
	}
}

func TestNormalizeKeepsLibraryAndActive(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Nodes = []Node{
		{Name: "a", Protocol: "trojan", Server: "a.example.net", Port: 443, Password: "a"},
		{Name: "b", Protocol: "vless", Server: "b.example.net", Port: 443, UUID: "uuid"},
	}
	cfg.Node = cfg.Nodes[1]
	cfg.Normalize()
	views := cfg.NodeViews()
	if len(views) != 2 {
		t.Fatalf("unexpected node count: %d", len(views))
	}
	if views[0].Active || !views[1].Active {
		t.Fatalf("wrong active marker: %#v", views)
	}
}

func TestNormalizeFallsBackToFirstLibraryNode(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Nodes = []Node{{Name: "only", Protocol: "trojan", Server: "only.example.net", Port: 443, Password: "x"}}
	cfg.Normalize()
	if cfg.Node.Name != "only" {
		t.Fatalf("active node not selected: %#v", cfg.Node)
	}
}
