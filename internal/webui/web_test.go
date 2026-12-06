package webui

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/robinhoo1973/causeway/internal/app"
	"github.com/robinhoo1973/causeway/internal/core"
)

type fakeBackend struct {
	app.Backend
	applied   int
	sections  map[string]json.RawMessage
	revisions map[string]string
	savedNode core.Node
}

func (f *fakeBackend) Status() app.ServiceStatus {
	status := app.ServiceStatus{Version: "test"}
	status.Normalize()
	return status
}

func (f *fakeBackend) SaveSection(section string, data json.RawMessage, rev string) error {
	if f.sections == nil {
		f.sections = map[string]json.RawMessage{}
		f.revisions = map[string]string{}
	}
	f.sections[section] = data
	f.revisions[section] = rev
	return nil
}

func (f *fakeBackend) SaveNode(node core.Node) (core.NodeView, error) {
	f.savedNode = node
	return node.View(), nil
}

func (f *fakeBackend) Apply() (app.ApplyResult, error) {
	f.applied++
	return app.ApplyResult{OK: true, Message: "applied"}, nil
}

const testToken = "0123456789abcdef0123456789abcdef"

func newTestServer(t *testing.T) (*fakeBackend, http.Handler) {
	t.Helper()
	backend := &fakeBackend{}
	addr := &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 8787}
	return backend, NewServer(backend, testToken, addr, false).Handler()
}

func request(method, target, body string, header map[string]string) *http.Request {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Host = "127.0.0.1:8787"
	for key, value := range header {
		req.Header.Set(key, value)
	}
	return req
}

func serve(handler http.Handler, req *http.Request) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	return recorder
}

func TestAPIRequiresToken(t *testing.T) {
	backend, handler := newTestServer(t)
	for name, token := range map[string]string{"missing": "", "wrong": strings.Repeat("0", len(testToken))} {
		header := map[string]string{"Content-Type": "application/json"}
		if token != "" {
			header[TokenHeader] = token
		}
		if got := serve(handler, request(http.MethodGet, "/api/status", "", header)).Code; got != http.StatusUnauthorized {
			t.Fatalf("%s token status: %d", name, got)
		}
		if got := serve(handler, request(http.MethodPost, "/api/apply", "{}", header)).Code; got != http.StatusUnauthorized {
			t.Fatalf("%s token apply: %d", name, got)
		}
	}
	if backend.applied != 0 {
		t.Fatal("apply ran without a valid token")
	}
	resp := serve(handler, request(http.MethodGet, "/api/status", "", map[string]string{TokenHeader: testToken}))
	if resp.Code != http.StatusOK || resp.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("status with token: %d %v", resp.Code, resp.Header())
	}
	var status app.ServiceStatus
	if err := json.Unmarshal(resp.Body.Bytes(), &status); err != nil || status.Version != "test" {
		t.Fatalf("status body %s: %v", resp.Body, err)
	}
}

func TestAPIRejectsForeignHostCrossOriginAndNonJSON(t *testing.T) {
	backend, handler := newTestServer(t)
	auth := map[string]string{TokenHeader: testToken, "Content-Type": "application/json"}

	rebound := request(http.MethodPost, "/api/apply", "{}", auth)
	rebound.Host = "attacker.example:8787"
	if got := serve(handler, rebound).Code; got != http.StatusForbidden {
		t.Fatalf("foreign host: %d", got)
	}
	cross := request(http.MethodPost, "/api/apply", "{}", auth)
	cross.Header.Set("Sec-Fetch-Site", "cross-site")
	if got := serve(handler, cross).Code; got != http.StatusForbidden {
		t.Fatalf("cross-site: %d", got)
	}
	plain := request(http.MethodPost, "/api/apply", "{}", map[string]string{TokenHeader: testToken, "Content-Type": "text/plain"})
	if got := serve(handler, plain).Code; got != http.StatusUnsupportedMediaType {
		t.Fatalf("text/plain: %d", got)
	}
	if got := serve(handler, request(http.MethodGet, "/api/apply", "", auth)).Code; got != http.StatusMethodNotAllowed {
		t.Fatalf("GET apply: %d", got)
	}
	big := request(http.MethodPost, "/api/node/import", `{"url":"`+strings.Repeat("a", maxRequestBody)+`"}`, auth)
	if resp := serve(handler, big); resp.Code != http.StatusBadRequest || !strings.Contains(resp.Body.String(), "超过") {
		t.Fatalf("oversized body: %d %s", resp.Code, resp.Body)
	}
	// The whole-section editor needs more than the 64 KiB endpoint default;
	// a 100 KiB split section must still be accepted.
	large := `{"section":"split","revision":"","data":{"policy":{"domains":{"proxy":["` +
		strings.Repeat("a", 100<<10) + `"]}}}}`
	if resp := serve(handler, request(http.MethodPost, "/api/config/section", large, auth)); resp.Code != http.StatusOK {
		t.Fatalf("large section body: %d %s", resp.Code, resp.Body)
	}
	if backend.applied != 0 {
		t.Fatal("rejected requests reached the backend")
	}

	localhost := request(http.MethodPost, "/api/apply", "{}", auth)
	localhost.Host = "localhost:8787"
	localhost.Header.Set("Sec-Fetch-Site", "same-origin")
	if got := serve(handler, localhost).Code; got != http.StatusOK || backend.applied != 1 {
		t.Fatalf("same-origin apply: %d applied=%d", got, backend.applied)
	}
}

func TestIndexIsPublicButNotFramable(t *testing.T) {
	_, handler := newTestServer(t)
	resp := serve(handler, request(http.MethodGet, "/", "", nil))
	if resp.Code != http.StatusOK {
		t.Fatalf("index: %d", resp.Code)
	}
	body := resp.Body.String()
	if !strings.Contains(body, "X-Causeway-Token") || strings.Contains(body, testToken) {
		t.Fatal("index must load the live script without embedding the token")
	}
	if resp.Header().Get("X-Frame-Options") != "DENY" || !strings.Contains(resp.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") {
		t.Fatalf("framing headers: %v", resp.Header())
	}
	if got := serve(handler, request(http.MethodGet, "/other", "", nil)).Code; got != http.StatusNotFound {
		t.Fatalf("unknown path: %d", got)
	}
}

func TestListenAddressPolicy(t *testing.T) {
	for _, addr := range []string{"127.0.0.1:8787", "[::1]:8787", "localhost:0"} {
		if err := checkListenAddr(addr, false); err != nil {
			t.Fatalf("%s: %v", addr, err)
		}
	}
	for _, addr := range []string{"0.0.0.0:8787", ":8787", "192.168.1.5:8787"} {
		if err := checkListenAddr(addr, false); err == nil {
			t.Fatalf("%s accepted without --insecure-listen", addr)
		}
		if err := checkListenAddr(addr, true); err != nil {
			t.Fatalf("%s with --insecure-listen: %v", addr, err)
		}
	}
	if err := checkListenAddr("127.0.0.1", false); err == nil {
		t.Fatal("address without port accepted")
	}
	got := launchURL(&net.TCPAddr{IP: net.IPv6loopback, Port: 9000}, "ab")
	if got != "http://[::1]:9000/#token=ab" {
		t.Fatalf("launch url = %s", got)
	}
}

func TestConfigSectionAndNodeSave(t *testing.T) {
	backend, handler := newTestServer(t)
	header := map[string]string{TokenHeader: testToken, "Content-Type": "application/json"}
	resp := serve(handler, request(http.MethodPost, "/api/config/section",
		`{"section":"dns","revision":"rev-1","data":{"enabled":true}}`, header))
	if resp.Code != http.StatusOK {
		t.Fatalf("save section: %d %s", resp.Code, resp.Body)
	}
	if string(backend.sections["dns"]) != `{"enabled":true}` || backend.revisions["dns"] != "rev-1" {
		t.Fatalf("section captured: %s rev %q", backend.sections["dns"], backend.revisions["dns"])
	}
	resp = serve(handler, request(http.MethodPost, "/api/node/save",
		`{"node":{"server":"example.net","port":443}}`, header))
	if resp.Code != http.StatusOK || backend.savedNode.Server != "example.net" {
		t.Fatalf("save node: %d %s", resp.Code, resp.Body)
	}
	resp = serve(handler, request(http.MethodPost, "/api/config/section", `{"section":"dns"}`, header))
	if resp.Code != http.StatusBadRequest {
		t.Fatalf("empty section should be rejected: %d", resp.Code)
	}
}
