package gui

import (
	"fmt"
	"strconv"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"github.com/robinhoo1973/causeway/internal/core"
)

func (ui *App) pageOverview() fyne.CanvasObject {
	status := ui.status
	stateText := "等待配置节点"
	if status.NodeConfigured {
		stateText = "运行正常"
	}
	stateColor := colorAmber
	if status.NodeConfigured {
		stateColor = colorAccent
	}
	hero := container.NewVBox(
		container.NewHBox(statusDot(stateColor), heading(stateText), chip("公司代理 → 节点分流", "direct")),
		body("公司代理可达时节点经 HTTP CONNECT 出站；家庭网络按模式直连；未知网络默认阻断。"),
		container.NewHBox(
			chip("本机应用", "direct"), muted("→"),
			chip("本地代理 :2080", "proxy"), muted("→"),
			chip("公司代理", "proxy"), muted("→"),
			chip("节点", "proxy"), muted("→"),
			chip("互联网", "direct"),
		),
		container.NewGridWithColumns(4,
			metric("本地代理", ":2080", "mixed · 仅本机"),
			metric("用户规则", strconv.Itoa(status.Split.Policy.Count(core.ActionProxy)+status.Split.Policy.Count(core.ActionDirect)+status.Split.Policy.Count(core.ActionBlock)), "代理 / 直连 / 拦截"),
			metric("网络模式", status.NetworkMode.Label(), "按指纹自动应用策略"),
			metric("引擎", firstNonEmpty(status.Engine, "未检测"), firstNonEmpty(status.EngineVersion, "sing-box")),
		),
	)
	heroPanel := panel("当前通路", hero)

	nodeValue := "尚未配置"
	if status.Node.Server != "" {
		nodeValue = status.Node.Server + ":" + strconv.Itoa(status.Node.Port)
	}
	nodeRows := [][]string{
		{"协议", firstNonEmpty(status.Node.Protocol, "trojan")},
		{"服务器", nodeValue},
		{"传输", firstNonEmpty(status.Node.Transport.Type, "tcp") + " " + status.Node.Transport.Path},
		{"TLS / SNI", firstNonEmpty(status.Node.TLS.ServerName, "自动")},
		{"密码", status.Node.Password},
		{"上游", upstreamSummary(status.Upstream)},
	}
	nodePanel := panel("节点详情", dataTable([]string{"字段", "值"}, nodeRows))

	proxyCount := status.Split.Policy.Count(core.ActionProxy)
	directCount := status.Split.Policy.Count(core.ActionDirect)
	blockCount := status.Split.Policy.Count(core.ActionBlock)
	rulePanel := panel("用户策略概览", container.NewVBox(
		dataTable([]string{"动作", "数量"}, [][]string{
			{"代理", strconv.Itoa(proxyCount)},
			{"直连", strconv.Itoa(directCount)},
			{"拦截", strconv.Itoa(blockCount)},
		}),
		muted("模式："+status.Split.Mode.Label()+" · 数据源 "+strconv.Itoa(status.Sources.Ready())+"/"+strconv.Itoa(status.Sources.Total())+" 就绪"),
		button("管理规则", widget.MediumImportance, func() { ui.showPage("rules") }),
	))

	bridgePanel := panel("自动网络识别", container.NewVBox(
		kv("当前模式", status.NetworkMode.Label(),
			"公司代理", upstreamSummary(status.Upstream),
			"信任网络", strconv.Itoa(len(status.Bridge.Trusted[core.NetworkHome]))+" 家庭 · "+strconv.Itoa(len(status.Bridge.Trusted[core.NetworkHotel]))+" 酒店"),
		button("配置网络策略", widget.MediumImportance, func() { ui.showPage("bridge") }),
	))

	actions := container.NewHBox(
		button("测试节点", widget.MediumImportance, func() {
			result, err := ui.svc.TestNode()
			if err != nil {
				ui.err("节点测试失败", err)
				return
			}
			ui.showOutput("节点测试", fmt.Sprintf("engine: %s\nok: %v\nconfig: %s\n\n%s", result.Engine, result.OK, result.ConfigPath, result.Output))
		}),
		button("保存并应用", widget.HighImportance, func() {
			result, err := ui.svc.Apply()
			if err != nil {
				ui.err("应用失败", err)
				return
			}
			ui.info("已应用", result.Message)
			ui.refresh()
		}),
	)
	return container.NewVBox(
		heroPanel,
		ui.siteTilesPanel(),
		actions,
		container.NewGridWithColumns(2, nodePanel, rulePanel),
		bridgePanel,
	)
}

func (ui *App) pageNode() fyne.CanvasObject {
	status := ui.status
	urlEntry := widget.NewEntry()
	urlEntry.SetPlaceHolder("trojan:// / vless:// / vmess:// / ss:// / hysteria2:// / tuic:// / socks5://")

	server := widget.NewEntry()
	server.SetText(status.Node.Server)
	port := widget.NewEntry()
	if status.Node.Port > 0 {
		port.SetText(strconv.Itoa(status.Node.Port))
	}
	protocol := widget.NewSelect([]string{"trojan", "vless", "vmess", "shadowsocks", "hysteria2", "tuic", "socks", "http"}, nil)
	protocol.SetSelected(firstNonEmpty(status.Node.Protocol, "trojan"))
	uuid := widget.NewEntry()
	uuid.SetPlaceHolder("VLESS/VMess/TUIC UUID；留空保留")
	method := widget.NewEntry()
	method.SetText(status.Node.Method)
	flow := widget.NewEntry()
	flow.SetText(status.Node.Flow)
	publicKey := widget.NewEntry()
	publicKey.SetPlaceHolder("Reality public key")
	shortID := widget.NewEntry()
	shortID.SetPlaceHolder("Reality short id")
	password := widget.NewPasswordEntry()
	password.SetPlaceHolder("留空保留当前密码")
	transport := widget.NewSelect([]string{"tcp", "ws", "grpc", "httpupgrade", "http"}, nil)
	transport.SetSelected(firstNonEmpty(status.Node.Transport.Type, "tcp"))
	host := widget.NewEntry()
	host.SetText(status.Node.Transport.Host)
	path := widget.NewEntry()
	path.SetText(status.Node.Transport.Path)
	sni := widget.NewEntry()
	sni.SetText(status.Node.TLS.ServerName)
	fingerprint := widget.NewSelect([]string{"none", "chrome", "firefox", "safari", "randomized"}, nil)
	fingerprint.SetSelected(firstNonEmpty(status.Node.TLS.Fingerprint, "none"))

	importBtn := button("解析并测试", widget.HighImportance, func() {
		view, err := ui.svc.ImportNode(strings.TrimSpace(urlEntry.Text))
		if err != nil {
			ui.err("导入失败", err)
			return
		}
		ui.info("导入成功", "节点："+firstNonEmpty(view.Name, view.Server)+"\n已加入节点库并设为当前节点；保存前请执行测试。")
		ui.refresh()
	})
	importPanel := panel("从分享链接导入", container.NewVBox(
		field("节点链接", urlEntry),
		importBtn,
		muted("凭据只在本机处理；拒绝关闭证书校验的链接。"),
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
	switchNode := func(apply bool) {
		index := nodeSelect.SelectedIndex()
		if index < 0 || index >= len(nodeNames) {
			ui.err("切换节点失败", fmt.Errorf("请选择一个已保存节点"))
			return
		}
		view, err := ui.svc.ActivateNode(nodeNames[index])
		if err != nil {
			ui.err("切换节点失败", err)
			return
		}
		message := "已切换到 " + firstNonEmpty(view.Name, view.Server) + "；点击应用后生效。"
		if apply {
			result, err := ui.svc.Apply()
			if err != nil {
				ui.err("应用节点失败", err)
				return
			}
			message = "已切换并应用：" + firstNonEmpty(view.Name, view.Server) + "\n" + result.Message
		}
		ui.info("节点切换", message)
		ui.refresh()
	}
	libraryPanel := panel("已保存节点", container.NewVBox(
		nodeSelect,
		container.NewHBox(
			button("切换节点", widget.MediumImportance, func() { switchNode(false) }),
			button("切换并应用", widget.HighImportance, func() { switchNode(true) }),
			muted(fmt.Sprintf("共 %d 个节点；导入会加入列表", len(status.Nodes))),
		),
	))

	form := container.NewVBox(
		widget.NewForm(
			widget.NewFormItem("协议", protocol),
			widget.NewFormItem("服务器", server),
			widget.NewFormItem("端口", port),
			widget.NewFormItem("UUID", uuid),
			widget.NewFormItem("Method", method),
			widget.NewFormItem("Flow", flow),
			widget.NewFormItem("Reality Public Key", publicKey),
			widget.NewFormItem("Reality Short ID", shortID),
			widget.NewFormItem("密码", password),
			widget.NewFormItem("传输", transport),
			widget.NewFormItem("Host", host),
			widget.NewFormItem("路径", path),
			widget.NewFormItem("TLS SNI", sni),
			widget.NewFormItem("指纹", fingerprint),
		),
	)
	manualPanel := panel("手动配置", container.NewVBox(form, container.NewHBox(
		button("测试并保存", widget.HighImportance, func() {
			portValue, _ := strconv.Atoi(strings.TrimSpace(port.Text))
			node := core.Node{
				Protocol: protocol.Selected,
				Name:     firstNonEmpty(status.Node.Name, server.Text),
				Server:   strings.TrimSpace(server.Text),
				Port:     portValue,
				UUID:     strings.TrimSpace(uuid.Text),
				Method:   strings.TrimSpace(method.Text),
				Flow:     strings.TrimSpace(flow.Text),
				Password: password.Text,
				TLS: core.TLS{
					ServerName:  strings.TrimSpace(sni.Text),
					Fingerprint: fingerprint.Selected,
					PublicKey:   strings.TrimSpace(publicKey.Text),
					ShortID:     strings.TrimSpace(shortID.Text),
					Reality:     strings.TrimSpace(publicKey.Text) != "",
				},
				Transport: core.Transport{
					Type: transport.Selected, Host: strings.TrimSpace(host.Text),
					Path: strings.TrimSpace(path.Text),
				},
			}
			if _, err := ui.svc.SaveNode(node); err != nil {
				ui.err("保存节点失败", err)
				return
			}
			result, err := ui.svc.TestNode()
			if err != nil {
				ui.err("节点测试失败", err)
				return
			}
			ui.showOutput("保存并测试", fmt.Sprintf("ok: %v\nengine: %s\nconfig: %s\n\n%s", result.OK, result.Engine, result.ConfigPath, result.Output))
			ui.refresh()
		}),
		button("恢复已保存值", widget.LowImportance, ui.refresh),
	)))

	upstreamPanel := panel("上游出口", container.NewVBox(
		kv("模式", status.Upstream.Mode, "地址", upstreamSummary(status.Upstream), "说明", "公司代理同时供节点 detour 与桥接探活使用。"),
		button("配置上游出口", widget.MediumImportance, func() { ui.showPage("bridge") }),
	))

	testPanel := panel("连接测试", container.NewVBox(
		body("测试会生成运行配置并调用引擎检查；不会启动服务或修改系统。"),
		button("运行测试", widget.HighImportance, func() {
			result, err := ui.svc.TestNode()
			if err != nil {
				ui.err("测试失败", err)
				return
			}
			ui.showOutput("引擎检查", fmt.Sprintf("ok: %v\nengine: %s\nconfig: %s\n\n%s", result.OK, result.Engine, result.ConfigPath, result.Output))
		}),
	))
	return container.NewVBox(
		libraryPanel,
		container.NewGridWithColumns(2, importPanel, testPanel),
		container.NewGridWithColumns(2, manualPanel, upstreamPanel),
	)
}

func nodeLabel(node core.NodeView) string {
	name := strings.TrimSpace(node.Name)
	if name == "" {
		name = fmt.Sprintf("%s:%d", node.Server, node.Port)
	}
	active := ""
	if node.Active {
		active = "● "
	}
	return fmt.Sprintf("%s%s · %s · %s:%d", active, name, node.Protocol, node.Server, node.Port)
}

func metric(label, value, detail string) fyne.CanvasObject {
	return panel("", container.NewVBox(
		muted(label),
		heading(value),
		muted(detail),
	))
}

func upstreamSummary(up core.Upstream) string {
	if up.Host == "" || up.Port == 0 {
		return "直连"
	}
	return up.Host + ":" + strconv.Itoa(up.Port)
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
