package app

import (
	"path/filepath"
	"testing"

	"github.com/robinhoo1973/causeway/internal/core"
)

func newNodeService(t *testing.T) *Service {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("CAUSEWAY_CONFIG_DIR", filepath.Join(dir, "config"))
	t.Setenv("CAUSEWAY_STATE_DIR", filepath.Join(dir, "state"))
	t.Setenv("CAUSEWAY_RUNTIME_DIR", filepath.Join(dir, "run"))
	return New()
}

func TestImportNodesAndActivate(t *testing.T) {
	svc := newNodeService(t)
	added, err := svc.ImportNodes([]core.Node{
		{Name: "a", Protocol: "trojan", Server: "a.example.net", Port: 443, Password: "a"},
		{Name: "b", Protocol: "vless", Server: "b.example.net", Port: 443, UUID: "uuid"},
	})
	if err != nil || added != 2 {
		t.Fatalf("import nodes: added=%d err=%v", added, err)
	}
	views := svc.Nodes()
	if len(views) != 2 || !views[0].Active {
		t.Fatalf("unexpected library: %#v", views)
	}
	if _, err := svc.ActivateNode("b"); err != nil {
		t.Fatal(err)
	}
	status := svc.Status()
	if status.Node.Name != "b" || status.Node.Server != "b.example.net" {
		t.Fatalf("active node not switched: %#v", status.Node)
	}
	for _, view := range status.Nodes {
		if view.Name == "b" && !view.Active {
			t.Fatalf("switched node not marked active: %#v", status.Nodes)
		}
	}
}

func TestImportNodeAddsToLibrary(t *testing.T) {
	svc := newNodeService(t)
	if _, err := svc.ImportNode("trojan://secret@node.example.net:443#first"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ImportNode("trojan://other@second.example.net:443#second"); err != nil {
		t.Fatal(err)
	}
	views := svc.Nodes()
	if len(views) != 2 {
		t.Fatalf("unexpected node count: %d", len(views))
	}
	if !views[1].Active || views[0].Active {
		t.Fatalf("wrong active marker: %#v", views)
	}
}
