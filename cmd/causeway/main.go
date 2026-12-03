package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/robinhoo1973/causeway/internal/app"
	"github.com/robinhoo1973/causeway/internal/askpass"
	"github.com/robinhoo1973/causeway/internal/config"
	"github.com/robinhoo1973/causeway/internal/core"
	"github.com/robinhoo1973/causeway/internal/dataplane"
	"github.com/robinhoo1973/causeway/internal/gui"
	"github.com/robinhoo1973/causeway/internal/platform"
	"github.com/robinhoo1973/causeway/internal/tui"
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
	case "tui":
		if err := tui.Run(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	case "web":
		addr := "127.0.0.1:8787"
		if len(os.Args) > 2 {
			addr = os.Args[2]
		}
		if err := webui.Run(addr); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	case "status":
		status := svc.Status()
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
		path, _, err := svc.BuildRuntime()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println(path)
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
			fmt.Fprintln(os.Stderr, "usage: causeway import 'trojan://...'")
			os.Exit(2)
		}
		view, err := svc.ImportNode(os.Args[2])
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
		state, err := svc.ReconcileNetwork()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Printf("%s · %s · %s\n", state.Mode.Label(), state.Fingerprint, state.Detail)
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
		usage()
	}
}

func usage() {
	fmt.Println(`Causeway — 网络通路控制台

usage:
  causeway gui
  causeway tui
  causeway status
  causeway test
  causeway apply
  causeway import 'trojan://...'
  causeway nodes
  causeway nodes import <nodes.json>
  causeway use <node-name> [--apply]
  causeway dataplane
  causeway version`)
}

func runDaemon(svc *app.Service) {
	write := func() {
		path, _, err := svc.BuildRuntime()
		if err != nil {
			log.Printf("runtime build failed: %v", err)
			return
		}
		log.Printf("runtime written: %s", path)
	}
	write()
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	ticker := time.NewTicker(90 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			log.Print("causeway daemon stopped")
			return
		case <-ticker.C:
			if _, err := svc.ReconcileNetwork(); err != nil {
				log.Printf("network reconcile failed: %v", err)
			}
			write()
		}
	}
}

func needsWindowsElevation(command string) bool {
	switch command {
	case "version", "--version", "-v", "help", "--help", "-h", "askpass":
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
	case "import", "apply", "sources", "network", "migrate", "daemon", "test", "dataplane", "nodes", "use":
		fmt.Fprintln(os.Stderr, "需要 root 权限：sudo causeway "+command)
		if command == "gui" {
			fmt.Fprintln(os.Stderr, "GUI 保留显示环境：sudo -E causeway gui")
		}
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
