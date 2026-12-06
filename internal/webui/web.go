package webui

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"log"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/robinhoo1973/causeway/internal/app"
	"github.com/robinhoo1973/causeway/internal/core"
)

//go:embed index.html
var indexHTML []byte

// TokenHeader carries the per-launch access token on every API request.
// A custom header cannot be sent cross-origin without a CORS preflight,
// which this server never answers.
const TokenHeader = "X-Causeway-Token"

const (
	maxRequestBody        = 64 << 10
	maxSectionRequestBody = 4 << 20
)

type Options struct {
	Addr string
	// AllowRemote permits binding a non-loopback address. The API changes
	// system networking, so this needs an explicit --insecure-listen.
	AllowRemote bool
	OpenBrowser bool
}

type Server struct {
	svc   app.Backend
	token string
	// hosts is the Host header allowlist for loopback binds; nil allows
	// any host (only with AllowRemote).
	hosts map[string]bool
	index []byte
}

func Run(opts Options) error {
	if opts.Addr == "" {
		opts.Addr = "127.0.0.1:8787"
	}
	if err := checkListenAddr(opts.Addr, opts.AllowRemote); err != nil {
		return err
	}
	token, err := newToken()
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp", opts.Addr)
	if err != nil {
		return err
	}
	defer listener.Close()
	backend, err := app.NewBackend()
	if err != nil {
		return err
	}
	defer backend.Close()
	addr := listener.Addr().(*net.TCPAddr)
	server := NewServer(backend, token, addr, opts.AllowRemote)
	httpServer := &http.Server{
		Handler:           server.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    64 << 10,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutdown)
	}()

	url := launchURL(addr, token)
	fmt.Printf("Causeway Web UI: %s\n", url)
	fmt.Println("该链接含本次启动的访问令牌，请勿分享；按 Ctrl+C 停止。")
	if opts.AllowRemote && !addr.IP.IsLoopback() {
		fmt.Fprintln(os.Stderr, "警告：Web 控制台监听在非本机地址，令牌以明文 HTTP 传输，仅可在可信网络中使用。")
	}
	if opts.OpenBrowser {
		cleanup := openBrowserSecure(url)
		defer cleanup()
	}
	if err := httpServer.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func checkListenAddr(addr string, allowRemote bool) error {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("监听地址无效 %q: %w", addr, err)
	}
	if _, err := strconv.ParseUint(port, 10, 16); err != nil {
		return fmt.Errorf("监听端口无效 %q", port)
	}
	if allowRemote || isLoopbackHost(host) {
		return nil
	}
	return fmt.Errorf("拒绝在非本机地址 %q 上提供 Web 控制台：它可以修改本机网络配置。如确需远程访问，请在可信网络中加 --insecure-listen", addr)
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.IsLoopback()
}

func newToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func launchURL(addr *net.TCPAddr, token string) string {
	host := addr.IP.String()
	if addr.IP.IsUnspecified() {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, strconv.Itoa(addr.Port)) + "/#token=" + token
}

func NewServer(backend app.Backend, token string, addr *net.TCPAddr, allowRemote bool) *Server {
	server := &Server{svc: backend, token: token}
	if !allowRemote || addr.IP.IsLoopback() {
		port := strconv.Itoa(addr.Port)
		server.hosts = map[string]bool{
			net.JoinHostPort(addr.IP.String(), port): true,
			net.JoinHostPort("localhost", port):      true,
		}
	}
	page := string(indexHTML)
	if idx := strings.LastIndex(page, "</body>"); idx >= 0 {
		page = page[:idx] + liveScript + page[idx:]
	}
	server.index = []byte(page)
	return server
}

func (s *Server) Handler() http.Handler {
	api := http.NewServeMux()
	api.HandleFunc("GET /api/status", s.status)
	api.HandleFunc("POST /api/node/import", s.importNode)
	api.HandleFunc("POST /api/node/save", s.saveNode)
	api.HandleFunc("POST /api/config/section", s.saveSection)
	api.HandleFunc("POST /api/node/test", s.testNode)
	api.HandleFunc("POST /api/nodes/activate", s.activateNode)
	api.HandleFunc("POST /api/lan/save", s.saveLAN)
	api.HandleFunc("POST /api/apply", s.apply)
	api.HandleFunc("POST /api/sources/update", s.updateSources)
	api.HandleFunc("POST /api/network/detect", s.detectNetwork)
	api.HandleFunc("POST /api/dns/leak", s.dnsLeak)
	api.HandleFunc("POST /api/upstream/probe", s.probeUpstream)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.serveIndex)
	mux.HandleFunc("GET /index.html", s.serveIndex)
	mux.Handle("/api/", s.guardAPI(api))
	return s.guardHost(http.NewCrossOriginProtection().Handler(mux))
}

// guardHost rejects requests whose Host is not this listener, which stops
// DNS-rebinding pages from reaching the server under their own origin.
func (s *Server) guardHost(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.hosts != nil && !s.hosts[strings.ToLower(r.Host)] {
			writeError(w, http.StatusForbidden, fmt.Errorf("不接受的 Host: %q", r.Host))
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) guardAPI(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get(TokenHeader)), []byte(s.token)) != 1 {
			writeError(w, http.StatusUnauthorized, errors.New("缺少或错误的访问令牌：请使用 causeway web 启动时打印的链接重新打开"))
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if err != nil || mediaType != "application/json" {
				writeError(w, http.StatusUnsupportedMediaType, errors.New("请求必须是 application/json"))
				return
			}
		}
		limit := int64(maxRequestBody)
		// The section editor sends a whole config section, including complete
		// user-policy domain/IP lists, so it needs a larger cap.
		if r.URL.Path == "/api/config/section" {
			limit = maxSectionRequestBody
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		next.ServeHTTP(w, r)
	})
}

func (s *Server) serveIndex(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
	_, _ = w.Write(s.index)
}

func decodeJSON(r *http.Request, value any) error {
	decoder := json.NewDecoder(r.Body)
	if err := decoder.Decode(value); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return fmt.Errorf("请求体超过允许的最大字节数")
		}
		return fmt.Errorf("请求体不是有效 JSON: %w", err)
	}
	if decoder.More() {
		return errors.New("请求体只能包含一个 JSON 对象")
	}
	return nil
}

func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.svc.Status())
}

func (s *Server) importNode(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		URL string `json:"url"`
	}
	if err := decodeJSON(r, &payload); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	view, err := s.svc.ImportNode(payload.URL)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "node": view})
}

func (s *Server) activateNode(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		Name string `json:"name"`
	}
	if err := decodeJSON(r, &payload); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	view, err := s.svc.ActivateNode(payload.Name)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "node": view})
}

func (s *Server) saveNode(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		Node core.Node `json:"node"`
	}
	if err := decodeJSON(r, &payload); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	view, err := s.svc.SaveNode(payload.Node)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "node": view})
}

func (s *Server) saveSection(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		Section  string          `json:"section"`
		Revision string          `json:"revision"`
		Data     json.RawMessage `json:"data"`
	}
	if err := decodeJSON(r, &payload); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	data := strings.TrimSpace(string(payload.Data))
	if payload.Section == "" || data == "" || data[0] != '{' {
		writeError(w, http.StatusBadRequest, errors.New("section 和 data 不能为空"))
		return
	}
	if err := s.svc.SaveSection(payload.Section, payload.Data, payload.Revision); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	status := s.svc.Status()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "revisions": status.Revisions})
}

func (s *Server) saveLAN(w http.ResponseWriter, r *http.Request) {
	var cfg core.LANGatewayConfig
	if err := decodeJSON(r, &cfg); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.svc.SaveLANGateway(cfg); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "lan_gateway": s.svc.Status().LANGateway})
}

func (s *Server) testNode(w http.ResponseWriter, r *http.Request) {
	result, err := s.svc.TestNode()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) apply(w http.ResponseWriter, r *http.Request) {
	result, err := s.svc.Apply()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error(), "result": result})
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) updateSources(w http.ResponseWriter, r *http.Request) {
	message, err := s.svc.RefreshSources()
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "message": message, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": message})
}

func (s *Server) detectNetwork(w http.ResponseWriter, r *http.Request) {
	state, err := s.svc.ReconcileNetwork()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, state)
}

func (s *Server) dnsLeak(w http.ResponseWriter, r *http.Request) {
	result, err := s.svc.DNSLeakTest()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) probeUpstream(w http.ResponseWriter, r *http.Request) {
	result, err := s.svc.ProbeUpstream()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]any{"ok": false, "error": err.Error()})
}

// openBrowserSecure opens the launch URL through a private redirect file so
// the token never appears in a process command line that other local users
// can read (the approach Jupyter uses). The returned func removes the file.
func openBrowserSecure(url string) func() {
	dir, err := os.MkdirTemp("", "causeway-web-")
	if err != nil {
		log.Printf("open browser: %v", err)
		return func() {}
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	escaped := html.EscapeString(url)
	page := "<!doctype html><meta charset=\"utf-8\"><meta http-equiv=\"refresh\" content=\"0;url=" + escaped + "\"><title>Causeway</title><a href=\"" + escaped + "\">打开 Causeway Web 控制台</a>\n"
	file := filepath.Join(dir, "open.html")
	if err := os.WriteFile(file, []byte(page), 0o600); err != nil {
		log.Printf("open browser: %v", err)
		cleanup()
		return func() {}
	}
	openBrowser(file)
	return cleanup
}

func openBrowser(target string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", target)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", target)
	default:
		cmd = exec.Command("xdg-open", target)
	}
	if err := cmd.Start(); err != nil {
		log.Printf("open browser: %v", err)
		return
	}
	go func() { _ = cmd.Wait() }()
}

// liveScript turns the static prototype into a partially live console.
// Wired actions are handled in the capture phase and stop the prototype's
// demo listeners; every other action stays visibly marked as a demo.
const liveScript = `<style>
.live-banner{position:relative;z-index:90;padding:10px 24px;font-size:12.5px;line-height:1.5;border-bottom:1px solid #6b3a3a;background:#2a1414;color:#ffd7d7;white-space:pre-line}
.live-banner.warn{border-color:#6b5a2a;background:#2a2414;color:#f5e3b5}
.live-banner[hidden]{display:none}
.toast-item{white-space:pre-line;max-width:min(520px,calc(100vw - 48px))}
.toast-item.error{border-color:#6b3a3a;background:#2a1414;color:#ffd7d7}
[data-live-demo]{opacity:.55;border-style:dashed !important}
[data-busy="1"]{cursor:progress}
</style>
<script>
(function(){
  'use strict';
  var TOKEN_KEY = 'causeway-web-token';
  var UNAUTH = '未授权：请使用 causeway web 启动时终端打印的链接打开（链接含本次启动的访问令牌）。';
  var token = '';
  var match = /(?:^#|&)token=([0-9a-f]{16,})/i.exec(location.hash);
  if (match) {
    token = match[1];
    try { sessionStorage.setItem(TOKEN_KEY, token); } catch (e) {}
    history.replaceState(null, '', location.pathname + location.search);
  } else {
    try { token = sessionStorage.getItem(TOKEN_KEY) || ''; } catch (e) {}
  }
  var authFailed = false;
  var STATUS = null;
  var a11yObserver = null;

  var toastHost = document.getElementById('toast');
  function notify(message, kind){
    if (!toastHost) return;
    var item = document.createElement('div');
    item.className = 'toast-item' + (kind === 'error' ? ' error' : '');
    item.setAttribute('role', kind === 'error' ? 'alert' : 'status');
    item.textContent = message;
    toastHost.appendChild(item);
    setTimeout(function(){
      item.style.transition = 'opacity .2s ease';
      item.style.opacity = '0';
      setTimeout(function(){ item.remove(); }, 220);
    }, kind === 'error' ? 9000 : 4500);
  }

  var banner = document.createElement('div');
  banner.className = 'live-banner';
  banner.setAttribute('role', 'alert');
  banner.hidden = true;
  document.body.insertBefore(banner, document.body.firstChild);
  function setBanner(text, warn){
    banner.hidden = !text;
    banner.textContent = text || '';
    banner.classList.toggle('warn', !!warn);
  }

  async function api(path, body){
    var options = {method: body === undefined ? 'GET' : 'POST', headers: {'X-Causeway-Token': token}, cache: 'no-store', credentials: 'same-origin'};
    if (body !== undefined) {
      options.headers['Content-Type'] = 'application/json';
      options.body = JSON.stringify(body);
    }
    var response = await fetch(path, options);
    var data = await response.json().catch(function(){ return {}; });
    if (response.status === 401) {
      handleUnauthorized();
    }
    if (!response.ok) {
      var err = new Error(data.error || data.message || response.statusText || ('HTTP ' + response.status));
      err.data = data;
      throw err;
    }
    return data;
  }

  function el(selector, root){ return (root || document).querySelector(selector); }
  function setText(node, value){ if (node) node.textContent = value; }
  function setKV(root, label, value){
    if (!root) return;
    root.querySelectorAll('.kv .k').forEach(function(key){
      if (key.textContent.trim() === label && key.nextElementSibling) key.nextElementSibling.textContent = value;
    });
  }
  function setState(node, ok, text){
    if (!node) return;
    node.textContent = '';
    var dot = document.createElement('span');
    dot.className = 'status-dot ' + (ok ? 'ok' : 'warn');
    node.appendChild(dot);
    node.appendChild(document.createTextNode(text));
  }
  function setPill(node, ok, text){
    if (!node) return;
    node.className = 'pill ' + (ok ? 'ok' : 'warn');
    node.textContent = text;
  }
  var MODE_NAMES = {office:'公司', home:'家庭', hotel:'酒店', unknown:'未知'};
  function count(map, key){ return ((map && map[key]) || []).length; }
  function upstreamActive(s){ return !!s.upstream_in_use; }

  var rendered = false;
  function markOffline(title){
    var overview = el('[data-panel-content="overview"] .panel-head');
    setText(el('h1', overview), title);
    setText(el('p', overview), rendered ? '下方是最近一次读取到的状态，可能已经过期。' : '下方内容是静态样例，不代表本机状态。');
    setState(el('.health .state'), false, title);
    setText(el('.demo-note'), rendered ? 'LIVE 已中断 · 状态可能过期' : '未连接 · 页面为静态样例');
    var bar = el('.statusbar > span');
    if (bar) bar.innerHTML = '<b>causeway 后端</b> 未连接';
  }

  function render(s){
    rendered = true;
    STATUS = s;
    if (s.backend_error) setBanner('特权后端不可用：' + s.backend_error + '\n请重新运行 causeway web 并完成管理员授权。');
    else if (s.last_error) setBanner('配置文件不可读，已拒绝写入与应用：' + s.last_error + '\n请修复配置文件或从备份恢复后刷新。');
    else setBanner('');

    var services = s.services || [];
    var running = services.length > 0 && services.every(function(item){ return item.ok; });
    var node = s.node || {};
    var metrics = document.querySelectorAll('.metric');
    if (metrics[0]) {
      setPill(el('.metric-top .pill', metrics[0]), running, running ? '运行中' : '未运行');
      setText(el('.metric-value', metrics[0]), ':2080');
    }
    var d = (s.split && s.split.policy && s.split.policy.domains) || {};
    var ip = (s.split && s.split.policy && s.split.policy.ips) || {};
    var proxyCount = count(d, 'proxy') + count(ip, 'proxy');
    var directCount = count(d, 'direct') + count(ip, 'direct');
    var blockCount = count(d, 'block') + count(ip, 'block');
    if (metrics[1]) {
      setPill(el('.metric-top .pill', metrics[1]), true, '已保存');
      setText(el('.metric-value', metrics[1]), String(proxyCount + directCount + blockCount));
      setText(el('.metric-sub', metrics[1]), proxyCount + ' 代理 · ' + directCount + ' 直连 · ' + blockCount + ' 拦截');
    }
    if (metrics[2]) {
      var mode = s.network_mode || 'unknown';
      setPill(el('.metric-top .pill', metrics[2]), mode !== 'unknown', MODE_NAMES[mode] || '未知');
      setText(el('.metric-value', metrics[2]), MODE_NAMES[mode] || mode);
      setText(el('.metric-sub', metrics[2]), '点击「重新探测」更新');
    }
    if (metrics[3]) {
      setText(el('.metric-top span', metrics[3]), '引擎');
      setPill(el('.metric-top .pill', metrics[3]), !!s.engine, s.engine || '未知');
      setText(el('.metric-value', metrics[3]), (s.engine_version || '—').replace(/^sing-box version /, ''));
      setText(el('.metric-sub', metrics[3]), s.platform || '');
    }

    var health = el('.health .state');
    if (s.backend_error) setState(health, false, '后端不可用');
    else if (s.last_error) setState(health, false, '配置文件损坏');
    else if (!s.node_configured) setState(health, false, '等待配置节点');
    else setState(health, running, running ? '服务运行中' : '服务未运行');
    setText(el('.health .time'), '状态刷新于 ' + new Date().toLocaleTimeString());

    var protocol = (node.protocol || '').toUpperCase();
    var route = el('.health') && el('.health').parentElement;
    if (route) {
      setText(el('h2', route), (upstreamActive(s) ? '上游代理 → ' : '直连 → ') + (protocol ? protocol + ' 分流' : '节点未配置'));
      setText(el('p', route), '显示的是已保存的配置；通路图为示意，实际连通性请用「测试代理」与「运行测试」验证。');
    }
    var hops = document.querySelectorAll('.route-map .route-node');
    if (hops[2]) setText(el('.rn-sub', hops[2]), upstreamActive(s) ? s.upstream.host + ':' + s.upstream.port : '未使用（直连）');
    if (hops[3]) {
      var top = el('.rn-top', hops[3]);
      if (top && top.lastChild) top.lastChild.textContent = protocol ? protocol + ' 节点' : '节点';
      setText(el('.rn-sub', hops[3]), node.server ? node.server + ':' + node.port : '尚未配置');
      setText(el('.rn-tag', hops[3]), (node.transport && node.transport.type) || 'tcp');
    }

    var nodeCard = el('[data-panel-content="overview"] [data-action="test-node"]');
    nodeCard = nodeCard && nodeCard.closest('.card');
    setKV(nodeCard, '服务器', node.server || '尚未配置');
    setKV(nodeCard, '端口 / 传输', node.server ? node.port + ' · ' + ((node.transport && node.transport.type) || 'tcp') + (node.transport && node.transport.path ? ' ' + node.transport.path : '') : '—');
    setKV(nodeCard, 'TLS / SNI', (node.tls && node.tls.server_name) || '自动');
    setKV(nodeCard, '指纹', (node.tls && node.tls.fingerprint) || '默认');
    setKV(nodeCard, '密码', s.node_configured ? '已保存（不回显）' : '—');
    setKV(nodeCard, '上游', upstreamActive(s) ? s.upstream.type + ' · ' + s.upstream.host + ':' + s.upstream.port : '直连');
    setText(el('.card-head .sub', nodeCard), '已保存的活动节点');

    var overview = el('[data-panel-content="overview"] .panel-head');
    var headline = s.backend_error ? '特权后端不可用' : s.last_error ? '配置文件损坏，已停止写入' : !s.node_configured ? '尚未配置节点' : running ? '数据面运行中' : '数据面未运行';
    setText(el('h1', overview), headline);
    setText(el('p', overview), running ? '状态来自本机 causeway；连通性以「测试节点」「测试代理」「运行测试」的结果为准。' : '保存的配置需要「应用变更」并启动服务后才会生效。');
    setText(el('[data-panel-content="node"] .panel-head p'), '链接与密码只发送给本机特权后端，界面不回显密码；导入时做格式与引擎构建检查，不建立真实连接。');

    var daemon = el('.daemon-card');
    if (daemon) {
      setState(el('.row', daemon), running, running ? 'causeway 服务运行中' : 'causeway 服务未运行');
      setText(el('.sub', daemon), (s.platform || '') + (s.version ? ' · v' + s.version : ''));
    }

    var policy = el('[data-panel-content="overview"] .rule-row');
    policy = policy && policy.parentElement;
    if (policy) {
      var total = proxyCount + directCount + blockCount;
      [proxyCount, directCount, blockCount].forEach(function(n, i){
        var row = policy.querySelectorAll('.rule-row')[i];
        if (!row) return;
        setText(el('.n', row), String(n));
        var fill = el('.fill', row);
        if (fill) fill.style.width = (total ? Math.round(n * 100 / total) : 0) + '%';
      });
      setText(el('.rule-total span', policy), '已保存的用户规则 · 应用后生效');
      setText(el('.rule-total b', policy), String(total));
      var policyHead = policy.parentElement && policy.parentElement.querySelector('.card-head .sub');
      setText(policyHead, ({smart:'智能分流', overseas:'代理境外', travel:'海外旅行', global:'全局代理', direct:'流量直连'})[s.split && s.split.mode] || '');
    }
    document.querySelectorAll('.nav-item[data-panel="rules"] .badge-count, [data-rule-tab="policy"] .count-badge').forEach(function(badge){ badge.textContent = String(proxyCount + directCount + blockCount); });

    var sampleCards = {'自动网络识别': true, '最近操作': true, '连接测试': true};
    document.querySelectorAll('.card-head h2').forEach(function(h){
      if (!sampleCards[h.textContent.trim()]) return;
      var head = h.parentElement;
      var sub = el('.sub', head) || el('.right .faint', head);
      if (!sub) {
        sub = document.createElement('span');
        sub.className = 'sub';
        head.insertBefore(sub, h.nextSibling);
      }
      setText(sub, '样例数据 · Web 未接入');
    });
    var bar = document.querySelectorAll('.statusbar > span');
    if (bar.length >= 3) {
      bar[0].innerHTML = '<b>causeway 后端</b> ' + (s.backend_error ? '不可用' : '已连接');
      bar[1].innerHTML = '配置 <b>' + (s.last_error ? '不可读' : '正常') + '</b>';
      bar[2].innerHTML = '数据 <b>LIVE（部分）</b>';
    }
    setText(el('.statusbar .right span'), 'sing-box ' + (s.engine_version || '—').replace(/^sing-box version /, ''));
    setText(el('#gui-foot > span'), 'LIVE（部分接入）：总览状态、指标、节点详情、已保存节点和按钮执行结果来自本机 causeway；其他卡片为样例数据，虚线按钮仅演示。');

    var note = el('.demo-note');
    var version = s.version ? ('v' + s.version + (s.build ? ' · build ' + s.build : '')) : '';
    setText(note, 'LIVE（部分接入）· 虚线按钮仅演示' + (version ? ' · ' + version : ''));
    renderNodes(s);
    hydrateForms(s);
    renderSources(s.sources);
    enhanceA11y();
  }

  function renderNodes(s){
    var section = el('[data-panel-content="node"] .split-main > div');
    if (!section) return;
    var card = document.getElementById('live-node-library');
    if (!card) {
      card = document.createElement('div');
      card.className = 'card';
      card.id = 'live-node-library';
      card.innerHTML = '<div class="card-head"><h2>已保存节点</h2><span class="sub">切换后需应用才生效</span></div><div class="card-body"><div class="field"><label for="live-node-select">节点</label><select class="select" id="live-node-select"></select></div><div class="actions"><button type="button" class="btn primary" data-live-node="apply">切换并应用</button><button type="button" class="btn ghost" data-live-node="switch">仅切换</button></div></div>';
      section.insertBefore(card, section.firstChild);
      card.querySelector('[data-live-node="switch"]').addEventListener('click', function(event){ run(event.currentTarget, function(){ return activateNode(false); }); });
      card.querySelector('[data-live-node="apply"]').addEventListener('click', function(event){ run(event.currentTarget, function(){ return activateNode(true); }); });
    }
    var select = card.querySelector('#live-node-select');
    if (document.activeElement === select) return;
    var nodes = s.nodes || [];
    select.textContent = '';
    nodes.forEach(function(item){
      var option = document.createElement('option');
      option.value = item.name;
      option.textContent = (item.active ? '● ' : '') + (item.name || (item.server + ':' + item.port)) + ' · ' + item.protocol + ' · ' + item.server + ':' + item.port;
      option.selected = !!item.active;
      select.appendChild(option);
    });
    select.disabled = nodes.length === 0;
  }

  async function activateNode(apply){
    var select = document.getElementById('live-node-select');
    if (!select || !select.value) throw new Error('没有已保存的节点');
    if (apply && !confirm(APPLY_CONFIRM)) return;
    await api('/api/nodes/activate', {name: select.value});
    if (!apply) { notify('已切换到「' + select.value + '」，点击「应用变更」后生效'); return; }
    var result = await api('/api/apply', {});
    notify(result.message || '已切换并应用');
  }

  var APPLY_CONFIRM = '应用会先做引擎预检；通过后替换运行配置并重启数据面，网络会短暂中断。继续？';
  function leakIcon(status){ return status === 'fail' ? '✗' : (status === 'pass' ? '✓' : '？'); }

  function clone(value){ return JSON.parse(JSON.stringify(value || {})); }
  function parseList(text){
    var seen = new Set();
    return String(text || '').split(/[\n,]+/).map(function(item){ return item.trim(); }).filter(function(item){
      if (!item || seen.has(item)) return false;
      seen.add(item);
      return true;
    });
  }
  function plainLabel(value){
    return String(value || '').trim().replace(/（.*$/, '').replace(/\(.*$/, '');
  }
  function fieldControl(root, label){
    if (!root) return null;
    var fields = root.querySelectorAll('.field');
    var want = plainLabel(label);
    for (var i = 0; i < fields.length; i++) {
      var text = fields[i].querySelector('label');
      if (!text) continue;
      if (plainLabel(text.textContent) === want) return fields[i].querySelector('input,select,textarea');
    }
    return null;
  }
  function fieldValue(root, label){
    var control = fieldControl(root, label);
    return control ? control.value.trim() : '';
  }
  function fieldSelect(root, label){ return fieldValue(root, label); }
  function dnsTypeLabel(type){
    if (type === 'https') return 'DoH';
    if (type === 'tls') return 'DoT';
    return 'UDP';
  }
  function setSelectValue(control, value, label){
    if (!control || value === undefined || value === null || value === '') return;
    var found = false;
    for (var i = 0; i < control.options.length; i++) {
      if (control.options[i].value === String(value)) { found = true; break; }
    }
    if (!found) {
      var option = document.createElement('option');
      option.value = String(value);
      option.textContent = label || String(value);
      control.appendChild(option);
    }
    control.value = String(value);
  }
  function setValue(id, value){
    var control = document.getElementById(id);
    if (control) control.value = value == null ? '' : String(value);
  }
  function setSwitch(row, checked){
    var input = row && row.querySelector('input[type=checkbox]');
    if (input) input.checked = !!checked;
  }
  function hydrateNode(node){
    node = node || {};
    setValue('server', node.server);
    setValue('port', node.port || '');
    setValue('sni', node.tls && node.tls.server_name);
    setValue('host', node.transport && node.transport.host);
    setValue('path', node.transport && node.transport.path);
    setValue('alpn', (node.tls && node.tls.alpn || []).join(','));
    var password = document.getElementById('password');
    if (password) { password.value = ''; password.placeholder = '已保存，留空保留当前密码'; }
    var fingerprint = document.getElementById('fingerprint');
    if (fingerprint) {
      fingerprint.value = (node.tls && node.tls.fingerprint) || 'none';
      if (fingerprint.value !== ((node.tls && node.tls.fingerprint) || 'none')) {
        var option = document.createElement('option');
        option.textContent = (node.tls && node.tls.fingerprint) || 'none';
        fingerprint.appendChild(option);
        fingerprint.value = option.textContent;
      }
    }
    var transport = (node.transport && node.transport.type) || 'tcp';
    document.querySelectorAll('.seg-field button').forEach(function(button){
      var value = button.textContent.trim().replace('http/2', 'http');
      button.classList.toggle('active', value === transport);
    });
    var early = document.getElementById('early');
    if (early) early.value = String((node.transport && node.transport.early_data) || 0);
  }
  function hydratePolicy(){
    policyDrafts = {};
    policyBaseline = {};
    var active = document.querySelector('.policy-action.active');
    loadPolicyDraft(active ? active.getAttribute('data-policy-action') : 'proxy');
  }
  var sourceSignature = '';
  function renderSources(sources){
    // An error/partial status has no sources; keep what is displayed rather
    // than replacing it with an empty table. Unsaved source edits also win
    // over a background refresh.
    if (!sources || !Array.isArray(sources.sources)) return;
    if (dirtySections.sources) return;
    var list = sources.sources;
    var updateTime = document.querySelector('input[aria-label="更新时间"]');
    if (updateTime && sources && sources.update_time && updateTime.getAttribute('data-source-default') === null) {
      updateTime.value = sources.update_time;
      updateTime.setAttribute('data-source-default', updateTime.value);
    }
    var signature = JSON.stringify(list.map(function(item){ return [item.category, item.name, item.url, item.enabled, item.format, item.status, item.error, item.count, item.size]; }));
    if (signature === sourceSignature) return;
    var active = document.activeElement;
    if (active && active.closest && active.closest('table.source-config')) return;
    sourceSignature = signature;
    document.querySelectorAll('[data-source-cat-panel]').forEach(function(panel){
      var category = panel.getAttribute('data-source-cat-panel');
      var tbody = panel.querySelector('table.source-config tbody');
      if (!tbody) return;
      tbody.textContent = '';
      var rows = list.filter(function(item){ return item.category === category; });
      if (!rows.length) {
        var empty = document.createElement('tr');
        var cell = document.createElement('td');
        cell.colSpan = 5;
        cell.className = 'fmt';
        cell.textContent = '暂无数据源';
        empty.appendChild(cell);
        tbody.appendChild(empty);
        return;
      }
      rows.forEach(function(source){
        var row = document.createElement('tr');
        var checkCell = document.createElement('td');
        var check = document.createElement('input');
        check.type = 'checkbox';
        check.checked = !!source.enabled;
        check.setAttribute('aria-label', '启用 ' + (source.name || source.url));
        check.setAttribute('data-source-enabled', source.enabled ? '1' : '0');
        checkCell.appendChild(check);
        row.appendChild(checkCell);

        var nameCell = document.createElement('td');
        nameCell.className = 'src-name';
        nameCell.textContent = source.name || source.url || '';
        row.appendChild(nameCell);

        var urlCell = document.createElement('td');
        var input = document.createElement('input');
        input.className = 'url-input';
        input.value = source.url || '';
        input.setAttribute('aria-label', (source.name || '源') + ' URL');
        input.setAttribute('data-source-url', source.url || '');
        urlCell.appendChild(input);
        row.appendChild(urlCell);

        var formatCell = document.createElement('td');
        formatCell.className = 'fmt';
        formatCell.textContent = source.format || '';
        row.appendChild(formatCell);

        var statusCell = document.createElement('td');
        statusCell.className = (source.status === 'ready' || source.status === 'unchanged') ? 'ok' : 'fmt';
        statusCell.textContent = source.status || source.error || '未下载';
        row.appendChild(statusCell);
        tbody.appendChild(row);
      });
    });
  }
  function hydrateSources(sources){
    if (!sources) return;
    sourceSignature = '';
    var updateTime = document.querySelector('input[aria-label="更新时间"]');
    if (updateTime) {
      updateTime.value = sources.update_time || '04:00';
      updateTime.setAttribute('data-source-default', updateTime.value);
    }
    renderSources(sources);
  }
  function hydrateDNS(dns){
    dns = dns || {};
    var keys = ['domestic', 'remote', 'bootstrap', 'company'];
    document.querySelectorAll('[data-dns-view="upstream"] .dns-upstream').forEach(function(block, index){
      var key = keys[index];
      if (!key || !dns[key]) return;
      var up = dns[key];
      setSwitch(block, up.enabled);
      var type = fieldControl(block, '类型');
      if (type) setSelectValue(type, up.type || 'udp', dnsTypeLabel(up.type));
      var address = fieldControl(block, '地址');
      if (address) address.value = up.address || '';
      var detour = fieldControl(block, 'Detour');
      if (detour) detour.value = up.detour || '';
      var bootstrap = fieldControl(block, 'Bootstrap');
      if (bootstrap) bootstrap.value = up.bootstrap || '';
    });
    var strategy = fieldControl(document.querySelector('[data-dns-view="upstream"] .dns-options'), '策略');
    if (strategy && dns.strategy) strategy.value = dns.strategy;
    function setRow(label, value){
      var row = Array.prototype.find.call(document.querySelectorAll('.dns-toggle-row'), function(item){ return item.textContent.indexOf(label) >= 0; });
      setSwitch(row, value);
    }
    setRow('IPv6 解析', dns.ipv6);
    setRow('FakeIP', dns.fakeip);
    setRow('DNS 缓存', dns.cache);
    setRow('失败关闭', dns.fail_closed);
  }
  function hydrateBridge(bridge){
    bridge = bridge || {};
    document.querySelectorAll('.bridge-policy-panel').forEach(function(panel){
      var key = panel.getAttribute('data-bridge-policy');
      var policy = (bridge.policies || {})[key];
      if (!policy) return;
      setSelectValue(fieldControl(panel, '出口策略'), policy.exit);
      setSelectValue(fieldControl(panel, 'DNS 策略'), policy.dns);
      setSelectValue(fieldControl(panel, '未命中流量'), policy.unmatched);
      var fallback = fieldControl(panel, '回退') || fieldControl(panel, '未知网络回退');
      setSelectValue(fallback, policy.fallback);
      var portal = panel.querySelector('input[aria-label$="门户认证"]');
      if (portal) portal.checked = !!policy.portal;
      var pause = panel.querySelector('input[aria-label*="暂停 DNS"]');
      if (pause) pause.checked = !!policy.pause_dns_before_auth;
      var block = panel.querySelector('input[aria-label*="禁止回退"]');
      if (block) block.checked = !!policy.block_company_fallback;
      var trust = panel.querySelector('input[aria-label*="自动信任"]');
      if (trust) trust.checked = !!policy.auto_trust;
      var override = panel.querySelector('input[aria-label*="允许覆盖"]');
      if (override) override.checked = !!policy.allow_override;
      var domains = fieldControl(panel, '门户域名放行');
      if (domains) domains.value = (policy.portal_domains || []).join(', ');
    });
  }
  function hydrateUpstream(upstream){
    upstream = upstream || {};
    var button = document.querySelector('[data-action="save-upstream"]');
    var card = button && button.closest('.card');
    if (!card) return;
    var mode = fieldControl(card, '出口模式');
    if (mode) setSelectValue(mode, upstream.mode || 'auto');
    var host = fieldControl(card, '代理地址');
    if (host) host.value = upstream.host || '';
    var port = fieldControl(card, '代理端口');
    if (port) port.value = upstream.port || '';
    var probe = fieldControl(card, '探测 URL');
    if (probe) probe.value = upstream.probe_url || '';
    var user = fieldControl(card, '用户名（可选）');
    if (user) user.value = upstream.username || '';
    var password = card.querySelector('input[type=password]');
    if (password) { password.value = ''; delete password.dataset.cleared; }
    var timeout = fieldControl(card, '连接超时');
    if (timeout) timeout.value = (upstream.timeout_seconds || 3) + 's';
    var interval = fieldControl(card, '复核间隔');
    if (interval) interval.value = (upstream.interval_seconds || 90) + 's';
  }
  document.querySelectorAll('[data-clear-upstream-password]').forEach(function(button){
    button.addEventListener('click', function(){
      var card = button.closest('.card');
      var password = card && card.querySelector('input[type=password]');
      if (!password) return;
      password.value = '';
      password.dataset.cleared = '1';
      button.textContent = '保存时清除密码';
      markSectionEdited(button);
    });
  });

  var hydrated = false;
  var hydratedNodeKey = '';
  var hydratedRevisions = {};
  var dirtySections = {};
  var editGen = {};
  var hydrateSections = ['split', 'dns', 'bridge', 'upstream', 'sources'];
  function sectionRevision(status, section){
    return ((status && status.revisions) || {})[section] || '';
  }
  function sectionForElement(element){
    if (!element || !element.closest) return '';
    if (element.closest('#policy-domains, #policy-ips')) return 'split';
    if (element.closest('[data-rule-view="sources"], [data-source-cat-panel], table.source-config')) return 'sources';
    if (element.closest('[data-rule-view="policy"]')) return 'split';
    if (element.closest('[data-dns-view="upstream"], .dns-toggle-row')) return 'dns';
    if (element.closest('[data-bridge-policy]')) return 'bridge';
    var card = element.closest('.card');
    if (card && card.querySelector('[data-action="save-upstream"]')) return 'upstream';
    return '';
  }
  function markSectionEdited(element){
    var section = sectionForElement(element);
    if (!section) return;
    dirtySections[section] = true;
    editGen[section] = (editGen[section] || 0) + 1;
  }
  document.addEventListener('input', function(event){ markSectionEdited(event.target); }, true);
  document.addEventListener('change', function(event){ markSectionEdited(event.target); }, true);
  function nodeIdentity(node){
    node = node || {};
    return node.name || [node.protocol, node.server, node.port].join(':');
  }
  function hydrateSection(section, s){
    switch (section) {
    case 'split': hydratePolicy(); break;
    case 'dns': hydrateDNS(s.dns); break;
    case 'bridge': hydrateBridge(s.bridge); break;
    case 'upstream': hydrateUpstream(s.upstream); break;
    case 'sources': hydrateSources(s.sources); break;
    }
  }
  function hydrateForms(s){
    // The service returns a last-good/default snapshot while config.json is
    // unreadable; latching those values would overwrite the real config once
    // it is fixed, so wait for a clean status.
    if (s.backend_error || s.last_error) return;
    var key = nodeIdentity(s.node);
    if (hydrated) {
      // Re-fill the node form when the active node changes (library switch
      // or share-link import).
      if (key !== hydratedNodeKey) {
        try {
          hydrateNode(s.node);
          hydratedNodeKey = key;
        } catch (err) {
          console.error('hydrate node', err);
        }
      }
      // A section changed elsewhere (desktop GUI, CLI or another tab): refresh
      // it from the status unless the user has unsaved edits in that section.
      // Otherwise a save would send the newest revision with stale DOM values
      // and silently revert the other editor.
      hydrateSections.forEach(function(section){
        var rev = sectionRevision(s, section);
        if (!rev || rev === hydratedRevisions[section] || dirtySections[section]) return;
        try {
          hydrateSection(section, s);
          hydratedRevisions[section] = rev;
        } catch (err) {
          console.error('hydrate ' + section, err);
        }
      });
      return;
    }
    try {
      hydrateNode(s.node);
      hydratePolicy();
      hydrateDNS(s.dns);
      hydrateBridge(s.bridge);
      hydrateUpstream(s.upstream);
      hydrateSources(s.sources);
      hydrated = true;
      hydratedNodeKey = key;
      hydrateSections.forEach(function(section){
        hydratedRevisions[section] = sectionRevision(s, section);
      });
    } catch (err) {
      hydrated = false;
      console.error('hydrate forms', err);
    }
  }
  function seconds(text, fallback){
    var match = String(text || '').match(/-?\d+(?:\.\d+)?/);
    if (!match) return fallback;
    var n = parseFloat(match[0]);
    return !isFinite(n) || n <= 0 ? fallback : Math.round(n);
  }
  function revision(section){
    return ((STATUS && STATUS.revisions) || {})[section] || '';
  }
  var saveChains = {};
  async function doSaveSection(section, next, applyNow, onSaved, startGen){
    if (!STATUS || !hydrated) throw new Error('表单尚未加载真实状态，请刷新页面后再保存');
    if (STATUS.backend_error || STATUS.last_error) throw new Error('后端不可用或配置不可读，已拒绝写入');
    var result = await api('/api/config/section', {section: section, revision: revision(section), data: next});
    if (result && result.revisions) {
      STATUS.revisions = STATUS.revisions || {};
      Object.keys(result.revisions).forEach(function(key){ STATUS.revisions[key] = result.revisions[key]; });
      if (result.revisions[section]) hydratedRevisions[section] = result.revisions[section];
    }
    if ((editGen[section] || 0) === startGen) delete dirtySections[section];
    if (Object.prototype.hasOwnProperty.call(STATUS, section)) STATUS[section] = next;
    if (onSaved) onSaved();
    if (applyNow) {
      if (confirm(APPLY_CONFIRM)) {
        var applied = await api('/api/apply', {});
        notify(applied.message || '已保存并应用');
      } else {
        notify('已保存；尚未应用');
      }
    } else {
      notify('已保存；点击「应用变更」后生效');
    }
  }
  function saveSection(section, next, applyNow, onSaved){
    // Serialize saves of one section: sibling buttons (保存 / 保存并应用 /
    // multiple 保存并应用 on the DNS page) must see the revision returned by
    // the previous save instead of racing with the same stale token.
    var startGen = editGen[section] || 0;
    var previous = saveChains[section] || Promise.resolve();
    var task = previous.catch(function(){}).then(function(){
      return doSaveSection(section, next, applyNow, onSaved, startGen);
    });
    var tail = task.then(function(){}, function(){});
    saveChains[section] = tail;
    return task.finally(function(){
      if (saveChains[section] === tail) delete saveChains[section];
    });
  }
  function nodeForm(){
    var node = clone(STATUS && STATUS.node);
    node.protocol = node.protocol || 'trojan';
    node.server = fieldValue(document, '服务器') || document.getElementById('server').value.trim();
    node.port = parseInt(document.getElementById('port').value, 10) || 0;
    var password = document.getElementById('password').value;
    if (password) node.password = password;
    var transport = document.querySelector('.seg-field button.active');
    node.transport = node.transport || {};
    node.transport.type = transport ? transport.textContent.trim().replace('http/2', 'http') : (node.transport.type || 'tcp');
    node.transport.host = document.getElementById('host').value.trim();
    node.transport.path = document.getElementById('path').value.trim();
    var early = document.getElementById('early');
    if (early) {
      var earlyData = parseInt(early.value, 10);
      node.transport.early_data = isNaN(earlyData) || earlyData < 0 ? 0 : earlyData;
    }
    node.tls = node.tls || {};
    node.tls.server_name = document.getElementById('sni').value.trim();
    node.tls.fingerprint = document.getElementById('fingerprint').value;
    if (node.tls.fingerprint === 'none') node.tls.fingerprint = '';
    node.tls.alpn = parseList(document.getElementById('alpn').value);
    return node;
  }
  async function saveNodeConfig(){
    if (!STATUS || !hydrated) throw new Error('表单尚未加载真实状态，请刷新页面后再保存');
    if (STATUS.backend_error || STATUS.last_error) throw new Error('后端不可用或配置不可读，已拒绝写入');
    var node = nodeForm();
    if (!node.server || !node.port) throw new Error('服务器与端口不能为空');
    await api('/api/node/save', {node: node});
    var result = await api('/api/node/test', {});
    notify((result.ok ? '节点已保存 · 引擎检查通过' : '节点已保存 · 引擎检查失败：' + (result.output || '')) + '\n点击「应用变更」后生效', result.ok ? '' : 'error');
  }
  var policyDrafts = {};
  var policyBaseline = {};
  function sameList(a, b){
    if (a.length !== b.length) return false;
    for (var i = 0; i < a.length; i++) if (a[i] !== b[i]) return false;
    return true;
  }
  function readPolicyDraft(){
    var active = document.querySelector('.policy-action.active');
    if (!active) return;
    var action = active.getAttribute('data-policy-action');
    var domains = parseList(document.getElementById('policy-domains').value);
    var ips = parseList(document.getElementById('policy-ips').value);
    var base = policyBaseline[action];
    if (base && sameList(base.domains, domains) && sameList(base.ips, ips)) {
      delete policyDrafts[action];
    } else {
      policyDrafts[action] = {domains: domains, ips: ips};
    }
  }
  function policyValues(action){
    var policy = (STATUS && STATUS.split && STATUS.split.policy) || {};
    var draft = policyDrafts[action];
    if (draft) return {domains: draft.domains, ips: draft.ips};
    return {
      domains: (policy.domains && policy.domains[action]) || [],
      ips: (policy.ips && policy.ips[action]) || []
    };
  }
  function loadPolicyDraft(action){
    var values = policyValues(action);
    document.getElementById('policy-domains').value = values.domains.join('\n');
    document.getElementById('policy-ips').value = values.ips.join('\n');
    policyBaseline[action] = {domains: values.domains.slice(), ips: values.ips.slice()};
  }

  async function savePolicyConfig(){
    readPolicyDraft();
    var next = clone(STATUS && STATUS.split);
    next.policy = next.policy || {};
    next.policy.domains = next.policy.domains || {};
    next.policy.ips = next.policy.ips || {};
    // Overlay only actions whose textarea differs from what was last loaded;
    // untouched actions keep the newest status values.
    Object.keys(policyDrafts).forEach(function(action){
      next.policy.domains[action] = policyDrafts[action].domains;
      next.policy.ips[action] = policyDrafts[action].ips;
    });
    await saveSection('split', next, false, function(){
      policyDrafts = {};
      policyBaseline = {};
    });
  }
  function collectSourcesConfig(){
    var next = clone(STATUS && STATUS.sources);
    next.sources = next.sources || [];
    var saved = [];
    function mark(input, attr, value){
      saved.push({input: input, attr: attr, value: value});
    }
    var updateTime = document.querySelector('input[aria-label="更新时间"]');
    if (updateTime) {
      var originalTime = updateTime.getAttribute('data-source-default');
      var value = updateTime.value.trim();
      if (originalTime === null || value !== originalTime) {
        next.update_time = value;
        mark(updateTime, 'data-source-default', value);
      }
    }
    document.querySelectorAll('[data-source-cat-panel]').forEach(function(panel){
      var category = panel.getAttribute('data-source-cat-panel');
      panel.querySelectorAll('table.source-config tbody tr').forEach(function(row){
        var nameEl = row.querySelector('.src-name');
        var urlInput = row.querySelector('.url-input');
        var enabled = row.querySelector('input[type=checkbox]');
        if (!nameEl || !urlInput) return;
        var url = urlInput.value.trim();
        var originalUrl = urlInput.getAttribute('data-source-url');
        var originalEnabled = enabled ? enabled.getAttribute('data-source-enabled') : null;
        var urlChanged = originalUrl !== null && url !== originalUrl;
        var enabledChanged = !!enabled && originalEnabled !== null && enabled.checked !== (originalEnabled === '1');
        if (!urlChanged && !enabledChanged) return; // this row was not edited
        var name = nameEl.textContent.trim();
        var source = next.sources.find(function(item){ return item.category === category && item.name === name; });
        if (!source) source = next.sources.find(function(item){ return item.category === category && item.url === originalUrl; });
        if (!source) return;
        // Overlay only the field the user changed; leave an external edit to
        // the other field (URL or enabled) intact.
        if (urlChanged) source.url = url;
        if (enabledChanged) source.enabled = enabled.checked;
        if (urlChanged) mark(urlInput, 'data-source-url', url);
        if (enabledChanged) mark(enabled, 'data-source-enabled', enabled.checked ? '1' : '0');
      });
    });
    return {
      next: next,
      commit: function(){
        // Only advance the hydrated baseline after the section was saved, so
        // a rejected save can be retried with the same edit.
        saved.forEach(function(item){ item.input.setAttribute(item.attr, item.value); });
      }
    };
  }
  async function saveSourcesConfig(applyNow){
    var payload = collectSourcesConfig();
    await saveSection('sources', payload.next, applyNow, payload.commit);
  }
  async function addSource(){
    var input = document.getElementById('source-url');
    var url = input.value.trim();
    if (!/^https:\/\//i.test(url)) throw new Error('必须是 HTTPS URL');
    var category = (document.querySelector('.source-cat.active') || {}).getAttribute
      ? document.querySelector('.source-cat.active').getAttribute('data-source-cat') : 'chnlist';
    var payload = collectSourcesConfig();
    payload.next.sources.push({category: category, name: url, url: url, enabled: true, status: '未下载'});
    input.value = '';
    await saveSection('sources', payload.next, false, payload.commit);
  }
  function collectDNS(){
    var next = clone(STATUS && STATUS.dns);
    var keys = ['domestic', 'remote', 'bootstrap', 'company'];
    document.querySelectorAll('[data-dns-view="upstream"] .dns-upstream').forEach(function(block, index){
      var key = keys[index];
      if (!key) return;
      var target = next[key] || {};
      target.tag = target.tag || key;
      var toggle = block.querySelector('input[type=checkbox]');
      if (toggle) target.enabled = toggle.checked;
      if (key !== 'company') {
        var type = fieldControl(block, '类型');
        if (type && type.value) target.type = type.value;
      }
      var address = fieldControl(block, '地址');
      if (address) target.address = address.value.trim();
      var detour = fieldControl(block, 'Detour');
      if (detour) target.detour = detour.value.trim();
      var bootstrap = fieldControl(block, 'Bootstrap');
      if (bootstrap) target.bootstrap = bootstrap.value.trim();
      if (!target.address) target.enabled = false;
      next[key] = target;
    });
    var options = document.querySelector('[data-dns-view="upstream"] .dns-options');
    var strategy = fieldSelect(options, '策略');
    if (strategy) next.strategy = strategy;
    function toggleValue(label){
      var row = Array.prototype.find.call(document.querySelectorAll('.dns-toggle-row'), function(item){ return item.textContent.indexOf(label) >= 0; });
      var input = row && row.querySelector('input[type=checkbox]');
      return input ? input.checked : undefined;
    }
    [['IPv6 解析','ipv6'], ['FakeIP','fakeip'], ['DNS 缓存','cache'], ['失败关闭','fail_closed'],
     ['DoT','block_dot'], ['DoH','block_known_doh'], ['门户','portal_bypass'], ['严格路由','strict_route']].forEach(function(pair){
      var value = toggleValue(pair[0]);
      if (value !== undefined) next[pair[1]] = value;
    });
    return next;
  }
  async function saveDNSConfig(applyNow){
    await saveSection('dns', collectDNS(), applyNow);
  }
  async function saveBridgePolicy(){
    var panels = document.querySelectorAll('.bridge-policy-panel');
    if (!panels.length) throw new Error('请选择一个网络模式');
    var next = clone(STATUS && STATUS.bridge);
    next.policies = next.policies || {};
    panels.forEach(function(panel){
      var key = panel.getAttribute('data-bridge-policy');
      if (!key) return;
      var policy = next.policies[key] || {};
      policy.mode = key;
      var exit = fieldControl(panel, '出口策略');
      if (exit && exit.value) policy.exit = exit.value;
      var dns = fieldControl(panel, 'DNS 策略');
      if (dns && dns.value) policy.dns = dns.value;
      var unmatched = fieldControl(panel, '未命中流量');
      if (unmatched && unmatched.value) policy.unmatched = unmatched.value;
      var fallback = fieldControl(panel, '回退') || fieldControl(panel, '未知网络回退');
      if (fallback && fallback.value) policy.fallback = fallback.value;
      var portal = panel.querySelector('input[aria-label$="门户认证"]');
      if (portal) policy.portal = portal.checked;
      var pause = panel.querySelector('input[aria-label*="暂停 DNS"]');
      if (pause) policy.pause_dns_before_auth = pause.checked;
      var block = panel.querySelector('input[aria-label*="禁止回退"]');
      if (block) policy.block_company_fallback = block.checked;
      var autoTrust = panel.querySelector('input[aria-label*="自动信任"]');
      if (autoTrust) policy.auto_trust = autoTrust.checked;
      var override = panel.querySelector('input[aria-label*="允许覆盖"]');
      if (override) policy.allow_override = override.checked;
      var domains = fieldControl(panel, '门户域名放行');
      if (domains) policy.portal_domains = parseList(domains.value);
      next.policies[key] = policy;
    });
    await saveSection('bridge', next, false);
  }
  async function saveUpstreamConfig(){
    var button = document.querySelector('[data-action="save-upstream"]');
    var card = button && button.closest('.card');
    if (!card) throw new Error('找不到上游出口表单');
    var next = clone(STATUS && STATUS.upstream);
    var mode = fieldControl(card, '出口模式');
    if (mode && mode.value) next.mode = mode.value;
    var host = fieldControl(card, '代理地址');
    if (host) next.host = host.value.trim();
    var portField = fieldControl(card, '代理端口');
    if (portField) {
      var port = parseInt(portField.value, 10);
      next.port = isNaN(port) || port < 0 ? 0 : port;
    }
    var probe = fieldControl(card, '探测 URL');
    if (probe) next.probe_url = probe.value.trim();
    var user = fieldControl(card, '用户名（可选）');
    if (user) next.username = user.value.trim();
    var password = card.querySelector('input[type=password]');
    if (password && password.value) next.password = password.value;
    else if (password && password.dataset.cleared === '1') next.password = '';
    next.timeout_seconds = seconds(fieldValue(card, '连接超时'), next.timeout_seconds || 3);
    next.interval_seconds = seconds(fieldValue(card, '复核间隔'), next.interval_seconds || 90);
    await saveSection('upstream', next, false);
  }

  document.addEventListener('click', function(event){
    var target = event.target.closest ? event.target.closest('.policy-action') : null;
    if (!target) return;
    readPolicyDraft();
    var action = target.getAttribute('data-policy-action');
    setTimeout(function(){ loadPolicyDraft(action); }, 0);
  }, true);

  function enhanceA11y(){
    if (enhanceA11y.done) return;
    enhanceA11y.done = true;
    var sidebar = document.querySelector('.sidebar');
    if (sidebar) {
      sidebar.setAttribute('role', 'navigation');
      sidebar.setAttribute('aria-label', '主导航');
    }
    document.querySelectorAll('.nav-item[data-panel]').forEach(function(item){
      if (!item.getAttribute('aria-label')) item.setAttribute('aria-label', item.textContent.trim().replace(/\s+/g, ' '));
      if (item.classList.contains('active')) item.setAttribute('aria-current', 'page');
    });
    var uid = 0;
    document.querySelectorAll('.field').forEach(function(field){
      var label = field.querySelector('label');
      var control = field.querySelector('input,select,textarea');
      if (!label || !control) return;
      if (!control.id) { uid++; control.id = 'auto-field-' + uid; }
      if (!label.htmlFor) label.htmlFor = control.id;
    });
    var deadBridge = ['未命中流量', '回退', '未知网络回退', '门户认证', '认证前暂停 DNS 接管', '禁止回退公司代理', '自动信任', '允许覆盖', '信任要求', '审计'];
    document.querySelectorAll('.upstream-grid .field > label').forEach(function(label){
      if (label.textContent.trim() === '探测 URL') label.textContent += '（当前仅保存）';
    });
    document.querySelectorAll('.bridge-policy-panel .field > label').forEach(function(label){
      var text = label.textContent.trim().replace(/（尚未生效）$/, '');
      if (deadBridge.indexOf(text) >= 0 && label.textContent.indexOf('尚未生效') < 0) label.textContent += '（尚未生效）';
    });
    document.querySelectorAll('table.source-config tbody tr').forEach(function(row){
      var name = row.querySelector('.src-name');
      var input = row.querySelector('.url-input');
      if (name && input && !input.getAttribute('aria-label')) input.setAttribute('aria-label', name.textContent.trim() + ' URL');
    });
    document.querySelectorAll('[role="tablist"]').forEach(function(list){
      list.setAttribute('role', 'group');
      list.querySelectorAll('button, [role="tab"], [role="button"]').forEach(function(tab){
        if (tab.tagName !== 'BUTTON') tab.setAttribute('role', 'button');
        tab.removeAttribute('aria-selected');
        tab.setAttribute('aria-pressed', (tab.classList.contains('active') || tab.classList.contains('current')) ? 'true' : 'false');
      });
    });
    if (!a11yObserver) {
      a11yObserver = new MutationObserver(function(records){
        records.forEach(function(record){
          var target = record.target;
          if (!target.classList) return;
          if (target.matches('[data-rule-tab],[data-dns-tab],[data-source-tab],[data-source-cat],[data-policy-action],[data-mode],[data-bridge-mode]')) {
            target.setAttribute('aria-pressed', (target.classList.contains('active') || target.classList.contains('current')) ? 'true' : 'false');
          }
          if (target.matches('.nav-item[data-panel]')) {
            document.querySelectorAll('.nav-item[data-panel]').forEach(function(item){
              item.removeAttribute('aria-current');
              if (item.classList.contains('active')) item.setAttribute('aria-current', 'page');
            });
          }
        });
      });
      a11yObserver.observe(document.body, {attributes: true, attributeFilter: ['class'], subtree: true});
    }
  }

  function tokenPanel(){
    var panel = document.getElementById('token-panel');
    if (panel) return panel;
    panel = document.createElement('div');
    panel.id = 'token-panel';
    panel.className = 'live-banner warn';
    panel.hidden = true;
    panel.innerHTML = '<label for="token-input">访问令牌</label> <input id="token-input" type="password" autocomplete="off" style="margin:0 6px"> <button type="button" id="token-connect" class="btn ghost sm">连接</button> <span id="token-help">从 causeway web 启动终端复制 token 参数；不写入磁盘。</span>';
    document.body.insertBefore(panel, banner);
    panel.querySelector('#token-connect').addEventListener('click', function(){
      var value = panel.querySelector('#token-input').value.trim();
      if (!value) return;
      token = value; authFailed = false;
      try { sessionStorage.setItem(TOKEN_KEY, token); } catch (e) {}
      panel.hidden = true; setBanner(''); refresh();
    });
    return panel;
  }
  function showTokenPanel(){
    var panel = tokenPanel();
    if (!panel.hidden) return;
    panel.hidden = false;
    var input = panel.querySelector('#token-input');
    if (input) { input.value = ''; input.focus(); }
  }
  function handleUnauthorized(){
    authFailed = true; token = '';
    try { sessionStorage.removeItem(TOKEN_KEY); } catch (e) {}
    setBanner(UNAUTH);
    showTokenPanel();
    markOffline('未授权，无法读取本机状态');
  }

  async function handlersProbe(){ var result = await api('/api/upstream/probe', {}); notify((result.ok ? '上游代理可达 · ' + result.latency_ms + ' ms' : '上游代理不可达') + (result.detail ? '\n' + result.detail : ''), result.ok ? '' : 'error'); }
  var handlers = {
    'save-node': saveNodeConfig,
    'save-policy': savePolicyConfig,
    'save-sources': function(){ return saveSourcesConfig(false); },
    'save-apply-sources': function(){ return saveSourcesConfig(true); },
    'add-source': addSource,
    'apply-dns': function(){ return saveDNSConfig(true); },
    'save-bridge-policy': saveBridgePolicy,
    'save-upstream': saveUpstreamConfig,
    'test-upstream-proxy': handlersProbe,
    'import': async function(){
      var input = document.getElementById('node-url');
      var url = input ? input.value.trim() : '';
      if (!url || url.indexOf('••') >= 0) throw new Error('请先粘贴真实的节点链接');
      var result = await api('/api/node/import', {url: url});
      input.value = '';
      notify('已导入 ' + result.node.protocol + ' ' + result.node.server + ':' + result.node.port + '\n点击「应用变更」后生效');
    },
    'test-node': testNode,
    'test-all': testNode,
    'apply-rules': async function(){
      if (!confirm(APPLY_CONFIRM)) return;
      var result = await api('/api/apply', {});
      notify(result.message || '已应用');
    },
    'update-sources': async function(){
      notify('正在下载规则源，最长约 10 分钟…');
      try {
        var result = await api('/api/sources/update', {});
        notify(result.message || '规则源已更新');
      } catch (err) {
        var detail = err.data && err.data.message ? '\n' + err.data.message : '';
        throw new Error(err.message + detail);
      }
    },
    'bridge-status': async function(){
      var state = await api('/api/network/detect', {});
      notify('网络模式：' + (MODE_NAMES[state.mode] || state.mode) + (state.detail ? '（' + state.detail + '）' : ''));
    },
    'leak-test': async function(button){
      var result = await api('/api/dns/leak', {});
      var checks = result.checks || [];
      var failed = checks.filter(function(c){ return c.status === 'fail'; }).length;
      var unverified = checks.filter(function(c){ return c.status === 'unverified'; }).length;
      var summary = failed ? 'FAIL · ' + failed + ' 项失败' : (unverified ? '未完全验证 · ' + unverified + ' 项无法验证' : 'PASS · 全部检查通过');
      var box = button.closest('.card') && button.closest('.card').querySelector('.leak-box');
      if (box) {
        setState(el('.leak-head', box), !failed && !unverified, summary);
        setText(el('p', box), '「未验证」表示当前平台或运行时无法确认该保护，不代表已生效。');
        var detail = el('.leak-detail', box);
        if (detail) {
          detail.textContent = '';
          checks.forEach(function(c){
            var line = document.createElement('div');
            line.textContent = leakIcon(c.status) + ' ' + c.name + (c.detail ? ' — ' + c.detail : '');
            detail.appendChild(line);
          });
        }
      }
      notify('DNS 泄漏测试：' + summary, failed ? 'error' : '');
    }
  };
  async function testNode(){
    var result = await api('/api/node/test', {});
    notify(result.ok ? (result.output || '引擎构建检查通过') : '引擎检查失败：' + (result.output || ''), result.ok ? '' : 'error');
  }

  async function run(button, handler){
    if (!button || button.getAttribute('data-busy') === '1') return;
    if (!token || authFailed) { setBanner(UNAUTH); notify(UNAUTH, 'error'); return; }
    var label = button.textContent;
    button.setAttribute('data-busy', '1');
    button.setAttribute('aria-busy', 'true');
    button.disabled = true;
    button.textContent = '处理中…';
    try {
      await handler(button);
    } catch (err) {
      notify('操作失败：' + err.message, 'error');
    } finally {
      button.textContent = label;
      button.disabled = false;
      button.removeAttribute('data-busy');
      button.removeAttribute('aria-busy');
      refresh();
    }
  }

  document.querySelectorAll('[data-action]').forEach(function(button){
    var action = button.getAttribute('data-action');
    if (!handlers[action] && action !== 'reveal') {
      button.setAttribute('data-live-demo', '');
      button.title = 'Web 控制台尚未接入此操作，点击只显示演示说明；请使用桌面 GUI（causeway gui）或命令行';
    }
  });
  document.addEventListener('click', function(event){
    var target = event.target.closest ? event.target.closest('[data-action]') : null;
    if (!target) return;
    var handler = handlers[target.getAttribute('data-action')];
    if (!handler) return;
    event.preventDefault();
    event.stopImmediatePropagation();
    run(target, handler);
  }, true);

  var refreshing = false;
  var refreshPending = false;
  async function refresh(){
    if (!token || authFailed) { setBanner(UNAUTH); showTokenPanel(); markOffline('未授权，无法读取本机状态'); return; }
    if (refreshing) { refreshPending = true; return; }
    refreshing = true;
    try {
      render(await api('/api/status'));
    } catch (err) {
      if (authFailed) markOffline('未授权，无法读取本机状态');
      else {
        setBanner('无法读取状态：' + err.message + '\nWeb 控制台进程可能已退出，请重新运行 causeway web。', true);
        markOffline('无法连接 causeway');
      }
    } finally {
      refreshing = false;
      if (refreshPending) { refreshPending = false; refresh(); }
    }
  }
  setInterval(function(){ if (document.visibilityState === 'visible') refresh(); }, 15000);
  document.addEventListener('visibilitychange', function(){ if (document.visibilityState === 'visible') refresh(); });
  refresh();
})();
</script>`
