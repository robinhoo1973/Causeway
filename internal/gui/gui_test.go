package gui

import (
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	svcapp "github.com/robinhoo1973/causeway/internal/app"
	"github.com/robinhoo1973/causeway/internal/core"
	"github.com/robinhoo1973/causeway/internal/platform"
)

type fakeBackend struct {
	svcapp.Backend
	mu        sync.Mutex
	status    svcapp.ServiceStatus
	release   chan struct{}
	testCalls int
	savedLAN  *core.LANGatewayConfig
	savedNode *core.Node
	probes    int

	refreshRelease chan struct{}
}

func (f *fakeBackend) Status() svcapp.ServiceStatus {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.status
}

func (f *fakeBackend) setStatus(status svcapp.ServiceStatus) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status = status
}

func (f *fakeBackend) TestNode() (svcapp.CheckResult, error) {
	if f.release != nil {
		<-f.release
	}
	f.mu.Lock()
	f.testCalls++
	f.mu.Unlock()
	return svcapp.CheckResult{OK: true, Engine: "fake"}, nil
}

func (f *fakeBackend) SaveLANGateway(cfg core.LANGatewayConfig) error {
	f.savedLAN = &cfg
	return nil
}

func (f *fakeBackend) SaveNode(node core.Node) (core.NodeView, error) {
	f.savedNode = &node
	return node.View(), nil
}

func (f *fakeBackend) SetSplitMode(mode core.SplitMode) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status.Split.Mode = mode
	return nil
}

func (f *fakeBackend) ProbeSites() (svcapp.SiteProbeResult, error) {
	f.probes++
	return svcapp.SiteProbeResult{CheckedAt: time.Now()}, nil
}

func (f *fakeBackend) RefreshSources() (string, error) {
	<-f.refreshRelease
	return "更新完成：全部未变化", nil
}

func (f *fakeBackend) SaveDNS(core.DNSConfig) error { return nil }

func (f *fakeBackend) DNSLeakTest() (svcapp.LeakResult, error) {
	return svcapp.LeakResult{OK: true, Checks: []svcapp.LeakCheck{{Name: "系统 DNS 指向 TUN", OK: true, Status: svcapp.LeakPass}}}, nil
}

func (f *fakeBackend) Apply() (svcapp.ApplyResult, error) {
	return svcapp.ApplyResult{OK: true, Message: "applied"}, nil
}

func (f *fakeBackend) Logs(int) (string, error) { return "", nil }

func configuredStatus() svcapp.ServiceStatus {
	cfg := core.DefaultConfig()
	status := svcapp.ServiceStatus{
		Version: "test", Platform: "linux",
		Node:           core.NodeView{Protocol: "trojan", Name: "hk", Server: "hk.example.net", Port: 443, Password: core.MaskedSecret},
		NodeConfigured: true,
		Upstream:       cfg.Upstream, Split: cfg.Split, Bridge: cfg.Bridge, DNS: cfg.DNS,
		LANGatewayConfig: cfg.LANGateway, Sources: cfg.Sources,
		NetworkMode: core.NetworkHome,
		Services:    []platform.ServiceState{{Name: "causeway.service", Active: "active", OK: true}},
	}
	status.Nodes = []core.NodeView{status.Node}
	status.Nodes[0].Active = true
	return status
}

// newTestUI builds the window with the Fyne test driver. Its fyne.Do runs
// on the calling goroutine instead of a single UI goroutine, so background
// work runs inline here; tests that need real concurrency replace spawn.
func newTestUI(t *testing.T, backend *fakeBackend, page string) *App {
	t.Helper()
	previous := spawn
	spawn = func(work func()) { work() }
	t.Cleanup(func() { spawn = previous })
	ui := &App{
		fyneApp: test.NewTempApp(t), svc: backend, current: page,
		navButtons: map[string]*navItem{}, tabIndex: map[string]int{},
	}
	ui.status = backend.Status()
	ui.status.Normalize()
	ui.win = test.NewTempWindow(t, nil)
	ui.win.SetContent(ui.buildRoot())
	if ui.guide != nil {
		ui.guide.watchDisabled = true
	}
	return ui
}

func findAll[T any](object fyne.CanvasObject) []T {
	var found []T
	var walk func(fyne.CanvasObject)
	walk = func(object fyne.CanvasObject) {
		if value, ok := object.(T); ok {
			found = append(found, value)
		}
		switch item := object.(type) {
		case *fyne.Container:
			for _, child := range item.Objects {
				walk(child)
			}
		case fyne.Widget:
			for _, child := range test.WidgetRenderer(item).Objects() {
				walk(child)
			}
		}
	}
	walk(object)
	return found
}

func findButton(t *testing.T, object fyne.CanvasObject, text string) *widget.Button {
	t.Helper()
	for _, btn := range findAll[*widget.Button](object) {
		if btn.Text == text {
			return btn
		}
	}
	t.Fatalf("button %q not found", text)
	return nil
}

func labelTexts(object fyne.CanvasObject) []string {
	var texts []string
	for _, label := range findAll[*widget.Label](object) {
		texts = append(texts, label.Text)
	}
	return texts
}

func TestBackendCallsDoNotBlockTheWindow(t *testing.T) {
	backend := &fakeBackend{status: configuredStatus(), release: make(chan struct{})}
	ui := newTestUI(t, backend, "node")
	var wg sync.WaitGroup
	spawn = func(work func()) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			work()
		}()
	}
	btn := ui.checkNodeButton("检查节点配置", widget.MediumImportance)
	tapped := make(chan struct{})
	go func() {
		test.Tap(btn)
		test.Tap(btn) // ignored while busy
		close(tapped)
	}()
	select {
	case <-tapped:
	case <-time.After(2 * time.Second):
		t.Fatal("tap blocked on a slow backend call")
	}
	if !btn.Disabled() || btn.Text != "处理中…" {
		t.Fatalf("busy state = disabled %v, text %q", btn.Disabled(), btn.Text)
	}
	close(backend.release)
	wg.Wait()
	if btn.Disabled() || btn.Text != "检查节点配置" || backend.testCalls != 1 {
		t.Fatalf("after call: disabled %v, text %q, calls %d", btn.Disabled(), btn.Text, backend.testCalls)
	}
}

func TestPagesRenderAndBackendErrorDisablesEditing(t *testing.T) {
	pages := []string{"overview", "node", "rules", "dns", "bridge", "lan", "diagnostics"}
	backend := &fakeBackend{status: configuredStatus()}
	ui := newTestUI(t, backend, "overview")
	for _, page := range pages {
		ui.showPage(page)
		if len(findAll[*widget.Button](ui.scroll.Content)) == 0 {
			t.Fatalf("page %s rendered no actions", page)
		}
	}
	backend.setStatus(svcapp.ServiceStatus{BackendError: "helper exited"})
	for _, page := range pages {
		ui.showPage(page)
		if entries := findAll[*widget.Entry](ui.scroll.Content); len(entries) != 0 {
			t.Fatalf("page %s shows %d editors without a backend", page, len(entries))
		}
		if !slices.Contains(labelTexts(ui.scroll.Content), "helper exited") {
			t.Fatalf("page %s does not show the backend error", page)
		}
	}
}

func TestOverviewHeadlineFollowsServiceState(t *testing.T) {
	ui := &App{}
	cases := []struct {
		edit func(*svcapp.ServiceStatus)
		want string
	}{
		{func(*svcapp.ServiceStatus) {}, "数据面运行中"},
		{func(s *svcapp.ServiceStatus) { s.Services[0].OK = false }, "数据面未运行"},
		{func(s *svcapp.ServiceStatus) { s.NodeConfigured = false }, "等待配置节点"},
		{func(s *svcapp.ServiceStatus) { s.LastError = "bad json" }, "配置文件损坏，已停止写入"},
		{func(s *svcapp.ServiceStatus) { s.BackendError = "gone" }, "特权后端不可用"},
	}
	for _, tc := range cases {
		ui.status = configuredStatus()
		tc.edit(&ui.status)
		if title, _ := ui.pageMetaFor("overview"); title != tc.want {
			t.Fatalf("headline = %q, want %q", title, tc.want)
		}
	}
}

func TestRefreshKeepsUnsavedInputWhenStatusIsUnchanged(t *testing.T) {
	backend := &fakeBackend{status: configuredStatus()}
	ui := newTestUI(t, backend, "node")
	page := ui.scroll.Content
	ui.refresh()
	if ui.scroll.Content != page {
		t.Fatal("unchanged status rebuilt the page and dropped unsaved input")
	}
	changed := configuredStatus()
	changed.Node.Port = 8443
	backend.setStatus(changed)
	ui.refresh()
	if ui.scroll.Content == page {
		t.Fatal("changed status did not rebuild the page")
	}
}

func TestLANSaveKeepsFieldsTheFormDoesNotShow(t *testing.T) {
	status := configuredStatus()
	status.LANGatewayConfig = core.LANGatewayConfig{
		Interfaces: []string{"br-lan", "br-guest"}, CIDRs: []string{"192.168.50.0/24"},
		BypassCIDRs: []string{"10.9.0.0/16"}, NAT: "external", FailMode: "open", IPv6: true,
		DNS: core.LANGatewayDNS{Mode: "external", Endpoint: "172.19.0.2", Port: 53},
	}
	status.LANGateway.AvailableInterfaces = []string{"br-guest"}
	backend := &fakeBackend{status: status}
	ui := newTestUI(t, backend, "lan")
	test.Tap(findButton(t, ui.scroll.Content, "仅保存"))
	saved := backend.savedLAN
	if saved == nil {
		t.Fatal("LAN config was not saved")
	}
	if !slices.Equal(saved.Interfaces, []string{"br-lan", "br-guest"}) || !slices.Equal(saved.BypassCIDRs, []string{"10.9.0.0/16"}) || !saved.IPv6 {
		t.Fatalf("saved LAN config lost fields: %+v", *saved)
	}
}

func TestNodeSaveKeepsHiddenFieldsAndNoFingerprint(t *testing.T) {
	status := configuredStatus()
	status.Node = core.NodeView{
		Protocol: "shadowsocks", Name: "ss", Server: "ss.example.net", Port: 8388,
		Method: "aes-128-gcm", Plugin: "v2ray-plugin", PluginOpts: "mode=websocket", Password: core.MaskedSecret,
	}
	backend := &fakeBackend{status: status}
	ui := newTestUI(t, backend, "node")
	test.Tap(findButton(t, ui.scroll.Content, "保存并检查"))
	saved := backend.savedNode
	if saved == nil {
		t.Fatal("node was not saved")
	}
	if saved.Plugin != "v2ray-plugin" || saved.PluginOpts != "mode=websocket" || saved.TLS.Fingerprint != "" || saved.Password != "" {
		t.Fatalf("saved node = %+v", *saved)
	}
}

func TestSiteProbeIsCachedUntilTheTrafficPathChanges(t *testing.T) {
	backend := &fakeBackend{status: configuredStatus()}
	ui := newTestUI(t, backend, "overview")
	ui.showPage("node")
	ui.showPage("overview")
	if backend.probes != 1 {
		t.Fatalf("navigation probed %d times, want 1", backend.probes)
	}
	test.Tap(ui.applyButton("应用变更", widget.HighImportance))
	ui.showPage("overview")
	if backend.probes != 2 {
		t.Fatalf("probes after apply = %d, want 2", backend.probes)
	}
}

func TestNodeSaveKeepsFingerprintMissingFromTheList(t *testing.T) {
	status := configuredStatus()
	status.Node = core.NodeView{
		Protocol: "vless", Name: "reality", Server: "r.example.net", Port: 443, UUID: core.MaskedSecret, Flow: "xtls-rprx-vision",
		TLS: core.TLS{ServerName: "www.example.com", Reality: true, PublicKey: "pk", ShortID: "ab", Fingerprint: "ios"},
	}
	backend := &fakeBackend{status: status}
	ui := newTestUI(t, backend, "node")
	test.Tap(findButton(t, ui.scroll.Content, "保存并检查"))
	saved := backend.savedNode
	if saved == nil || saved.TLS.Fingerprint != "ios" || !saved.TLS.Reality || saved.TLS.PublicKey != "pk" {
		t.Fatalf("saved node = %+v", saved)
	}
}

func TestSourcesUpdateFinishingAfterRebuildRepaintsTheShownPage(t *testing.T) {
	backend := &fakeBackend{status: configuredStatus(), refreshRelease: make(chan struct{})}
	ui := newTestUI(t, backend, "overview")
	ui.tabIndex["rules"] = 2
	ui.showPage("rules")
	var wg sync.WaitGroup
	spawn = func(work func()) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			work()
		}()
	}
	test.Tap(findButton(t, ui.scroll.Content, "更新全部"))
	// Only the update runs concurrently; later UI work runs inline as it
	// would on the single Fyne event goroutine.
	spawn = func(work func()) { work() }
	ui.showPage("node")
	ui.showPage("rules")
	shown := findButton(t, ui.scroll.Content, "更新中…")
	close(backend.refreshRelease)
	wg.Wait()
	if shown.Disabled() || shown.Text != "更新全部" {
		t.Fatalf("shown button after update: disabled %v, text %q", shown.Disabled(), shown.Text)
	}
	if !slices.Contains(labelTexts(ui.scroll.Content), "更新完成：全部未变化") {
		t.Fatal("update result is not shown on the current page")
	}
}

func TestSplitModeUpdatesChromeWithoutRebuilding(t *testing.T) {
	backend := &fakeBackend{status: configuredStatus()}
	ui := newTestUI(t, backend, "rules")
	page := ui.scroll.Content
	test.Tap(findButton(t, ui.scroll.Content, core.ModeGlobal.Label()))
	if ui.scroll.Content != page {
		t.Fatal("switching split mode rebuilt the page and would drop policy edits")
	}
	if ui.status.Split.Mode != core.ModeGlobal {
		t.Fatalf("local split mode = %v, want global", ui.status.Split.Mode)
	}
	if !strings.Contains(ui.statusbarText(), "待应用") || !strings.Contains(ui.statusbarText(), "分流规则") {
		t.Fatalf("statusbar does not show the pending split section: %q", ui.statusbarText())
	}
}

func TestTypingMarksDirtyAndNavigationAsks(t *testing.T) {
	backend := &fakeBackend{status: configuredStatus()}
	ui := newTestUI(t, backend, "node")
	var target *widget.Entry
	for _, entry := range findAll[*widget.Entry](ui.scroll.Content) {
		if entry.PlaceHolder == "节点名称" {
			target = entry
			break
		}
	}
	if target == nil {
		t.Fatal("node name entry not found")
	}
	target.SetText("edited")
	if !ui.pageDirty("node") {
		t.Fatal("typing did not mark the node page dirty")
	}
	ui.showPage("overview")
	if ui.current != "node" {
		t.Fatal("navigation left a dirty page without confirmation")
	}
	if ui.modal == nil {
		t.Fatal("dirty navigation did not open a confirmation")
	}
	ui.modal.confirm()
	if ui.current != "overview" {
		t.Fatalf("confirmed navigation landed on %q", ui.current)
	}
}

func TestTabViewMinSizeCoversHiddenTabs(t *testing.T) {
	backend := &fakeBackend{status: configuredStatus()}
	ui := newTestUI(t, backend, "node")
	tall := container.NewVBox(widget.NewLabel(strings.Repeat("较高内容\n", 30)))
	view := ui.tabs("min-size-test",
		container.NewTabItem("短", widget.NewLabel("短")),
		container.NewTabItem("高", tall),
	)
	min := view.MinSize()
	barHeight := view.bar.MinSize().Height + view.separator.MinSize().Height
	if want := barHeight + tall.MinSize().Height; min.Height < want {
		t.Fatalf("tab MinSize height = %v, want at least %v", min.Height, want)
	}
	view.Select(1)
	if got := view.MinSize(); got.Height != min.Height {
		t.Fatalf("selecting a tab changed MinSize from %v to %v", min.Height, got.Height)
	}
}

func TestDialogMessageWrapsAndBoundsLongText(t *testing.T) {
	backend := &fakeBackend{status: configuredStatus()}
	newTestUI(t, backend, "overview")
	message := strings.Repeat("这是一段很长的警告文本，用来确认对话框不会把按钮挤出屏幕。", 20)
	body := dialogMessage(message)
	if got := body.MinSize().Height; got > dialogBodyMax {
		t.Fatalf("dialog body height = %v, want <= %v", got, dialogBodyMax)
	}
	textSize := fyne.CurrentApp().Settings().Theme().Size(theme.SizeNameText)
	for _, line := range strings.Split(wrapDialogText(message, 300), "\n") {
		if width := fyne.MeasureText(line, textSize, fyne.TextStyle{}).Width; width > 300 {
			t.Fatalf("wrapped line width = %v, want <= 300: %q", width, line)
		}
	}
}

func TestTabChipKeyboardMovesSelection(t *testing.T) {
	backend := &fakeBackend{status: configuredStatus()}
	ui := newTestUI(t, backend, "dns")
	chips := findAll[*tabChip](ui.scroll.Content)
	if len(chips) < 2 {
		t.Fatal("dns page has fewer than two tab chips")
	}
	chips[0].TypedKey(&fyne.KeyEvent{Name: fyne.KeyRight})
	if got := ui.tabIndex["dns"]; got != 1 {
		t.Fatalf("tab index after Right = %d, want 1", got)
	}
}

func TestModalEscapeDismissesWithoutRunning(t *testing.T) {
	backend := &fakeBackend{status: configuredStatus()}
	ui := newTestUI(t, backend, "overview")
	ran := false
	ui.confirm("测试", "确认？", "继续", func() { ran = true })
	if ui.modal == nil {
		t.Fatal("confirm did not open a modal")
	}
	ui.modal.dismiss()
	if ran {
		t.Fatal("dismissing the modal ran the action")
	}
	if ui.modal != nil {
		t.Fatal("modal state was not cleared")
	}
}

func TestGuideStartsCompletesAndPersists(t *testing.T) {
	backend := &fakeBackend{status: configuredStatus()}
	ui := newTestUI(t, backend, "overview")
	ui.fyneApp.Preferences().SetInt(guidePrefKey, 0)
	if ui.guide == nil {
		t.Fatal("guide layer was not created")
	}
	ui.guide.Start(true)
	if !ui.guide.visible || ui.guide.progress.Text == "" {
		t.Fatal("guide did not start with a progress label")
	}
	ui.guide.finish()
	if ui.guide.visible {
		t.Fatal("guide stayed visible after finish")
	}
	if !ui.guideSeen() {
		t.Fatal("finishing the guide did not persist the seen flag")
	}
}

func TestGuideStopsBeforeDiscardingDirtyPage(t *testing.T) {
	backend := &fakeBackend{status: configuredStatus()}
	ui := newTestUI(t, backend, "overview")
	ui.fyneApp.Preferences().SetInt(guidePrefKey, 0)
	ui.guide.Start(true)
	ui.navigate("node")
	var target *widget.Entry
	for _, entry := range findAll[*widget.Entry](ui.scroll.Content) {
		if entry.PlaceHolder == "节点名称" {
			target = entry
			break
		}
	}
	if target == nil {
		t.Fatal("node name entry not found")
	}
	target.SetText("edited")
	ui.guide.move(1)
	if ui.guide.visible {
		t.Fatal("guide continued and would navigate away from a dirty page")
	}
	if ui.current != "node" || !ui.pageDirty("node") {
		t.Fatalf("dirty page was not preserved: current=%q dirty=%v", ui.current, ui.pageDirty("node"))
	}
}

func TestGuideWithoutTargetsDoesNotPersistSeen(t *testing.T) {
	backend := &fakeBackend{status: configuredStatus()}
	ui := newTestUI(t, backend, "overview")
	ui.fyneApp.Preferences().SetInt(guidePrefKey, 0)
	ui.guide.steps = []guideStep{{title: "none", body: "none", target: func(*App) fyne.CanvasObject { return nil }}}
	ui.guide.Start(true)
	if ui.guide.visible {
		t.Fatal("guide stayed visible with no targets")
	}
	if ui.guideSeen() {
		t.Fatal("guide persisted the seen flag without showing a step")
	}
}

func TestGuideSeenSkipsAutoButAllowsManualReplay(t *testing.T) {
	backend := &fakeBackend{status: configuredStatus()}
	ui := newTestUI(t, backend, "overview")
	ui.fyneApp.Preferences().SetInt(guidePrefKey, guideVersion)
	ui.guideArmed = true
	ui.maybeStartGuide()
	if ui.guide.visible {
		t.Fatal("seen guide auto-started")
	}
	ui.startGuide(true)
	if !ui.guide.visible {
		t.Fatal("manual replay ignored the seen flag")
	}
	ui.guide.finish()
}

func TestGuideReducedMotionRestoresTarget(t *testing.T) {
	backend := &fakeBackend{status: configuredStatus()}
	ui := newTestUI(t, backend, "overview")
	ui.fyneApp.Preferences().SetInt(guidePrefKey, 0)
	ui.guide.animations = func() bool { return false }
	ui.guide.Start(true)
	if ui.guide.anim != nil {
		t.Fatal("guide started an animation with animations disabled")
	}
	if len(ui.guide.pulsers) == 0 {
		t.Fatal("guide did not keep a static pulser")
	}
	ui.guide.finish()
	if ui.navButtons["overview"].hovered {
		t.Fatal("static pulse did not restore the nav target")
	}
}

func TestClearDirtyIfKeepsEditsMadeDuringSave(t *testing.T) {
	backend := &fakeBackend{status: configuredStatus()}
	ui := newTestUI(t, backend, "dns")
	ui.markDirty("dns")
	revision := ui.dirtyRevision("dns")
	ui.markDirty("dns") // another edit while the save is in flight
	ui.clearDirtyIf("dns", revision)
	if !ui.pageDirty("dns") {
		t.Fatal("save cleared edits made while it was running")
	}
}

func TestManualGuideRestartsAfterPause(t *testing.T) {
	backend := &fakeBackend{status: configuredStatus()}
	ui := newTestUI(t, backend, "overview")
	ui.fyneApp.Preferences().SetInt(guidePrefKey, 0)
	ui.guide.Start(true)
	ui.guide.move(1)
	ui.guide.Pause()
	ui.startGuide(true)
	if !ui.guide.visible || ui.guide.index != 0 {
		t.Fatalf("manual replay did not restart: visible=%v index=%d", ui.guide.visible, ui.guide.index)
	}
	ui.guide.finish()
}

func TestApplyClearsStaleLeakResult(t *testing.T) {
	backend := &fakeBackend{status: configuredStatus()}
	ui := newTestUI(t, backend, "dns")
	ui.tabIndex["dns"] = 3
	ui.showPage("dns")
	test.Tap(findButton(t, ui.scroll.Content, "运行泄漏测试"))
	if !slices.Contains(labelTexts(ui.scroll.Content), "全部通过") {
		t.Fatal("leak result not shown")
	}
	test.Tap(findButton(t, ui.scroll.Content, "保存并应用"))
	texts := labelTexts(ui.scroll.Content)
	if slices.Contains(texts, "全部通过") || !slices.Contains(texts, "尚未测试") {
		t.Fatalf("stale leak result still shown: %v", texts)
	}
}
