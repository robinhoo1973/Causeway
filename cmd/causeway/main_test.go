package main

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
)

const mainArgsEnv = "CAUSEWAY_MAIN_TEST_ARGS"

func TestMain(m *testing.M) {
	if args, ok := os.LookupEnv(mainArgsEnv); ok {
		os.Args = append([]string{"causeway"}, strings.Fields(args)...)
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func runMain(t *testing.T, args string) (string, int) {
	t.Helper()
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), mainArgsEnv+"="+args, "CAUSEWAY_CONFIG_DIR="+t.TempDir())
	out, err := cmd.CombinedOutput()
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return string(out), exitErr.ExitCode()
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(out), 0
}

func TestRemovedAndUnknownCommandsAreUsageErrors(t *testing.T) {
	for _, command := range []string{"tui", "no-such-command"} {
		out, code := runMain(t, command)
		if code != 2 || !strings.Contains(out, "未知命令："+command) {
			t.Fatalf("causeway %s: exit %d, output %q", command, code, out)
		}
	}
	out, code := runMain(t, "help")
	if code != 0 || !strings.Contains(out, "causeway gui") || strings.Contains(out, "tui") {
		t.Fatalf("causeway help: exit %d, output %q", code, out)
	}
}
