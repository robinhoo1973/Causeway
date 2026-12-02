package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/robinhoo1973/causeway/internal/core"
)

func TestTextSourcesMergeDedupAndSkipUnchanged(t *testing.T) {
	first := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("a.com\nb.com\n"))
	}))
	defer first.Close()
	second := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("b.com\nc.com\n"))
	}))
	defer second.Close()

	stateDir := t.TempDir()
	sources := []*core.Source{
		{Category: core.SourceChnlist, Name: "one", URL: first.URL, Enabled: true},
		{Category: core.SourceChnlist, Name: "two", URL: second.URL, Enabled: true},
	}
	client := first.Client()
	changed, unchanged, failed, err := (&Service{}).updateTextCategory(context.Background(), client, stateDir, core.SourceChnlist, sources)
	if err != nil || changed != 2 || unchanged != 0 || failed != 0 {
		t.Fatalf("first update: changed=%d unchanged=%d failed=%d err=%v", changed, unchanged, failed, err)
	}
	path := filepath.Join(stateDir, "rulesets", string(core.SourceChnlist)+".json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		Rules []map[string][]string `json:"rules"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		t.Fatal(err)
	}
	values := payload.Rules[0]["domain_suffix"]
	if len(values) != 3 || values[0] != "a.com" || values[1] != "b.com" || values[2] != "c.com" {
		t.Fatalf("merged values = %v", values)
	}

	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	changed, unchanged, failed, err = (&Service{}).updateTextCategory(context.Background(), client, stateDir, core.SourceChnlist, sources)
	if err != nil || changed != 0 || unchanged != 2 || failed != 0 {
		t.Fatalf("second update: changed=%d unchanged=%d failed=%d err=%v", changed, unchanged, failed, err)
	}
	stat, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !stat.ModTime().Equal(old) {
		t.Fatalf("ruleset was rewritten on unchanged update: %v", stat.ModTime())
	}
	if sources[0].Status != "unchanged" || sources[1].Status != "unchanged" {
		t.Fatalf("statuses = %q/%q", sources[0].Status, sources[1].Status)
	}
}

func TestSourceConfigReadyCountsUnchanged(t *testing.T) {
	cfg := core.SourceConfig{Sources: []core.Source{{Status: "ready"}, {Status: "unchanged"}, {Status: "failed"}}}
	if got := cfg.Ready(); got != 2 {
		t.Fatalf("Ready() = %d, want 2", got)
	}
}
