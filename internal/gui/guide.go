package gui

import (
	"fmt"
	"image/color"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

const (
	guideVersion     = 1
	guidePrefKey     = "guideVersion"
	guideCardWidth   = float32(380)
	guideCardHeight  = float32(250)
	guideWatchPeriod = 300 * time.Millisecond
	guidePulsePeriod = 800 * time.Millisecond
)

// guideStep is one coach-mark stop. before can switch to the page that holds
// the target, so the tour can explain controls that are not on one screen.
type guideStep struct {
	title, body string
	before      func(*App)
	target      func(*App) fyne.CanvasObject
}

func (u *App) guideSteps() []guideStep {
	return []guideStep{
		{
			title:  "七个入口",
			body:   "左侧栏是 Causeway 的全部功能：总览、节点、分流、DNS、桥接、LAN 和诊断。引导会按顺序带你走一遍，随时可以跳过。",
			before: func(u *App) { u.navigateCached("overview") },
			target: func(u *App) fyne.CanvasObject { return u.navButtons["overview"] },
		},
		{
			title:  "保存与应用",
			body:   "这里的“应用变更”会先做引擎预检，再替换运行配置并重启数据面。保存只写配置，应用才会生效。",
			before: func(u *App) { u.navigateCached("overview") },
			target: func(u *App) fyne.CanvasObject {
				if target := u.guideButton("应用变更"); target != nil {
					return target
				}
				return u.guideButton("导入或配置节点")
			},
		},
		{
			title:  "从分享链接导入节点",
			body:   "粘贴 trojan/vless/vmess/ss/hysteria2/tuic/socks/http 链接即可解析。导入只在本机解析，不建立真实连接；保存后记得应用。",
			before: func(u *App) { u.navigateCached("node") },
			target: func(u *App) fyne.CanvasObject { return u.guideButton("解析并导入") },
		},
		{
			title:  "五模式分流",
			body:   "智能、代理境外、海外旅行、全局代理、流量直连。点击模式会立即保存；“应用变更”后数据面才使用新模式。",
			before: func(u *App) { u.navigateCached("rules") },
			target: func(u *App) fyne.CanvasObject { return u.guideButton("智能分流") },
		},
		{
			title:  "DNS 接管",
			body:   "DNS 接管由 TUN 捕获 53/853；国内直连解析，海外经节点，广告域名 DROP。上游和防护设置分页保存，应用后生效。",
			before: func(u *App) { u.navigateCached("dns") },
			target: func(u *App) fyne.CanvasObject { return u.guideButton("保存并应用") },
		},
		{
			title:  "网络桥接",
			body:   "公司/家庭/酒店/未知四种模式各自配置出口、DNS、门户与回退。重新探测会按当前网络指纹切换模式。",
			before: func(u *App) { u.navigateCached("bridge") },
			target: func(u *App) fyne.CanvasObject { return u.guideButton("重新探测") },
		},
		{
			title:  "LAN 网关",
			body:   "把 br-lan 等接口的客户端送进 TUN。只有具备 IPv4、非默认路由、非 TUN/VPN 的接口才可选；默认关闭、fail-open。",
			before: func(u *App) { u.navigateCached("lan") },
			target: func(u *App) fyne.CanvasObject { return u.guideButton("保存并应用") },
		},
		{
			title:  "诊断与恢复",
			body:   "在这里查看系统服务和运行日志；重启服务会短暂中断网络，确认框会说明影响。",
			before: func(u *App) { u.navigateCached("diagnostics") },
			target: func(u *App) fyne.CanvasObject { return u.guideButton("重启服务") },
		},
		{
			title:  "随时重播",
			body:   "关闭窗口会隐藏到托盘。之后可从托盘菜单“使用引导”重播本引导，或从“帮助”查看快捷键。",
			before: func(u *App) { u.navigateCached("overview") },
			target: func(u *App) fyne.CanvasObject { return u.navButtons["overview"] },
		},
	}
}

// guideButton finds a standard button by its visible text on the current page.
func (u *App) guideButton(text string) fyne.CanvasObject {
	if u == nil || u.scroll == nil || u.scroll.Content == nil {
		return nil
	}
	var found fyne.CanvasObject
	var walk func(fyne.CanvasObject)
	walk = func(object fyne.CanvasObject) {
		if found != nil || object == nil {
			return
		}
		if button, ok := object.(*widget.Button); ok && button.Text == text && button.Visible() {
			found = button
			return
		}
		if box, ok := object.(*fyne.Container); ok {
			for _, child := range box.Objects {
				walk(child)
			}
		}
	}
	walk(u.scroll.Content)
	return found
}

func (u *App) guideSeen() bool {
	return u == nil || u.fyneApp == nil || u.fyneApp.Preferences().Int(guidePrefKey) >= guideVersion
}

func (u *App) noteGuideSeen() {
	if u != nil && u.fyneApp != nil {
		u.fyneApp.Preferences().SetInt(guidePrefKey, guideVersion)
	}
}

func (u *App) armGuide() {
	if u == nil {
		return
	}
	time.AfterFunc(1500*time.Millisecond, func() {
		fyne.Do(func() {
			u.guideArmed = true
			u.maybeStartGuide()
		})
	})
}

func (u *App) maybeStartGuide() {
	if u == nil || u.guide == nil || !u.guideArmed || u.guideSeen() || u.guide.visible || u.guide.paused {
		return
	}
	if u.status.BackendError != "" || u.status.LastError != "" || u.modal != nil {
		return
	}
	if u.anyDirty() {
		// The auto-start window has passed with unsaved input; do not spring
		// the tour on the user at a later status refresh.
		u.guideArmed = false
		return
	}
	u.startGuide(false)
}

func (u *App) startGuide(manual bool) {
	if u == nil || u.guide == nil {
		return
	}
	if u.guide.visible || u.modal != nil {
		return
	}
	if manual {
		// The prompt below is an in-window overlay: restore a window hidden
		// to the tray so it is visible. A paused guide would otherwise be
		// resumed by restoreWindow and Start would return at its old step.
		if u.guide.paused {
			u.guide.Stop()
		}
		u.restoreWindow()
	}
	if u.anyDirty() {
		if manual {
			u.notice("使用引导", "当前页面有未保存的修改。请先保存或恢复已保存值，再开始引导。")
		}
		return
	}
	u.guide.Start(manual)
}

func (u *App) pauseGuide() {
	if u != nil && u.guide != nil {
		u.guide.Pause()
	}
}

func (u *App) resumeGuide() {
	if u != nil && u.guide != nil {
		u.guide.Resume()
	}
}

type guideLayer struct {
	app     *App
	root    *fyne.Container
	steps   []guideStep
	index   int
	target  fyne.CanvasObject
	card    *fyne.Container
	cardBg  *canvas.Rectangle
	blocker *guideBlocker

	title    *widget.Label
	body     *widget.Label
	progress *widget.Label
	prev     *widget.Button
	next     *widget.Button
	skip     *widget.Button

	anim          *fyne.Animation
	pulsers       []guidePulser
	animations    func() bool
	visible       bool
	paused        bool
	seenMarked    bool
	watchTicker   *time.Ticker
	watchDone     chan struct{}
	watchDisabled bool

	lastTarget fyne.CanvasObject
	lastPos    fyne.Position
	lastSize   fyne.Size
	lastRoot   fyne.Size
	haveGeom   bool
}

func newGuideLayer(u *App) *guideLayer {
	g := &guideLayer{app: u, steps: u.guideSteps()}
	g.animations = func() bool {
		return u.fyneApp == nil || u.fyneApp.Settings().ShowAnimations()
	}
	g.title = widget.NewLabelWithStyle("", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	g.title.SizeName = theme.SizeNameSubHeadingText
	g.body = widget.NewLabel("")
	g.body.Wrapping = fyne.TextWrapWord
	g.progress = widget.NewLabel("")
	g.progress.SizeName = theme.SizeNameCaptionText
	g.progress.Importance = widget.LowImportance
	g.prev = widget.NewButton("上一步", func() { g.move(-1) })
	g.prev.Importance = widget.LowImportance
	g.next = widget.NewButton("下一步", func() { g.move(1) })
	g.next.Importance = widget.HighImportance
	g.skip = widget.NewButton("跳过", func() { g.finish() })
	g.skip.Importance = widget.LowImportance
	buttons := container.NewHBox(g.skip, g.prev, g.next)
	content := container.NewVBox(g.title, g.body, g.progress, buttons)
	g.cardBg = canvas.NewRectangle(colorPanel)
	g.cardBg.CornerRadius = 12
	g.cardBg.StrokeColor = colorLine
	g.cardBg.StrokeWidth = 1
	g.blocker = newGuideBlocker()
	g.card = container.NewStack(g.blocker, g.cardBg, container.NewPadded(content))
	g.root = container.New(&guideLayout{layer: g}, g.card)
	g.root.Hide()
	return g
}

func (g *guideLayer) Start(manual bool) {
	if g == nil || g.visible {
		return
	}
	g.paused = false
	g.index = 0
	g.visible = true
	g.seenMarked = false
	g.haveGeom = false
	g.lastTarget = nil
	g.root.Show()
	g.root.Refresh()
	g.showStep(true)
	if g.visible {
		g.startWatch()
	}
}

func (g *guideLayer) Pause() {
	if g == nil || !g.visible {
		return
	}
	g.paused = true
	g.visible = false
	g.stopPulse()
	g.stopWatch()
	g.root.Hide()
}

func (g *guideLayer) Resume() {
	if g == nil || !g.paused {
		return
	}
	if g.app == nil || g.app.modal != nil {
		return
	}
	g.paused = false
	g.visible = true
	g.haveGeom = false
	g.lastTarget = nil
	g.root.Show()
	g.root.Refresh()
	g.showStep(false)
	if g.visible {
		g.startWatch()
	}
}

func (g *guideLayer) move(delta int) {
	if g == nil || !g.visible {
		return
	}
	g.index += delta
	if g.index < 0 {
		g.index = 0
	}
	if g.index >= len(g.steps) {
		g.finish()
		return
	}
	g.showStep(true)
}

func (g *guideLayer) showStep(runBefore bool) {
	if g == nil || g.app == nil {
		return
	}
	g.stopPulse()
	for g.index < len(g.steps) {
		step := g.steps[g.index]
		if runBefore && step.before != nil {
			step.before(g.app)
			if !g.visible {
				return
			}
		}
		target := fyne.CanvasObject(nil)
		if step.target != nil {
			target = step.target(g.app)
		}
		if target != nil && target.Visible() {
			g.target = target
			g.title.SetText(step.title)
			g.body.SetText(step.body)
			g.progress.SetText(fmt.Sprintf("第 %d 步，共 %d 步", g.index+1, len(g.steps)))
			if g.index == 0 {
				g.prev.Disable()
			} else {
				g.prev.Enable()
			}
			if g.index == len(g.steps)-1 {
				g.next.SetText("完成")
			} else {
				g.next.SetText("下一步")
			}
			g.seenMarked = true
			g.root.Refresh()
			if g.scrollTargetIntoView(target) {
				g.haveGeom = false
				g.lastTarget = nil
			}
			g.startPulse()
			return
		}
		g.index++
	}
	g.finish()
}

func (g *guideLayer) refreshTarget() {
	if g == nil || g.app == nil || !g.visible || g.index < 0 || g.index >= len(g.steps) {
		return
	}
	step := g.steps[g.index]
	if step.target == nil {
		return
	}
	target := step.target(g.app)
	if target == nil || !target.Visible() {
		return
	}
	if g.scrollTargetIntoView(target) {
		g.haveGeom = false
		g.lastTarget = nil
	}
	changed := false
	restart := false
	if target != g.target {
		g.target = target
		changed = true
		restart = true
	}
	pos, ok := g.app.objectPosition(target)
	if !ok {
		if changed {
			g.root.Refresh()
		}
		return
	}
	size := target.Size()
	if size.Width <= 0 || size.Height <= 0 {
		size = target.MinSize()
	}
	rootSize := g.root.Size()
	if !g.haveGeom || target != g.lastTarget || pos != g.lastPos || size != g.lastSize || rootSize != g.lastRoot {
		g.lastTarget, g.lastPos, g.lastSize, g.lastRoot = target, pos, size, rootSize
		g.haveGeom = true
		changed = true
	}
	if changed {
		g.root.Refresh()
	}
	if restart {
		g.startPulse()
	}
}

// scrollTargetIntoView moves the page scroll just enough that the highlighted
// control is inside the viewport; the tour card is positioned over the window,
// so a target below the fold would otherwise pulse invisibly.
func (g *guideLayer) scrollTargetIntoView(target fyne.CanvasObject) bool {
	if g == nil || g.app == nil || g.app.scroll == nil || target == nil {
		return false
	}
	scroll := g.app.scroll
	if scroll.Content == nil {
		return false
	}
	targetPos, ok := g.app.objectPosition(target)
	if !ok {
		return false
	}
	scrollPos, ok := g.app.objectPosition(scroll)
	if !ok {
		return false
	}
	size := target.Size()
	if size.Width <= 0 || size.Height <= 0 {
		size = target.MinSize()
	}
	viewport := scroll.Size()
	const margin = float32(24)
	offset := scroll.Offset
	switch {
	case targetPos.Y < scrollPos.Y+margin:
		offset.Y -= scrollPos.Y + margin - targetPos.Y
	case targetPos.Y+size.Height > scrollPos.Y+viewport.Height-margin:
		offset.Y += targetPos.Y + size.Height - (scrollPos.Y + viewport.Height - margin)
	default:
		return false
	}
	maxOffset := max(float32(0), scroll.Content.MinSize().Height-viewport.Height)
	offset.Y = max(0, min(offset.Y, maxOffset))
	if offset.Y == scroll.Offset.Y {
		return false
	}
	scroll.ScrollToOffset(offset)
	scroll.Refresh()
	return true
}

func (g *guideLayer) startWatch() {
	g.stopWatch()
	if g.watchDisabled {
		return
	}
	ticker := time.NewTicker(guideWatchPeriod)
	done := make(chan struct{})
	g.watchTicker, g.watchDone = ticker, done
	go func() {
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				fyne.Do(func() {
					if g == nil || !g.visible {
						return
					}
					g.refreshTarget()
				})
			}
		}
	}()
}

func (g *guideLayer) stopWatch() {
	if g.watchTicker != nil {
		g.watchTicker.Stop()
		g.watchTicker = nil
	}
	if g.watchDone != nil {
		close(g.watchDone)
		g.watchDone = nil
	}
}

func (g *guideLayer) Stop() {
	if g == nil {
		return
	}
	if g.app != nil {
		// A stopped tour must not be auto-started again by a later status
		// refresh; manual replay still works.
		g.app.guideArmed = false
	}
	g.visible = false
	g.paused = false
	g.target = nil
	g.stopPulse()
	g.stopWatch()
	if g.root != nil {
		g.root.Hide()
	}
}

func (g *guideLayer) finish() {
	if g == nil || !g.visible {
		return
	}
	marked := g.seenMarked
	g.Stop()
	if marked {
		g.app.noteGuideSeen()
	}
}

type guidePulser interface {
	pulse(float32)
	restore()
}

type buttonPulser struct {
	button    *widget.Button
	base      widget.Importance
	applied   widget.Importance
	hasPulsed bool
}

func (p *buttonPulser) pulse(v float32) {
	p.hasPulsed = true
	imp := widget.HighImportance
	if p.base == widget.HighImportance || p.base == widget.DangerImportance {
		imp = widget.MediumImportance
	}
	if v > 0.5 {
		p.applied = imp
		if p.button.Importance != imp {
			p.button.Importance = imp
			p.button.Refresh()
		}
		return
	}
	p.applied = p.base
	if p.button.Importance != p.base {
		p.button.Importance = p.base
		p.button.Refresh()
	}
}

func (p *buttonPulser) restore() {
	// Only undo the pulse if the app has not changed the button since;
	// otherwise restoring the snapshot would overwrite a newer state.
	if p.hasPulsed && p.button.Importance == p.applied && p.button.Importance != p.base {
		p.button.Importance = p.base
		p.button.Refresh()
	}
}

type navPulser struct {
	item      *navItem
	base      bool
	applied   bool
	hasPulsed bool
}

func (p *navPulser) pulse(v float32) {
	p.hasPulsed = true
	hovered := v > 0.5
	p.applied = hovered
	if p.item.hovered != hovered {
		p.item.hovered = hovered
		p.item.Refresh()
	}
}

func (p *navPulser) restore() {
	if p.hasPulsed && p.item.hovered == p.applied && p.item.hovered != p.base {
		p.item.hovered = p.base
		p.item.Refresh()
	}
}

func (g *guideLayer) stopPulse() {
	if g.anim != nil {
		g.anim.Stop()
		g.anim = nil
	}
	for _, p := range g.pulsers {
		p.restore()
	}
	g.pulsers = nil
}

func (g *guideLayer) startPulse() {
	g.stopPulse()
	if g.target == nil {
		return
	}
	var pulsers []guidePulser
	switch target := g.target.(type) {
	case *widget.Button:
		pulsers = append(pulsers, &buttonPulser{button: target, base: target.Importance})
	case *navItem:
		pulsers = append(pulsers, &navPulser{item: target, base: target.hovered})
	}
	if len(pulsers) == 0 {
		return
	}
	if g.animations != nil && !g.animations() {
		g.pulsers = pulsers
		for _, p := range pulsers {
			p.pulse(0.6)
		}
		return
	}
	g.anim = fyne.NewAnimation(guidePulsePeriod, func(v float32) {
		for _, p := range pulsers {
			p.pulse(v)
		}
	})
	g.anim.AutoReverse = true
	g.anim.RepeatCount = 3
	g.anim.Curve = fyne.AnimationEaseInOut
	g.anim.Start()
	g.pulsers = pulsers
}

type guideBlocker struct {
	widget.BaseWidget
}

func newGuideBlocker() *guideBlocker {
	b := &guideBlocker{}
	b.ExtendBaseWidget(b)
	return b
}

func (b *guideBlocker) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(canvas.NewRectangle(color.Transparent))
}

func (b *guideBlocker) Tapped(*fyne.PointEvent)        {}
func (b *guideBlocker) Scrolled(*fyne.ScrollEvent)     {}
func (b *guideBlocker) MouseIn(*desktop.MouseEvent)    {}
func (b *guideBlocker) MouseMoved(*desktop.MouseEvent) {}
func (b *guideBlocker) MouseOut()                      {}
func (b *guideBlocker) Cursor() desktop.Cursor         { return desktop.DefaultCursor }

type guideLayout struct {
	layer *guideLayer
}

func (l *guideLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	g := l.layer
	if g == nil || len(objects) < 1 {
		return
	}
	x, y := size.Width/2-80, size.Height/2-30
	w, h := float32(160), float32(60)
	if g.target != nil {
		if pos, ok := g.app.objectPosition(g.target); ok {
			x, y = pos.X, pos.Y
			ts := g.target.Size()
			if ts.Width <= 0 || ts.Height <= 0 {
				ts = g.target.MinSize()
			}
			w, h = ts.Width, ts.Height
		}
	}
	if x+w < 0 || y+h < 0 || x > size.Width || y > size.Height {
		x, y = size.Width/2-80, size.Height/2-30
		w, h = 160, 60
	}
	cardW := guideCardWidth
	if cardW > size.Width-24 {
		cardW = size.Width - 24
	}
	if cardW < 120 {
		cardW = 120
	}
	cardH := guideCardHeight
	g.card.Resize(fyne.NewSize(cardW, cardH))
	cardX := x
	if cardX+cardW > size.Width-12 {
		cardX = size.Width - cardW - 12
	}
	if cardX < 12 {
		cardX = 12
	}
	cardY := y + h + 14
	if cardY+cardH > size.Height-12 {
		cardY = y - cardH - 14
	}
	if cardY < 12 {
		cardY = 12
	}
	g.card.Move(fyne.NewPos(cardX, cardY))
}

func (l *guideLayout) MinSize([]fyne.CanvasObject) fyne.Size {
	return fyne.NewSize(1, 1)
}

func (u *App) objectPosition(target fyne.CanvasObject) (fyne.Position, bool) {
	if u == nil || target == nil {
		return fyne.Position{}, false
	}
	if u.fyneApp != nil && u.fyneApp.Driver() != nil {
		if pos := u.fyneApp.Driver().AbsolutePositionForObject(target); pos.X != 0 || pos.Y != 0 {
			if u.root != nil {
				pos = pos.Subtract(u.root.Position())
			}
			return pos, true
		}
	}
	return absolutePosition(u.root, target)
}

func absolutePosition(root, target fyne.CanvasObject) (fyne.Position, bool) {
	return walkPosition(root, target, fyne.NewPos(0, 0))
}

func walkPosition(object, target fyne.CanvasObject, offset fyne.Position) (fyne.Position, bool) {
	if object == nil {
		return fyne.Position{}, false
	}
	if object == target {
		return offset, true
	}
	box, ok := object.(*fyne.Container)
	if !ok {
		return fyne.Position{}, false
	}
	for _, child := range box.Objects {
		pos := fyne.NewPos(offset.X+child.Position().X, offset.Y+child.Position().Y)
		if found, ok := walkPosition(child, target, pos); ok {
			return found, true
		}
	}
	return fyne.Position{}, false
}
