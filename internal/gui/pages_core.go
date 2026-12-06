package gui

import (
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"

	svcapp "github.com/robinhoo1973/causeway/internal/app"
	"github.com/robinhoo1973/causeway/internal/core"
)

func (ui *App) pageOverview() fyne.CanvasObject {
	status := ui.status
	policy := status.Bridge.Policy(status.NetworkMode)
	viaUpstream := core.UpstreamInUse(status.Upstream, policy)
	running := dataPlaneRunning(status)

	stateText, stateColor, stateTone := "数据面未运行", colorAmber, "mixed"
	switch {
	case !status.NodeConfigured:
		stateText = "等待配置节点"
	case running:
		stateText, stateColor, stateTone = "数据面运行中", colorAccent, "direct"
	}
	hops := []fyne.CanvasObject{chip("本机应用", "direct"), muted("→"), chip("本地代理 :2080", "proxy"), muted("→")}
	if viaUpstream {
		hops = append(hops, chip("上游 "+upstreamSummary(status.Upstream), "proxy"), muted("→"))
	}
	hops = append(hops, chip(nodeHop(status.Node), "proxy"), muted("→"), chip("互联网", "direct"))
	route := fmt.Sprintf("网络模式「%s」使用出口策略「%s」：", status.NetworkMode.Label(), exitLabel(policy.Exit))
	switch {
	case policy.Exit == core.ExitBlock:
		route += "规则未命中的流量会被阻断。"
	case viaUpstream:
		route += "节点经上游代理 " + upstreamSummary(status.Upstream) + " 出站。"
	default:
		route += "节点直接出站，不经上游代理。"
	}
	proxyCount := status.Split.Policy.Count(core.ActionProxy)
	directCount := status.Split.Policy.Count(core.ActionDirect)
	blockCount := status.Split.Policy.Count(core.ActionBlock)
	localProxy := "未运行 · 仅本机"
	if running {
		localProxy = "运行中 · 仅本机"
	}
	hero := container.NewVBox(
		container.NewHBox(statusDot(stateColor), stateHeading(stateText, stateColor), chip(status.Split.Mode.Label(), stateTone)),
		wrappedBody(route),
		container.NewHBox(hops...),
		container.NewGridWithColumns(4,
			metric("本地代理", ":2080", localProxy),
			metric("用户规则", strconv.Itoa(proxyCount+directCount+blockCount), "代理 / 直连 / 拦截"),
			metric("网络模式", status.NetworkMode.Label(), "按指纹自动应用策略"),
			metric("引擎", firstNonEmpty(status.Engine, "未检测"), firstNonEmpty(status.EngineVersion, "sing-box")),
		),
	)
	heroPanel := panel("当前通路", hero)

	upstreamState := "当前未使用"
	if viaUpstream {
		upstreamState = "使用中"
	}
	nodeRows := [][]string{
		{"名称", firstNonEmpty(status.Node.Name, "—")},
		{"服务器", nodeAddress(status.Node)},
		{"传输", firstNonEmpty(status.Node.Transport.Type, "tcp") + " " + status.Node.Transport.Path},
		{"TLS / SNI", firstNonEmpty(status.Node.TLS.ServerName, "自动")},
		{"凭据", secretState(status.Node)},
		{"上游", upstreamSummary(status.Upstream) + " · " + upstreamState},
	}
	nodePanel := panel("节点详情", weightedTable([]tableColumn{{title: "字段", weight: 1}, {title: "值", weight: 3}}, nodeRows))

	rulePanel := panel("用户策略概览", container.NewVBox(
		weightedTable([]tableColumn{{title: "动作", weight: 2}, {title: "数量", weight: 1, align: fyne.TextAlignTrailing}}, [][]string{
			{"代理", strconv.Itoa(proxyCount)},
			{"直连", strconv.Itoa(directCount)},
			{"拦截", strconv.Itoa(blockCount)},
		}),
		muted("模式："+status.Split.Mode.Label()+" · 数据源 "+strconv.Itoa(status.Sources.Ready())+"/"+strconv.Itoa(status.Sources.Total())+" 就绪"),
		button("管理规则", widget.MediumImportance, func() { ui.showPage("rules") }),
	))

	bridgePanel := panel("自动网络识别", container.NewVBox(
		kv("当前模式", status.NetworkMode.Label(),
			"出口策略", exitLabel(policy.Exit),
			"上游代理", upstreamSummary(status.Upstream),
			"信任网络", strconv.Itoa(len(status.Bridge.Trusted[core.NetworkHome]))+" 家庭 · "+strconv.Itoa(len(status.Bridge.Trusted[core.NetworkHotel]))+" 酒店"),
		button("配置网络策略", widget.MediumImportance, func() { ui.showPage("bridge") }),
	))

	var actions fyne.CanvasObject
	if !status.NodeConfigured {
		actions = container.NewVBox(
			container.NewHBox(button("导入或配置节点", widget.HighImportance, func() { ui.showPage("node") })),
			wrappedMuted("尚未配置节点。先导入分享链接或手动填写服务器信息，保存后点击「应用变更」。"),
		)
	} else {
		actions = container.NewVBox(
			container.NewHBox(
				ui.checkNodeButton("检查节点配置", widget.MediumImportance),
				ui.applyButton("应用变更", widget.HighImportance),
			),
			wrappedMuted("应用会先做引擎预检，再替换运行配置并重启数据面，网络会短暂中断。"),
		)
	}
	return container.New(layout.NewCustomPaddedVBoxLayout(16),
		heroPanel,
		actions,
		ui.siteTilesPanel(),
		container.NewGridWithColumns(2, nodePanel, rulePanel),
		bridgePanel,
	)
}

func (ui *App) pageNode() fyne.CanvasObject {
	status := ui.status
	// The form starts from the full active node so fields it does not show
	// (obfs, plugin, security...) survive a save.
	base := status.Node.Node()

	urlEntry := widget.NewPasswordEntry()
	urlEntry.SetPlaceHolder("trojan:// / vless:// / vmess:// / ss:// / hysteria2:// / tuic:// / socks5://")
	importBtn := button("解析并导入", widget.HighImportance, nil)
	importBtn.OnTapped = func() {
		raw := strings.TrimSpace(urlEntry.Text)
		if raw == "" {
			ui.err("导入失败", fmt.Errorf("请先粘贴节点链接"))
			return
		}
		ui.background(importBtn, func() func() {
			view, err := ui.svc.ImportNode(raw)
			return func() {
				if err != nil {
					ui.err("导入失败", err)
					return
				}
				urlEntry.SetText("")
				ui.clearPageDirty("node")
				ui.info("导入成功", "节点："+firstNonEmpty(view.Name, view.Server)+"\n已加入节点库并设为当前节点；点击「应用变更」后生效。")
				ui.refresh()
			}
		})
	}
	importPanel := panel("从分享链接导入", container.NewBorder(
		nil,
		container.NewVBox(
			wrappedMuted("链接只在本机解析，界面不回显凭据；导入时做格式与凭据校验，不建立真实连接。拒绝关闭证书校验的链接。"),
			container.NewHBox(importBtn),
		),
		nil, nil,
		field("节点链接", urlEntry),
	))

	nodeLabels := make([]string, 0, len(status.Nodes))
	nodeNames := make([]string, 0, len(status.Nodes))
	for _, node := range status.Nodes {
		nodeLabels = append(nodeLabels, nodeLabel(node))
		nodeNames = append(nodeNames, node.Name)
	}
	nodeSelect := widget.NewSelect(nodeLabels, nil)
	nodeSelect.PlaceHolder = "尚无已保存节点"
	for index, node := range status.Nodes {
		if node.Active {
			nodeSelect.SetSelectedIndex(index)
			break
		}
	}
	switchNode := func(btn *widget.Button, apply bool) {
		index := nodeSelect.SelectedIndex()
		if index < 0 || index >= len(nodeNames) {
			ui.err("切换节点失败", fmt.Errorf("请选择一个已保存节点"))
			return
		}
		name := nodeNames[index]
		ui.background(btn, func() func() {
			view, err := ui.svc.ActivateNode(name)
			if err != nil {
				return func() { ui.err("切换节点失败", err) }
			}
			label := firstNonEmpty(view.Name, view.Server)
			message := "已切换到 " + label + "；点击「应用变更」后生效。"
			if apply {
				result, err := ui.svc.Apply()
				if err != nil {
					return func() {
						ui.invalidatePathResults()
						ui.refresh()
						ui.err("已切换到 "+label+"，但应用失败", err)
					}
				}
				message = "已切换并应用：" + label + "\n" + result.Message
			}
			return func() {
				ui.clearPageDirty("node")
				ui.info("节点切换", message)
				ui.invalidatePathResults()
				ui.refresh()
			}
		})
	}
	switchBtn := button("仅切换", widget.MediumImportance, nil)
	switchBtn.OnTapped = func() { switchNode(switchBtn, false) }
	switchApplyBtn := button("切换并应用", widget.HighImportance, nil)
	switchApplyBtn.OnTapped = func() { switchNode(switchApplyBtn, true) }
	libraryPanel := panel("已保存节点", container.NewVBox(
		nodeSelect,
		container.NewHBox(switchBtn, switchApplyBtn, muted(fmt.Sprintf("共 %d 个节点；导入会加入列表", len(status.Nodes)))),
	))

	name := entry(base.Name)
	name.SetPlaceHolder("节点名称")
	protocol := widget.NewSelect([]string{"trojan", "vless", "vmess", "shadowsocks", "hysteria2", "tuic", "socks", "http"}, nil)
	protocol.SetSelected(firstNonEmpty(base.Protocol, "trojan"))
	server := entry(base.Server)
	port := widget.NewEntry()
	if base.Port > 0 {
		port.SetText(strconv.Itoa(base.Port))
	}
	uuid := widget.NewPasswordEntry()
	uuid.SetPlaceHolder(secretHint("VLESS/VMess/TUIC UUID", base.UUID))
	password := widget.NewPasswordEntry()
	password.SetPlaceHolder(secretHint("密码", base.Password))
	method := entry(base.Method)
	flow := entry(base.Flow)
	publicKey := entry(base.TLS.PublicKey)
	publicKey.SetPlaceHolder("留空表示不使用 Reality")
	shortID := entry(base.TLS.ShortID)
	transport := widget.NewSelect([]string{"tcp", "ws", "grpc", "httpupgrade", "http"}, nil)
	transport.SetSelected(firstNonEmpty(base.Transport.Type, "tcp"))
	host := entry(base.Transport.Host)
	path := entry(base.Transport.Path)
	serviceName := entry(base.Transport.ServiceName)
	serviceName.SetPlaceHolder("仅 gRPC")
	sni := entry(base.TLS.ServerName)
	alpn := entry(strings.Join(base.TLS.ALPN, ","))
	alpn.SetPlaceHolder("h2,http/1.1")
	fingerprintOptions := append([]string{"none"}, core.UTLSFingerprints...)
	if value := base.TLS.Fingerprint; value != "" && !slices.Contains(fingerprintOptions, value) {
		// Keep a value from an imported link selectable instead of dropping it.
		fingerprintOptions = append(fingerprintOptions, value)
	}
	fingerprint := widget.NewSelect(fingerprintOptions, nil)
	fingerprint.SetSelected(firstNonEmpty(base.TLS.Fingerprint, "none"))
	obfsPassword := widget.NewPasswordEntry()
	obfsPassword.SetPlaceHolder(secretHint("Hysteria2 obfs 密码", base.ObfsPassword))

	collect := func() (core.Node, error) {
		portValue, err := strconv.Atoi(strings.TrimSpace(port.Text))
		if err != nil || portValue < 1 || portValue > 65535 {
			return core.Node{}, fmt.Errorf("端口必须是 1-65535 之间的数字")
		}
		node := base
		node.Name = strings.TrimSpace(name.Text)
		node.Protocol = protocol.Selected
		node.Server = strings.TrimSpace(server.Text)
		node.Port = portValue
		// Blank secrets keep the stored value of the same node; the service
		// refuses to reuse them for another server or protocol.
		node.UUID = strings.TrimSpace(uuid.Text)
		node.Password = password.Text
		node.ObfsPassword = obfsPassword.Text
		node.Method = strings.TrimSpace(method.Text)
		node.Flow = strings.TrimSpace(flow.Text)
		node.TLS.ServerName = strings.TrimSpace(sni.Text)
		node.TLS.ALPN = splitComma(alpn.Text)
		if fingerprint.Selected != "" {
			node.TLS.Fingerprint = fingerprint.Selected
		}
		if node.TLS.Fingerprint == "none" {
			node.TLS.Fingerprint = ""
		}
		node.TLS.PublicKey = strings.TrimSpace(publicKey.Text)
		node.TLS.ShortID = strings.TrimSpace(shortID.Text)
		node.TLS.Reality = node.TLS.PublicKey != ""
		node.Transport.Type = transport.Selected
		node.Transport.Host = strings.TrimSpace(host.Text)
		node.Transport.Path = strings.TrimSpace(path.Text)
		node.Transport.ServiceName = strings.TrimSpace(serviceName.Text)
		return node, nil
	}
	ui.watch("node", name, protocol, server, port, uuid, password, method, flow, publicKey, shortID,
		transport, host, path, serviceName, sni, alpn, fingerprint, obfsPassword)

	saveBtn := button("保存并检查", widget.HighImportance, nil)
	saveBtn.OnTapped = func() {
		node, err := collect()
		if err != nil {
			ui.err("保存节点失败", err)
			return
		}
		nodeRev := ui.dirtyRevision("node")
		ui.background(saveBtn, func() func() {
			if _, err := ui.svc.SaveNode(node); err != nil {
				return func() { ui.err("保存节点失败", err) }
			}
			result, err := ui.svc.TestNode()
			return func() {
				ui.clearDirtyIf("node", nodeRev)
				ui.refresh()
				if err != nil {
					ui.err("节点已保存，但引擎检查失败", err)
					return
				}
				ui.showOutput("节点已保存 · 引擎检查", "已保存，点击「应用变更」后生效。\n\n"+checkReport(result))
			}
		})
	}

	group := func(title string, form *widget.Form) fyne.CanvasObject {
		return bounded(480, container.NewVBox(subheading(title), form))
	}
	connectionForm := widget.NewForm(
		widget.NewFormItem("名称", name),
		widget.NewFormItem("协议", protocol),
		widget.NewFormItem("服务器", server),
		widget.NewFormItem("端口", port),
	)
	credentialForm := widget.NewForm(
		widget.NewFormItem("UUID", uuid),
		widget.NewFormItem("密码", password),
		widget.NewFormItem("Obfs 密码", obfsPassword),
		widget.NewFormItem("加密方式", method),
		widget.NewFormItem("Flow", flow),
	)
	tlsForm := widget.NewForm(
		widget.NewFormItem("Reality 公钥", publicKey),
		widget.NewFormItem("Short ID", shortID),
		widget.NewFormItem("TLS SNI", sni),
		widget.NewFormItem("ALPN", alpn),
		widget.NewFormItem("指纹", fingerprint),
	)
	transportForm := widget.NewForm(
		widget.NewFormItem("传输", transport),
		widget.NewFormItem("Host", host),
		widget.NewFormItem("路径", path),
		widget.NewFormItem("gRPC 服务名", serviceName),
	)
	manualPanel := panel("手动配置", container.NewVBox(
		container.NewGridWithColumns(2,
			group("连接", connectionForm),
			group("凭据", credentialForm),
			group("TLS / Reality", tlsForm),
			group("传输", transportForm),
		),
		wrappedMuted("节点按名称保存：改名会另存为新节点并成为当前节点。凭据留空保留当前值；更换服务器或协议时必须重新输入。"),
		container.NewHBox(saveBtn, ui.applyButton("应用变更", widget.MediumImportance), button("恢复已保存值", widget.LowImportance, ui.reload)),
	))

	upstreamPanel := panel("上游出口", container.NewVBox(
		kv("模式", firstNonEmpty(status.Upstream.Mode, "auto"), "地址", upstreamSummary(status.Upstream), "说明", "上游代理同时供节点出站与桥接探活使用。"),
		button("配置上游出口", widget.MediumImportance, func() { ui.showPage("bridge") }),
	))

	checkPanel := panel("引擎检查", container.NewBorder(
		wrappedBody("生成运行配置并调用内嵌引擎检查；不启动服务、不修改系统，也不建立真实连接。连通性请看总览的站点检测。"),
		container.NewHBox(ui.checkNodeButton("运行检查", widget.HighImportance)),
		nil, nil,
	))
	return container.New(layout.NewCustomPaddedVBoxLayout(16),
		libraryPanel,
		container.NewGridWithColumns(2, importPanel, checkPanel),
		manualPanel,
		upstreamPanel,
	)
}

// checkNodeButton runs the engine config check in the background.
func (ui *App) checkNodeButton(text string, importance widget.Importance) *widget.Button {
	btn := button(text, importance, nil)
	btn.OnTapped = func() {
		ui.background(btn, func() func() {
			result, err := ui.svc.TestNode()
			return func() {
				if err != nil {
					ui.err("引擎检查失败", err)
					return
				}
				ui.showOutput("引擎检查", checkReport(result))
			}
		})
	}
	return btn
}

func checkReport(result svcapp.CheckResult) string {
	verdict := "通过"
	if !result.OK {
		verdict = "未通过"
	}
	return fmt.Sprintf("引擎配置检查：%s\n引擎：%s\n运行配置：%s\n\n%s", verdict, result.Engine, result.ConfigPath, result.Output)
}

func nodeHop(node core.NodeView) string {
	if node.Server == "" {
		return "节点 · 未配置"
	}
	return strings.ToUpper(node.Protocol) + " · " + nodeAddress(node)
}

func nodeAddress(node core.NodeView) string {
	if node.Server == "" {
		return "尚未配置"
	}
	return net.JoinHostPort(node.Server, strconv.Itoa(node.Port))
}

func secretState(node core.NodeView) string {
	if node.Password == core.MaskedSecret || node.UUID == core.MaskedSecret {
		return "已保存（不回显）"
	}
	return "—"
}

func secretHint(label, stored string) string {
	if stored == core.MaskedSecret {
		return label + "：已保存，留空保留"
	}
	return label + "：未保存"
}

func nodeLabel(node core.NodeView) string {
	name := strings.TrimSpace(node.Name)
	if name == "" {
		name = nodeAddress(node)
	}
	active := ""
	if node.Active {
		active = "● "
	}
	return fmt.Sprintf("%s%s · %s · %s", active, name, node.Protocol, nodeAddress(node))
}

func metric(label, value, detail string) fyne.CanvasObject {
	// Values such as "embedded sing-box" are wider than a quarter-width card
	// at the default window size; keep them inside the card.
	valueLabel := heading(value)
	valueLabel.Truncation = fyne.TextTruncateEllipsis
	return panel("", container.NewVBox(
		muted(label),
		valueLabel,
		muted(detail),
	))
}

func upstreamSummary(up core.Upstream) string {
	if !up.Configured() {
		return "未配置"
	}
	return net.JoinHostPort(up.Host, strconv.Itoa(up.Port))
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
