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

const maxRequestBody = 64 << 10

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
		r.Body = http.MaxBytesReader(w, r.Body, maxRequestBody)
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
			return fmt.Errorf("请求体超过 %d 字节", maxRequestBody)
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
      authFailed = true;
      setBanner(UNAUTH);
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
  function upstreamActive(s){ return !!(s.upstream && s.upstream.host && s.upstream.mode !== 'direct'); }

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
      setText(el('.metric-value', metrics[2]), mode.toUpperCase());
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
  var handlers = {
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
    'test-upstream-proxy': async function(){
      var result = await api('/api/upstream/probe', {});
      notify((result.ok ? '上游代理可达 · ' + result.latency_ms + ' ms' : '上游代理不可达') + (result.detail ? '\n' + result.detail : ''), result.ok ? '' : 'error');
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
  async function refresh(){
    if (!token || authFailed) { setBanner(UNAUTH); markOffline('未授权，无法读取本机状态'); return; }
    if (refreshing) return;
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
    }
  }
  setInterval(function(){ if (document.visibilityState === 'visible') refresh(); }, 15000);
  document.addEventListener('visibilitychange', function(){ if (document.visibilityState === 'visible') refresh(); });
  refresh();
})();
</script>`
