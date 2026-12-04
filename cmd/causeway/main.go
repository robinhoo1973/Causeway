package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/robinhoo1973/causeway/internal/app"
	"github.com/robinhoo1973/causeway/internal/askpass"
	"github.com/robinhoo1973/causeway/internal/config"
	"github.com/robinhoo1973/causeway/internal/core"
	"github.com/robinhoo1973/causeway/internal/dataplane"
	"github.com/robinhoo1973/causeway/internal/gui"
	"github.com/robinhoo1973/causeway/internal/langateway"
	"github.com/robinhoo1973/causeway/internal/platform"
	"github.com/robinhoo1973/causeway/internal/version"
	"github.com/robinhoo1973/causeway/internal/webui"
)

func main() {
	if strings.HasSuffix(os.Args[0], "causeway-askpass") {
		runAskpass()
		return
	}
	if len(os.Args) < 2 {
		usage()
		return
	}
	command := os.Args[1]
	if command == "help" || command == "--help" || command == "-h" {
		usage()
		return
	}
	// Reject unknown commands before UAC elevation or loading config.
	if !commands[command] {
		fmt.Fprintf(os.Stderr, "未知命令：%s（运行 causeway help 查看可用命令）\n", command)
		os.Exit(2)
	}
	if runtime.GOOS == "windows" && needsWindowsElevation(command) && !platform.IsElevated() {
		started, err := platform.RelaunchElevated(os.Args[1:])
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if started {
			return
		}
	}
	requireRoot(command)
	svc := app.New()
	switch command {
	case "gui":
		if err := gui.Run(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	case "web":
		opts, err := parseWebArgs(os.Args[2:])
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		if err := webui.Run(opts); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	case "status":
		status := svc.Status()
		if len(os.Args) > 2 && os.Args[2] == "--brief" {
			printBriefStatus(status)
			break
		}
		data, _ := json.MarshalIndent(status, "", "  ")
		fmt.Println(string(data))
	case "test":
		result, err := svc.TestNode()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Printf("engine: %s\nok: %v\nconfig: %s\n%s\n", result.Engine, result.OK, result.ConfigPath, result.Output)
		if !result.OK {
			os.Exit(1)
		}
	case "runtime":
		// Service start hook (ExecStartPre): publish the checked runtime, or
		// keep the last good one when the saved config fails the check.
		result, err := svc.DeployRuntime()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if result.Warning != "" {
			fmt.Fprintln(os.Stderr, "警告："+result.Warning)
		}
		fmt.Println(result.Path)
	case "apply":
		result, err := svc.Apply()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println(result.Message)
	case "migrate":
		message, err := svc.MigrateLegacy()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println(message)
	case "nodes":
		if len(os.Args) > 2 && os.Args[2] == "rm" {
			if len(os.Args) != 4 {
				fmt.Fprintln(os.Stderr, "usage: causeway nodes rm <node-name>")
				os.Exit(2)
			}
			exitOnError(svc.DeleteNode(os.Args[3]))
			fmt.Printf("已删除节点「%s」\n", os.Args[3])
			break
		}
		if len(os.Args) > 2 && os.Args[2] == "import" {
			if len(os.Args) < 4 {
				fmt.Fprintln(os.Stderr, "usage: causeway nodes import <nodes.json>")
				os.Exit(2)
			}
			data, err := os.ReadFile(os.Args[3])
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			var nodes []core.Node
			active := ""
			if err := json.Unmarshal(data, &nodes); err != nil {
				var payload struct {
					Nodes  []core.Node `json:"nodes"`
					Active string      `json:"active"`
				}
				if err := json.Unmarshal(data, &payload); err != nil {
					fmt.Fprintln(os.Stderr, "nodes.json 必须是节点数组或 {\"nodes\":[...]}")
					os.Exit(1)
				}
				nodes = payload.Nodes
				active = payload.Active
			}
			added, err := svc.ImportNodes(nodes)
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			if active != "" {
				if _, err := svc.ActivateNode(active); err != nil {
					fmt.Fprintln(os.Stderr, "导入成功，但激活节点失败："+err.Error())
					os.Exit(1)
				}
			}
			fmt.Printf("已导入 %d 个新节点，共 %d 个\n", added, len(svc.Nodes()))
			break
		}
		nodes := svc.Nodes()
		if len(nodes) == 0 {
			fmt.Println("未保存节点")
			break
		}
		for _, node := range nodes {
			marker := " "
			if node.Active {
				marker = "*"
			}
			fmt.Printf("%s %s\t%s\t%s:%d\n", marker, node.Name, node.Protocol, node.Server, node.Port)
		}
	case "use":
		if len(os.Args) < 3 {
			fmt.Fprintln(os.Stderr, "usage: causeway use <node-name> [--apply]")
			os.Exit(2)
		}
		view, err := svc.ActivateNode(os.Args[2])
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Printf("已切换节点: %s %s:%d\n", view.Name, view.Server, view.Port)
		if len(os.Args) > 3 && os.Args[3] == "--apply" {
			result, err := svc.Apply()
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			fmt.Println(result.Message)
		}
	case "import":
		if len(os.Args) < 3 {
			fmt.Fprintln(os.Stderr, "usage: causeway import 'trojan://...' | causeway import -")
			os.Exit(2)
		}
		link := os.Args[2]
		if link == "-" {
			// Reading the link from stdin keeps its password out of the
			// shell history and the process list.
			link = readStdinLine()
		}
		view, err := svc.ImportNode(link)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Printf("imported: %s %s:%d\n", view.Name, view.Server, view.Port)
	case "sources":
		message, err := svc.RefreshSources()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println(message)
	case "network":
		runNetwork(svc)
	case "mode":
		runMode(svc)
	case "config":
		runConfig(svc)
	case "service":
		runService(svc)
	case "logs":
		lines := 200
		if len(os.Args) > 2 {
			if len(os.Args) != 4 || os.Args[2] != "-n" {
				fmt.Fprintln(os.Stderr, "usage: causeway logs [-n <lines>]")
				os.Exit(2)
			}
			n, err := strconv.Atoi(os.Args[3])
			if err != nil || n < 1 {
				fmt.Fprintln(os.Stderr, "行数必须是正整数")
				os.Exit(2)
			}
			lines = n
		}
		text, err := svc.Logs(lines)
		exitOnError(err)
		fmt.Print(text)
	case "lan":
		runLAN(svc)
	case "dns":
		runDNS(svc)
	case "dataplane":
		path := os.Getenv("CAUSEWAY_RUNTIME_CONFIG")
		if path == "" {
			path = config.DefaultPaths().Runtime("config.json")
		}
		if err := dataplane.Run(path); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	case "helper":
		if !platform.IsElevated() {
			fmt.Fprintln(os.Stderr, "helper requires root")
			os.Exit(2)
		}
		if err := app.ServeHelper(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	case "daemon":
		runDaemon(svc)
	case "version", "--version", "-v":
		fmt.Println("causeway", version.Version, "build", version.BuildNumber())
	default:
		fmt.Fprintf(os.Stderr, "命令 %s 没有处理分支\n", command)
		os.Exit(2)
	}
}

// commands must list every top-level command handled by the switch in main.
var commands = map[string]bool{
	"gui": true, "web": true,
	"status": true, "test": true, "runtime": true, "apply": true, "migrate": true,
	"nodes": true, "use": true, "import": true, "sources": true, "network": true,
	"mode": true, "config": true, "service": true, "logs": true,
	"lan": true, "dns": true, "dataplane": true, "helper": true, "daemon": true,
	"version": true, "--version": true, "-v": true,
}

func usage() {
	fmt.Println(`Causeway — 网络通路控制台

usage:
  causeway gui
  causeway web [127.0.0.1:8787] [--no-browser] [--insecure-listen]
  causeway status [--brief]
  causeway test                         检查当前配置能否被引擎接受
  causeway apply                        应用已保存的配置并重启数据面
  causeway import 'trojan://...'        导入并启用节点（用 - 从标准输入读取）
  causeway nodes
  causeway nodes import <nodes.json>
  causeway nodes rm <node-name>
  causeway use <node-name> [--apply]
  causeway mode [smart|overseas|travel|global|direct] [--apply]
  causeway network [detect]             立即检测网络并按需切换
  causeway network show
  causeway network pin <office|home|hotel|unknown> [--apply]
  causeway network unpin
  causeway config get <upstream|split|bridge|dns|lan|sources>
  causeway config set <section> <file|-> [--rev <revision>] [--apply]
  causeway service status|stop
  causeway service restart [causeway.service|causewayd.service]
  causeway logs [-n <lines>]
  causeway sources                      立即更新规则源
  causeway lan enable --interface br-lan --cidr 192.168.50.0/24
  causeway lan disable
  causeway lan status [--json]
  causeway lan interfaces
  causeway dns apply|backup|restore
  causeway dataplane
  causeway version

保存的修改在 apply、服务重启或网络模式切换时生效；未加 --apply 时只保存。`)
}

func runDNS(svc *app.Service) {
	if len(os.Args) < 3 {
		fmt.Fprintln(os.Stderr, "usage: causeway dns apply|backup|restore")
		os.Exit(2)
	}
	switch os.Args[2] {
	case "apply":
		if err := svc.ApplyDNS(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println("系统 DNS 已指向 Causeway TUN")
	case "backup":
		path, err := svc.EnsureDNSBackup()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println(path)
	case "restore":
		// Also the ExecStopPost hook, which runs while a stop or restart
		// holds the deploy lock, so it must not take that lock.
		message, err := svc.RestoreDNSHook()
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return
			}
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println(message)
	default:
		fmt.Fprintln(os.Stderr, "usage: causeway dns apply|backup|restore")
		os.Exit(2)
	}
}

func runLAN(svc *app.Service) {
	if len(os.Args) < 3 {
		fmt.Fprintln(os.Stderr, "usage: causeway lan enable|disable|status|apply|cleanup [options]")
		os.Exit(2)
	}
	switch os.Args[2] {
	case "status":
		status := svc.LANGatewayStatus()
		if len(os.Args) > 3 && os.Args[3] == "--json" {
			data, _ := json.MarshalIndent(status, "", "  ")
			fmt.Println(string(data))
			return
		}
		fmt.Printf("enabled: %v\nhealthy: %v\ninterfaces: %s\ncidrs: %s\ntun: %s\ndns: %s\nnat: %s\nfail_mode: %s\nrules: %v\nip_forward: %v\n",
			status.Enabled, status.Healthy, strings.Join(status.Interfaces, ","), strings.Join(status.CIDRs, ","),
			status.TUN, status.DNSEndpoint, status.NAT, status.FailMode, status.RulesInstalled, status.IPForward)
		if status.LastError != "" {
			fmt.Println("last_error:", status.LastError)
		}
	case "enable":
		cfg := svc.Config().LANGateway
		cfg.Enabled = true
		for index := 3; index < len(os.Args); index++ {
			switch os.Args[index] {
			case "--interface":
				index++
				if index < len(os.Args) {
					cfg.Interfaces = strings.Split(os.Args[index], ",")
				}
			case "--cidr":
				index++
				if index < len(os.Args) {
					cfg.CIDRs = strings.Split(os.Args[index], ",")
				}
			case "--nat":
				index++
				if index < len(os.Args) {
					cfg.NAT = os.Args[index]
				}
			case "--fail-open":
				cfg.FailMode = "open"
			case "--fail-closed":
				cfg.FailMode = "closed"
			case "--dns-endpoint":
				index++
				if index < len(os.Args) {
					cfg.DNS.Endpoint = os.Args[index]
				}
			case "--allow-proxy-port":
				cfg.AllowProxyPort = true
			default:
				fmt.Fprintln(os.Stderr, "未知参数:", os.Args[index])
				os.Exit(2)
			}
		}
		eligible := map[string]bool{}
		for _, name := range langateway.Interfaces() {
			eligible[name] = true
		}
		for _, name := range cfg.Interfaces {
			if !eligible[name] {
				fmt.Fprintf(os.Stderr, "接口 %s 不适合作为 LAN 网关（需要 IPv4 且不是默认路由/TUN/VPN）\n", name)
				os.Exit(1)
			}
		}
		if err := svc.SaveLANGateway(cfg); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		result, err := svc.Apply()
		if err != nil {
			fmt.Fprintln(os.Stderr, "LAN 网关配置已保存，但应用失败："+err.Error())
			os.Exit(1)
		}
		status := svc.LANGatewayStatus()
		fmt.Printf("LAN 网关已启用 · %s · %s\n%s\n", result.Message, langatewayEndpoint(status), status.TUN)
	case "disable":
		cfg := svc.Config().LANGateway
		cfg.Enabled = false
		if err := svc.SaveLANGateway(cfg); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if err := svc.CleanupLANGateway(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println("LAN 网关已关闭")
	case "interfaces":
		for _, name := range langateway.Interfaces() {
			fmt.Println(name)
		}
	case "apply":
		status, err := svc.ApplyLANGateway()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if status.Enabled {
			fmt.Printf("LAN 网关规则已安装 · %s · %s\n", langatewayEndpoint(status), status.TUN)
		}
	case "cleanup":
		if err := svc.CleanupLANGateway(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	default:
		fmt.Fprintln(os.Stderr, "usage: causeway lan enable|disable|status|interfaces|apply|cleanup")
		os.Exit(2)
	}
}

func langatewayEndpoint(status langateway.Status) string {
	return status.DNSEndpoint
}

// runDaemon re-detects the network periodically (and on SIGHUP) and
// redeploys the data plane when the mode changes. Publishing the runtime is
// left to apply and the service start hook.
func runDaemon(svc *app.Service) {
	interval := func() time.Duration {
		seconds := svc.Config().Upstream.IntervalSeconds
		if seconds < 30 {
			seconds = 30
		}
		return time.Duration(seconds) * time.Second
	}
	var last app.NetworkState
	check := func() {
		state, err := svc.AutoReconcileNetwork()
		if err != nil {
			log.Printf("network reconcile failed: %v", err)
		}
		if state.Mode != last.Mode || state.Pinned != last.Pinned || state.Candidate != last.Candidate || state.Inconclusive != last.Inconclusive {
			log.Printf("network: %s · %s", state.Mode, state.Detail)
		}
		last = state
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP)
	defer signal.Stop(hup)
	current := interval()
	ticker := time.NewTicker(current)
	defer ticker.Stop()
	log.Printf("causeway daemon started; network check every %s", current)
	check()
	for {
		select {
		case <-ctx.Done():
			log.Print("causeway daemon stopped")
			return
		case <-hup:
			check()
		case <-ticker.C:
			check()
		}
		if next := interval(); next != current {
			current = next
			ticker.Reset(current)
			log.Printf("network check interval changed to %s", current)
		}
	}
}

func needsWindowsElevation(command string) bool {
	switch command {
	case "version", "--version", "-v":
		return false
	default:
		return true
	}
}

func requireRoot(command string) {
	if platform.IsElevated() || os.Getenv("CAUSEWAY_CONFIG_DIR") != "" {
		return
	}
	switch command {
	case "import", "apply", "sources", "network", "migrate", "daemon", "test", "dataplane", "nodes", "use", "lan", "dns",
		"mode", "config", "service", "logs":
		fmt.Fprintln(os.Stderr, "需要 root 权限：sudo causeway "+command)
		os.Exit(2)
	}
}

func runAskpass() {
	password, err := askpass.Run()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println(password)
}

func parseWebArgs(args []string) (webui.Options, error) {
	opts := webui.Options{Addr: "127.0.0.1:8787", OpenBrowser: true}
	addrSet := false
	for _, arg := range args {
		switch {
		case arg == "--insecure-listen":
			opts.AllowRemote = true
		case arg == "--no-browser":
			opts.OpenBrowser = false
		case strings.HasPrefix(arg, "-"):
			return opts, fmt.Errorf("未知参数 %s；用法: causeway web [地址:端口] [--no-browser] [--insecure-listen]", arg)
		case !addrSet:
			opts.Addr = arg
			addrSet = true
		default:
			return opts, fmt.Errorf("多余参数 %s；用法: causeway web [地址:端口] [--no-browser] [--insecure-listen]", arg)
		}
	}
	return opts, nil
}
