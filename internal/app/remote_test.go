package app

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robinhoo1973/causeway/internal/core"
)

type pipeHelper struct {
	remote *Remote
	respW  *io.PipeWriter
	served chan error
}

func startPipeHelper(t *testing.T, handle helperHandler) *pipeHelper {
	t.Helper()
	reqR, reqW := io.Pipe()
	respR, respW := io.Pipe()
	h := &pipeHelper{respW: respW, served: make(chan error, 1)}
	go func() {
		err := serveHelper(handle, reqR, respW)
		_ = respW.Close()
		h.served <- err
	}()
	h.remote = newRemoteConn(reqW, respR, nil)
	t.Cleanup(func() { _ = h.remote.Close() })
	return h
}

func TestRemoteStatusNotBlockedBySlowRequest(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	h := startPipeHelper(t, func(request helperRequest) (any, error) {
		switch request.Method {
		case "sources.refresh":
			close(started)
			<-release
			return "done", nil
		case "status":
			return ServiceStatus{Version: "fake"}, nil
		case "apply":
			return ApplyResult{OK: true, Message: "applied"}, nil
		}
		return nil, fmt.Errorf("unexpected %s", request.Method)
	})
	refreshed := make(chan error, 1)
	go func() {
		_, err := h.remote.RefreshSources()
		refreshed <- err
	}()
	<-started

	quick := make(chan ServiceStatus, 1)
	go func() { quick <- h.remote.Status() }()
	select {
	case status := <-quick:
		if status.Version != "fake" || status.BackendError != "" {
			t.Fatalf("status = %+v", status)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("status blocked behind sources.refresh")
	}
	if result, err := h.remote.Apply(); err != nil || result.Message != "applied" {
		t.Fatalf("apply behind refresh = %+v, %v", result, err)
	}
	close(release)
	if err := <-refreshed; err != nil {
		t.Fatal(err)
	}
}

func TestHelperRunsStateChangesOneAtATime(t *testing.T) {
	var inFlight, maxInFlight atomic.Int32
	var mu sync.Mutex
	var order []string
	h := startPipeHelper(t, func(request helperRequest) (any, error) {
		n := inFlight.Add(1)
		defer inFlight.Add(-1)
		for {
			old := maxInFlight.Load()
			if n <= old || maxInFlight.CompareAndSwap(old, n) {
				break
			}
		}
		time.Sleep(5 * time.Millisecond)
		mu.Lock()
		order = append(order, request.Method)
		mu.Unlock()
		return nil, nil
	})
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			var err error
			if i%2 == 0 {
				err = h.remote.SaveSplit(core.DefaultSplitConfig())
			} else {
				_, err = h.remote.Apply()
			}
			if err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	if got := maxInFlight.Load(); got != 1 {
		t.Fatalf("ordered methods overlapped: max in flight %d", got)
	}
	if len(order) != 12 {
		t.Fatalf("handled %d requests", len(order))
	}

	// The order on the wire is the order of execution.
	reqR, reqW := io.Pipe()
	respR, respW := io.Pipe()
	var seen []string
	go func() {
		_ = serveHelper(func(request helperRequest) (any, error) {
			seen = append(seen, request.Method)
			return nil, nil
		}, reqR, respW)
		_ = respW.Close()
	}()
	go func() {
		_, _ = io.WriteString(reqW, `{"id":1,"method":"node.save"}`+"\n"+`{"id":2,"method":"apply"}`+"\n"+`{"id":3,"method":"service.restart"}`+"\n")
		_ = reqW.Close()
	}()
	_, _ = io.ReadAll(respR)
	if strings.Join(seen, ",") != "node.save,apply,service.restart" {
		t.Fatalf("execution order = %v", seen)
	}
}

func TestRemoteTimeoutAndPanicAreErrors(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	h := startPipeHelper(t, func(request helperRequest) (any, error) {
		switch request.Method {
		case "logs":
			<-release
			return "late", nil
		case "dns.leak":
			panic("boom")
		}
		return ServiceStatus{Version: "fake"}, nil
	})
	err := h.remote.callTimeout("logs", nil, nil, 50*time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "没有响应") {
		t.Fatalf("timeout err = %v", err)
	}
	if _, err := h.remote.DNSLeakTest(); err == nil || !strings.Contains(err.Error(), "后端内部错误") {
		t.Fatalf("panic err = %v", err)
	}
	if status := h.remote.Status(); status.Version != "fake" {
		t.Fatalf("helper unusable after panic: %+v", status)
	}
}

func TestRemoteFailsFastAfterHelperExit(t *testing.T) {
	started := make(chan struct{})
	h := startPipeHelper(t, func(request helperRequest) (any, error) {
		if request.Method == "logs" {
			close(started)
			select {}
		}
		return nil, nil
	})
	_, _ = h.remote.stderr.Write([]byte("sudo: 3 incorrect password attempts\n"))
	pending := make(chan error, 1)
	go func() {
		_, err := h.remote.Logs(10)
		pending <- err
	}()
	<-started
	_ = h.respW.CloseWithError(errors.New("helper exited"))
	select {
	case err := <-pending:
		if err == nil || !strings.Contains(err.Error(), "incorrect password") {
			t.Fatalf("pending err = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("pending call not failed after helper exit")
	}
	begin := time.Now()
	status := h.remote.Status()
	if status.BackendError == "" || status.Nodes == nil || status.NetworkMode == "" {
		t.Fatalf("status after exit = %+v", status)
	}
	if err := h.remote.SaveSplit(core.DefaultSplitConfig()); err == nil {
		t.Fatal("call after exit succeeded")
	}
	if elapsed := time.Since(begin); elapsed > time.Second {
		t.Fatalf("calls after exit took %s", elapsed)
	}
	if nodes := h.remote.Nodes(); nodes != nil {
		t.Fatalf("nodes after exit = %v", nodes)
	}
}

func TestTailBufferKeepsLastBytes(t *testing.T) {
	buffer := &tailBuffer{max: 8}
	_, _ = buffer.Write([]byte("0123456789"))
	_, _ = buffer.Write([]byte("ab"))
	if got := buffer.String(); got != "456789ab" {
		t.Fatalf("tail = %q", got)
	}
}

// TestFakeHelperProcess is the helper side of TestRemoteProcessLifecycle; it
// does nothing unless started by that test.
func TestFakeHelperProcess(t *testing.T) {
	mode := os.Getenv("CAUSEWAY_FAKE_HELPER")
	if mode == "" {
		return
	}
	handle := func(request helperRequest) (any, error) {
		if request.Method == "status" {
			return ServiceStatus{Version: "fake-" + mode}, nil
		}
		if mode == "die" {
			fmt.Fprintln(os.Stderr, "helper crashed: simulated")
			os.Exit(3)
		}
		return nil, nil
	}
	if mode == "hang" {
		// Answer the handshake, then ignore stdin EOF like a stuck helper.
		go func() { _ = serveHelper(handle, os.Stdin, os.Stdout) }()
		select {}
	}
	_ = serveHelper(handle, os.Stdin, os.Stdout)
	os.Exit(0)
}

func TestRemoteProcessLifecycle(t *testing.T) {
	if testing.Short() {
		t.Skip("spawns helper processes")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("CAUSEWAY_HELPER_CMD", exe+" -test.run=^TestFakeHelperProcess$")
	for _, mode := range []string{"ok", "hang", "die"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("CAUSEWAY_FAKE_HELPER", mode)
			remote, err := NewRemote()
			if err != nil {
				t.Fatal(err)
			}
			if status := remote.Status(); status.Version != "fake-"+mode {
				t.Fatalf("status = %+v", status)
			}
			if mode == "die" {
				err := remote.SaveSplit(core.DefaultSplitConfig())
				if err == nil || !strings.Contains(err.Error(), "simulated") {
					t.Fatalf("crash err = %v", err)
				}
			}
			begin := time.Now()
			_ = remote.Close()
			if elapsed := time.Since(begin); elapsed > 6*time.Second {
				t.Fatalf("close took %s", elapsed)
			}
			select {
			case <-remote.exited:
			default:
				t.Fatal("helper process still running after Close")
			}
		})
	}
}

func TestHelperErrorsKeepCodeAndField(t *testing.T) {
	h := startPipeHelper(t, func(request helperRequest) (any, error) {
		switch request.Method {
		case "section.save":
			return nil, &Error{Code: CodeConflict, Field: "split", Message: "stale"}
		case "node.delete":
			return nil, errors.New("plain failure")
		}
		return nil, nil
	})
	err := h.remote.SaveSection("split", []byte(`{}`), "rev")
	var typed *Error
	if !errors.As(err, &typed) || typed.Code != CodeConflict || typed.Field != "split" || typed.Message != "stale" {
		t.Fatalf("section.save error = %#v", err)
	}
	if err := h.remote.DeleteNode("x"); ErrorCode(err) != CodeInternal || err.Error() != "plain failure" {
		t.Fatalf("node.delete error = %v (%s)", err, ErrorCode(err))
	}
}

func TestHelperSkipsOversizedRequestLine(t *testing.T) {
	reqR, reqW := io.Pipe()
	respR, respW := io.Pipe()
	served := make(chan error, 1)
	go func() {
		served <- serveHelper(func(request helperRequest) (any, error) { return request.Method, nil }, reqR, respW)
		_ = respW.Close()
	}()
	go func() {
		_, _ = reqW.Write([]byte(`{"id":1,"method":"status","params":"` + strings.Repeat("x", helperMaxLine) + "\"}\n"))
		_, _ = reqW.Write([]byte(`{"id":2,"method":"status"}` + "\n"))
		_ = reqW.Close()
	}()
	data, err := io.ReadAll(respR)
	if err != nil {
		t.Fatal(err)
	}
	if err := <-served; err != nil {
		t.Fatalf("helper ended with %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], `"code":"invalid"`) || !strings.Contains(lines[1], `"id":2,"ok":true`) {
		t.Fatalf("responses = %q", lines)
	}
}
