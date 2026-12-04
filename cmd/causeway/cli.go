package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/robinhoo1973/causeway/internal/app"
	"github.com/robinhoo1973/causeway/internal/core"
)

const (
	savedNotApplied = "已保存；运行 causeway apply 后生效（服务重启或网络模式切换时也会生效）"
	maxConfigInput  = 4 << 20
)

func exitOnError(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func exitUsage(text string) {
	fmt.Fprintln(os.Stderr, "usage: "+text)
	os.Exit(2)
}

// takeFlag removes every occurrence of flag from args.
func takeFlag(args []string, flag string) ([]string, bool) {
	out, found := make([]string, 0, len(args)), false
	for _, arg := range args {
		if arg == flag {
			found = true
			continue
		}
		out = append(out, arg)
	}
	return out, found
}

// takeOption removes "name value" from args and returns the value.
func takeOption(args []string, name string) ([]string, string, bool) {
	for index, arg := range args {
		if arg != name {
			continue
		}
		if index+1 >= len(args) {
			return args, "", false
		}
		return append(append([]string{}, args[:index]...), args[index+2:]...), args[index+1], true
	}
	return args, "", true
}

func applyNow(svc *app.Service) {
	result, err := svc.Apply()
	exitOnError(err)
	fmt.Println(result.Message)
}

func readStdinLine() string {
	line, err := bufio.NewReader(io.LimitReader(os.Stdin, 64<<10)).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		exitOnError(err)
	}
	line = strings.TrimSpace(line)
	if line == "" {
		fmt.Fprintln(os.Stderr, "标准输入为空")
		os.Exit(2)
	}
	return line
}

func runMode(svc *app.Service) {
	args, apply := takeFlag(os.Args[2:], "--apply")
	const usage = "causeway mode [smart|overseas|travel|global|direct] [--apply]"
	switch len(args) {
	case 0:
		if apply {
			exitUsage(usage)
		}
		current := svc.Config().Split.Mode
		for _, mode := range core.SplitModes {
			marker := " "
			if mode == current {
				marker = "*"
			}
			fmt.Printf("%s %-9s %s\n", marker, mode, mode.Label())
		}
	case 1:
		mode := core.SplitMode(args[0])
		exitOnError(svc.SetSplitMode(mode))
		fmt.Println("分流模式：" + mode.Label())
		if apply {
			applyNow(svc)
		} else {
			fmt.Println(savedNotApplied)
		}
	default:
		exitUsage(usage)
	}
}

func runNetwork(svc *app.Service) {
	args, apply := takeFlag(os.Args[2:], "--apply")
	const usage = "causeway network [detect|show] | network pin <office|home|hotel|unknown> [--apply] | network unpin"
	sub := "detect"
	if len(args) > 0 {
		sub, args = args[0], args[1:]
	}
	switch {
	case sub == "detect" && len(args) == 0 && !apply:
		_, err := svc.ReconcileNetwork()
		printNetwork(svc.Status())
		exitOnError(err)
	case sub == "show" && len(args) == 0 && !apply:
		printNetwork(svc.Status())
	case sub == "pin" && len(args) == 1:
		mode := core.NetworkMode(args[0])
		exitOnError(svc.PinNetwork(mode))
		fmt.Println("网络模式已固定为" + mode.Label() + "，自动检测不再切换")
		if apply {
			applyNow(svc)
		} else {
			fmt.Println(savedNotApplied)
		}
	case sub == "unpin" && len(args) == 0 && !apply:
		exitOnError(svc.UnpinNetwork())
		fmt.Println("已解除固定，causewayd 下次检测时自动判断（立即检测：causeway network detect）")
	default:
		exitUsage(usage)
	}
}

func printNetwork(status app.ServiceStatus) {
	line := "网络模式：" + status.NetworkMode.Label()
	if status.NetworkPinned {
		line += "（已固定）"
	}
	if status.RunningMode.Valid() && status.RunningMode != status.NetworkMode {
		line += " · 数据面当前按" + status.RunningMode.Label() + "运行"
	}
	fmt.Println(line)
	if status.Network.Detail != "" {
		fmt.Println("详情：" + status.Network.Detail)
	}
	if !status.Network.CheckedAt.IsZero() {
		fmt.Println("检测时间：" + status.Network.CheckedAt.Local().Format("2006-01-02 15:04:05"))
	}
}

func runConfig(svc *app.Service) {
	args, apply := takeFlag(os.Args[2:], "--apply")
	args, rev, ok := takeOption(args, "--rev")
	const usage = "causeway config get <section> | config set <section> <file|-> [--rev <revision>] [--apply]"
	if !ok || len(args) < 2 {
		exitUsage(usage)
	}
	switch {
	case args[0] == "get" && len(args) == 2 && !apply && rev == "":
		value, revision, err := svc.Section(args[1])
		exitOnError(err)
		data, err := json.MarshalIndent(value, "", "  ")
		exitOnError(err)
		fmt.Println(string(data))
		fmt.Fprintln(os.Stderr, "revision: "+revision)
	case args[0] == "set" && len(args) == 3:
		var data []byte
		var err error
		if args[2] == "-" {
			data, err = io.ReadAll(io.LimitReader(os.Stdin, maxConfigInput+1))
		} else {
			data, err = os.ReadFile(args[2])
		}
		exitOnError(err)
		if len(data) > maxConfigInput {
			exitOnError(fmt.Errorf("配置超过 %d 字节", maxConfigInput))
		}
		exitOnError(svc.SaveSection(args[1], data, rev))
		fmt.Println("已保存" + app.SectionLabel(args[1]))
		if apply {
			applyNow(svc)
		} else {
			fmt.Println(savedNotApplied)
		}
	default:
		exitUsage(usage)
	}
}

func runService(svc *app.Service) {
	args := os.Args[2:]
	const usage = "causeway service status|stop | service restart [causeway.service|causewayd.service]"
	switch {
	case len(args) == 1 && args[0] == "status":
		for _, state := range svc.Status().Services {
			fmt.Printf("%-18s %-10s %s\n", state.Name, state.Active, state.Enabled)
		}
	case len(args) == 1 && args[0] == "stop":
		exitOnError(svc.StopService())
		fmt.Println("数据面已停止")
	case len(args) >= 1 && len(args) <= 2 && args[0] == "restart":
		name := "causeway.service"
		if len(args) == 2 {
			name = args[1]
		}
		exitOnError(svc.RestartService(name))
		fmt.Println("已重启 " + name)
	default:
		exitUsage(usage)
	}
}

func printBriefStatus(status app.ServiceStatus) {
	fmt.Printf("Causeway %s (build %s) · %s\n", status.Version, status.Build, status.Platform)
	if status.NodeConfigured {
		fmt.Printf("节点：%s · %s %s:%d\n", status.Node.Name, status.Node.Protocol, status.Node.Server, status.Node.Port)
	} else {
		fmt.Println("节点：未配置")
	}
	fmt.Println("分流：" + status.Split.Mode.Label())
	printNetwork(status)
	services := make([]string, 0, len(status.Services))
	for _, state := range status.Services {
		services = append(services, state.Name+" "+state.Active)
	}
	fmt.Println("服务：" + strings.Join(services, " · "))
	if len(status.Pending) > 0 {
		labels := make([]string, 0, len(status.Pending))
		for _, section := range status.Pending {
			labels = append(labels, app.SectionLabel(section))
		}
		fmt.Println("待应用：" + strings.Join(labels, "、") + "（运行 causeway apply 后生效）")
	}
	if status.DeployWarning != "" {
		fmt.Println("警告：" + status.DeployWarning)
	}
	if status.LastError != "" {
		fmt.Println("错误：" + status.LastError)
	}
}
