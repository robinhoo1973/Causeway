package gui

import (
	"embed"
	"path"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/robinhoo1973/causeway/internal/app"
)

//go:embed assets/sites/*
var siteAssetFS embed.FS

var siteIconFiles = map[string]string{
	"baidu":   "status_baidu.png",
	"taobao":  "site_icon_02.png",
	"google":  "google.svg",
	"youtube": "site_icon_04.png",
	"netflix": "status_nf.png",
	"github":  "github.svg",
	"claude":  "claude.svg",
	"chatgpt": "chatgpt.png",
}

func siteIcon(key string) fyne.Resource {
	name, ok := siteIconFiles[key]
	if !ok {
		return theme.InfoIcon()
	}
	data, err := siteAssetFS.ReadFile(path.Join("assets/sites", name))
	if err != nil {
		return theme.InfoIcon()
	}
	return fyne.NewStaticResource(name, data)
}

var siteTileOrder = []struct{ key, label string }{
	{"baidu", "Baidu"},
	{"taobao", "Taobao"},
	{"google", "Google"},
	{"youtube", "YouTube"},
	{"netflix", "Netflix"},
	{"github", "GitHub"},
	{"claude", "Claude"},
	{"chatgpt", "ChatGPT"},
}

type siteTileUI struct {
	root  fyne.CanvasObject
	dot   *canvas.Circle
	value *canvas.Text
}

func newSiteTile(key, label string) *siteTileUI {
	icon := canvas.NewImageFromResource(siteIcon(key))
	icon.FillMode = canvas.ImageFillContain
	icon.SetMinSize(fyne.NewSize(34, 34))
	iconBox := container.NewGridWrap(fyne.NewSize(34, 34), icon)

	dot := canvas.NewCircle(colorMuted)
	dotBox := container.NewCenter(container.NewGridWrap(fyne.NewSize(8, 8), dot))
	value := canvas.NewText("…", colorMuted)
	value.TextSize = 12
	value.TextStyle = fyne.TextStyle{Bold: true}
	name := canvas.NewText(label, colorMuted)
	name.TextSize = 12
	name.Alignment = fyne.TextAlignCenter
	status := container.NewCenter(container.NewHBox(dotBox, value))
	content := container.NewVBox(container.NewCenter(iconBox), container.NewCenter(name), status)

	bg := canvas.NewRectangle(colorPanel2)
	bg.StrokeColor = colorLineSoft
	bg.StrokeWidth = 1
	bg.CornerRadius = 8
	root := container.NewStack(bg, container.NewPadded(content))
	return &siteTileUI{root: root, dot: dot, value: value}
}

func (t *siteTileUI) setProbe(probe *app.SiteProbe) {
	if probe == nil {
		t.dot.FillColor = colorMuted
		t.value.Text = "…"
		t.value.Color = colorMuted
	} else if probe.OK {
		t.dot.FillColor = colorAccent
		if probe.LatencyMS >= 1000 {
			t.dot.FillColor = colorAmber
		}
		t.value.Text = time.Duration(probe.LatencyMS * int64(time.Millisecond)).Round(time.Millisecond).String()
		t.value.Color = colorText
	} else {
		t.dot.FillColor = colorRed
		t.value.Text = "不可达"
		t.value.Color = colorRed
	}
	t.dot.Refresh()
	t.value.Refresh()
}

// siteProbeState caches the last probe so that page rebuilds and navigation
// reuse it instead of probing again; only one probe runs at a time.
type siteProbeState struct {
	result  *app.SiteProbeResult
	at      time.Time
	err     error
	running bool
	tiles   map[string]*siteTileUI
	status  *widget.Label
}

const siteProbeMaxAge = 5 * time.Minute

func (ui *App) siteTilesPanel() fyne.CanvasObject {
	tiles := make(map[string]*siteTileUI, len(siteTileOrder))
	objects := make([]fyne.CanvasObject, 0, len(siteTileOrder))
	for _, item := range siteTileOrder {
		tile := newSiteTile(item.key, item.label)
		tiles[item.key] = tile
		objects = append(objects, tile.root)
	}
	ui.sites.tiles = tiles
	ui.sites.status = muted("")
	ui.renderSiteProbe()
	if ui.status.NodeConfigured && dataPlaneRunning(ui.status) &&
		(ui.sites.result == nil || time.Since(ui.sites.at) > siteProbeMaxAge) {
		ui.probeSites()
	}
	header := container.NewBorder(nil, nil, ui.sites.status, button("重新检测", widget.LowImportance, ui.probeSites))
	grid := container.NewGridWithColumns(len(objects), objects...)
	return panel("站点连通性", container.NewVBox(header, grid, muted("结果缓存 5 分钟，点击重新检测刷新。绿 <1s；橙 ≥1s；红不可达。")))
}

// invalidatePathResults drops cached site-probe and DNS leak results after
// actions that change the traffic path or DNS, and repaints what is shown, so
// a stale PASS is never displayed for a path that no longer exists.
func (ui *App) invalidatePathResults() {
	ui.sites.result, ui.sites.err = nil, nil
	ui.renderSiteProbe()
	ui.leak = nil
	ui.renderLeakResult()
}

func (ui *App) probeSites() {
	if ui.sites.running {
		return
	}
	ui.sites.running = true
	ui.renderSiteProbe()
	spawn(func() {
		result, err := ui.svc.ProbeSites()
		fyne.Do(func() {
			ui.sites.running = false
			ui.sites.err = err
			if err == nil {
				ui.sites.result, ui.sites.at = &result, time.Now()
			}
			ui.renderSiteProbe()
		})
	})
}

// renderSiteProbe paints the cached probe onto the tiles of the page that is
// currently shown.
func (ui *App) renderSiteProbe() {
	state := &ui.sites
	if state.status == nil {
		return
	}
	for _, tile := range state.tiles {
		tile.setProbe(nil)
	}
	switch {
	case state.running:
		state.status.SetText("正在经当前通路检测…")
		return
	case state.err != nil:
		state.status.SetText("检测失败：" + state.err.Error())
		return
	case state.result == nil:
		state.status.SetText("尚未检测；应用或切换通路后请点击「重新检测」")
		return
	case time.Since(state.at) > siteProbeMaxAge:
		// Auto-probing is skipped while the data plane is stopped, so an old
		// result must not keep looking current past the cache window.
		state.status.SetText("检测结果已过期；点击「重新检测」刷新")
		return
	}
	for i := range state.result.Sites {
		if tile := state.tiles[state.result.Sites[i].Key]; tile != nil {
			tile.setProbe(&state.result.Sites[i])
		}
	}
	via := "直连"
	if state.result.Proxy {
		via = "海外经本地代理 :2080 · 国内直连"
	}
	state.status.SetText("检测于 " + state.at.Format("15:04:05") + " · " + via)
}
