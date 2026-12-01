package main

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/robinhoo1973/causeway/internal/app"
	"github.com/robinhoo1973/causeway/internal/gui"
	"github.com/robinhoo1973/causeway/internal/tui"
)

const version = "0.1.0"

func main() {
	if len(os.Args) < 2 {
		usage()
		return
	}
	svc := app.New()
	switch os.Args[1] {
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
	case "apply":
		result, err := svc.Apply()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println(result.Message)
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
	case "version", "--version", "-v":
		fmt.Println("causeway", version)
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
  causeway version`)
}
