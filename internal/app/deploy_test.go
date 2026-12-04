package app

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
	"testing"

	"github.com/robinhoo1973/causeway/internal/core"
)

func stubEngineCheck(t *testing.T, check func([]byte) error) {
	t.Helper()
	previous := engineCheck
	engineCheck = check
	t.Cleanup(func() { engineCheck = previous })
}

func newDeployService(t *testing.T) *Service {
	t.Helper()
	svc := newNodeService(t)
	if _, err := svc.SaveNode(core.Node{Name: "n1", Protocol: "trojan", Server: "a.example.net", Port: 443, Password: "secret"}); err != nil {
		t.Fatal(err)
	}
	return svc
}

func TestDeployRuntimeKeepsLastGoodWhenCheckFails(t *testing.T) {
	svc := newDeployService(t)
	stubEngineCheck(t, func([]byte) error { return nil })
	first, err := svc.DeployRuntime()
	if err != nil || first.Fallback || !first.Changed {
		t.Fatalf("first deploy = %+v, %v", first, err)
	}
	good, err := os.ReadFile(first.Path)
	if err != nil {
		t.Fatal(err)
	}
	if status := svc.Status(); len(status.Pending) != 0 || status.AppliedAt == "" {
		t.Fatalf("after deploy: pending=%v applied_at=%q", status.Pending, status.AppliedAt)
	}

	split := svc.Config().Split
	split.Mode = core.ModeGlobal
	if err := svc.SaveSplit(split); err != nil {
		t.Fatal(err)
	}
	if pending := svc.Status().Pending; !slices.Equal(pending, []string{"split"}) {
		t.Fatalf("pending = %v, want [split]", pending)
	}

	stubEngineCheck(t, func([]byte) error { return errors.New("engine says no") })
	if _, err := svc.publishRuntime(false); err == nil {
		t.Fatal("apply path published a config that failed the check")
	}
	result, err := svc.DeployRuntime()
	if err != nil || !result.Fallback || result.Warning == "" {
		t.Fatalf("start hook = %+v, %v; want fallback with warning", result, err)
	}
	if data, _ := os.ReadFile(result.Path); string(data) != string(good) {
		t.Fatal("start hook did not keep the last good runtime")
	}
	status := svc.Status()
	if status.DeployWarning == "" || !slices.Equal(status.Pending, []string{"split"}) {
		t.Fatalf("after fallback: warning=%q pending=%v", status.DeployWarning, status.Pending)
	}

	stubEngineCheck(t, func([]byte) error { return nil })
	if _, err := svc.DeployRuntime(); err != nil {
		t.Fatal(err)
	}
	if status := svc.Status(); status.DeployWarning != "" || len(status.Pending) != 0 {
		t.Fatalf("after a good deploy: warning=%q pending=%v", status.DeployWarning, status.Pending)
	}
}

func TestDeployRuntimeFailsWithoutLastGood(t *testing.T) {
	svc := newDeployService(t)
	stubEngineCheck(t, func([]byte) error { return errors.New("engine says no") })
	if _, err := svc.DeployRuntime(); err == nil {
		t.Fatal("start hook succeeded without any runtime that passed the check")
	}
	if _, err := os.Stat(svc.Store.Paths.Runtime("config.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unchecked runtime written: %v", err)
	}
}

func TestPinnedNetworkIsPendingUntilDeployed(t *testing.T) {
	svc := newDeployService(t)
	stubEngineCheck(t, func([]byte) error { return nil })
	if _, err := svc.DeployRuntime(); err != nil {
		t.Fatal(err)
	}
	if err := svc.PinNetwork(core.NetworkHome); err != nil {
		t.Fatal(err)
	}
	status := svc.Status()
	if !status.NetworkPinned || status.NetworkMode != core.NetworkHome || status.RunningMode != core.NetworkOffice {
		t.Fatalf("status = pinned %v mode %s running %s", status.NetworkPinned, status.NetworkMode, status.RunningMode)
	}
	if !slices.Equal(status.Pending, []string{"network"}) {
		t.Fatalf("pending = %v, want [network]", status.Pending)
	}
	// A pinned mode is never deployed implicitly by the network reconciler.
	state, _ := svc.readNetworkState()
	if err := svc.redeployForNetwork(state, true, true); err != nil {
		t.Fatal(err)
	}
	if err := svc.PinNetwork("bogus"); ErrorCode(err) != CodeInvalid {
		t.Fatalf("bogus pin: %v", err)
	}
	if err := svc.UnpinNetwork(); err != nil {
		t.Fatal(err)
	}
	if state, _ := svc.readNetworkState(); state.Pinned || state.Mode != core.NetworkHome {
		t.Fatalf("unpin changed the mode or kept the pin: %+v", state)
	}
}

func TestSaveSectionRejectsStaleRevision(t *testing.T) {
	svc := newDeployService(t)
	value, rev, err := svc.Section("split")
	if err != nil || rev == "" || rev != svc.Status().Revisions["split"] {
		t.Fatalf("section rev %q, status rev %q, err %v", rev, svc.Status().Revisions["split"], err)
	}
	split := value.(core.SplitConfig)
	split.Mode = core.ModeDirect
	data, _ := json.Marshal(split)
	if err := svc.SaveSection("split", data, rev); err != nil {
		t.Fatal(err)
	}
	split.Mode = core.ModeGlobal
	data, _ = json.Marshal(split)
	if err := svc.SaveSection("split", data, rev); ErrorCode(err) != CodeConflict {
		t.Fatalf("stale save: %v", err)
	}
	if svc.Config().Split.Mode != core.ModeDirect {
		t.Fatal("stale save overwrote the newer edit")
	}
	if err := svc.SaveSection("split", []byte(`{"mode":"smart","bogus":1}`), ""); ErrorCode(err) != CodeInvalid {
		t.Fatalf("unknown field: %v", err)
	}
	if err := svc.SaveSection("node", []byte(`{}`), ""); ErrorCode(err) != CodeInvalid {
		t.Fatalf("node section: %v", err)
	}
	// Revisions of one section do not change when another one does.
	_, dnsRev, _ := svc.Section("dns")
	if err := svc.SetSplitMode(core.ModeSmart); err != nil {
		t.Fatal(err)
	}
	if _, again, _ := svc.Section("dns"); again != dnsRev {
		t.Fatal("dns revision changed by a split edit")
	}
}

func TestSaveSourcesKeepsStoredDownloadResults(t *testing.T) {
	svc := newDeployService(t)
	sources := svc.Config().Sources
	if len(sources.Sources) == 0 {
		t.Skip("no default sources")
	}
	stale := sources
	stale.Sources = slices.Clone(sources.Sources)
	// A refresh finishes after the editor was opened.
	if err := svc.update(func(cfg *core.Config) error {
		cfg.Sources.Sources[0].Status, cfg.Sources.Sources[0].Count = "ready", 42
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	stale.Sources[0].Status, stale.Sources[0].Count = "failed", 0
	if err := svc.SaveSources(stale); err != nil {
		t.Fatal(err)
	}
	if got := svc.Config().Sources.Sources[0]; got.Status != "ready" || got.Count != 42 {
		t.Fatalf("stale editor overwrote refresh results: %+v", got)
	}
	moved := svc.Config().Sources
	moved.Sources = slices.Clone(moved.Sources)
	moved.Sources[0].URL = "https://mirror.example.net/list.txt"
	if err := svc.SaveSources(moved); err != nil {
		t.Fatal(err)
	}
	if got := svc.Config().Sources.Sources[0]; got.Status != "" || got.Count != 0 {
		t.Fatalf("results kept for a changed URL: %+v", got)
	}
}

func TestDeleteNode(t *testing.T) {
	svc := newDeployService(t)
	if _, err := svc.SaveNode(core.Node{Name: "n2", Protocol: "trojan", Server: "b.example.net", Port: 443, Password: "p"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ActivateNode("n1"); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteNode("n1"); ErrorCode(err) != CodeInvalid {
		t.Fatalf("deleting the active node: %v", err)
	}
	if err := svc.DeleteNode("missing"); ErrorCode(err) != CodeNotFound {
		t.Fatalf("deleting a missing node: %v", err)
	}
	if err := svc.DeleteNode("n2"); err != nil {
		t.Fatal(err)
	}
	if nodes := svc.Nodes(); len(nodes) != 1 || nodes[0].Name != "n1" {
		t.Fatalf("nodes = %+v", nodes)
	}
}
