package webui

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/robinhoo1973/causeway/internal/app"
	"github.com/robinhoo1973/causeway/internal/core"
)

//go:embed index.html
var indexHTML []byte

type Server struct {
	svc app.Backend
}

func Run(addr string) error {
	backend, err := app.NewBackend()
	if err != nil {
		return err
	}
	defer backend.Close()
	server := &Server{svc: backend}
	mux := http.NewServeMux()
	mux.HandleFunc("/", server.index)
	mux.HandleFunc("/api/status", server.status)
	mux.HandleFunc("/api/node/import", server.importNode)
	mux.HandleFunc("/api/node/test", server.testNode)
	mux.HandleFunc("/api/nodes/activate", server.activateNode)
	mux.HandleFunc("/api/lan/save", server.saveLAN)
	mux.HandleFunc("/api/apply", server.apply)
	mux.HandleFunc("/api/sources/update", server.updateSources)
	mux.HandleFunc("/api/network/detect", server.detectNetwork)

	httpServer := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	fmt.Printf("Causeway Web UI: http://%s\n", addr)
	openBrowser("http://" + addr)
	return httpServer.ListenAndServe()
}

func (s *Server) index(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" && r.URL.Path != "/index.html" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	html := string(indexHTML)
	if idx := strings.LastIndex(html, "</body>"); idx >= 0 {
		html = html[:idx] + liveScript + html[idx:]
	}
	_, _ = w.Write([]byte(html))
}

func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, http.StatusOK, s.svc.Status())
}

func (s *Server) importNode(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var payload struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&payload); err != nil {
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
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var payload struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&payload); err != nil {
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
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var cfg core.LANGatewayConfig
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&cfg); err != nil {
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
	if r.Method != http.MethodPost && r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	result, err := s.svc.TestNode()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) apply(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	result, err := s.svc.Apply()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) updateSources(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	message, err := s.svc.RefreshSources()
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "message": message, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": message})
}

func (s *Server) detectNetwork(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	state, err := s.svc.ReconcileNetwork()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, state)
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]any{"ok": false, "error": err.Error()})
}

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Start(); err != nil {
		log.Printf("open browser: %v", err)
	}
}

const liveScript = `<script>
(function(){
  async function api(path, options){
    const response = await fetch(path, Object.assign({headers:{'Content-Type':'application/json'}}, options||{}));
    const data = await response.json().catch(function(){ return {}; });
    if(!response.ok) throw new Error(data.error || response.statusText);
    return data;
  }
  function setText(root, selector, value){
    const node = root.querySelector(selector);
    if(node) node.textContent = value;
  }
  function setKV(text, value){
    document.querySelectorAll('.kv .k').forEach(function(key){
      if(key.textContent.trim() === text && key.nextElementSibling) key.nextElementSibling.textContent = value;
    });
  }
  function nodeText(node){
    const name = node.name || (node.server + ':' + node.port);
    return (node.active ? '● ' : '') + name + ' · ' + node.protocol + ' · ' + node.server + ':' + node.port;
  }
  function renderNodes(s){
    const section = document.querySelector('[data-panel-content="node"] .split-main > div');
    if(!section) return;
    let card = document.getElementById('live-node-library');
    if(!card){
      card = document.createElement('div');
      card.className = 'card';
      card.id = 'live-node-library';
      card.innerHTML = '<div class="card-head"><h2>已保存节点</h2><span class="sub">切换后点击应用生效</span></div><div class="card-body"><div class="field"><label for="live-node-select">节点</label><select class="select" id="live-node-select"></select></div><div class="actions"><button type="button" class="btn primary" data-live-node="apply">切换并应用</button><button type="button" class="btn ghost" data-live-node="switch">仅切换</button></div></div>';
      section.insertBefore(card, section.firstChild);
      card.querySelector('[data-live-node="switch"]').addEventListener('click', function(){ activateNode(false); });
      card.querySelector('[data-live-node="apply"]').addEventListener('click', function(){ activateNode(true); });
    }
    const select = card.querySelector('#live-node-select');
    const current = select.value;
    select.innerHTML = '';
    (s.nodes || []).forEach(function(node){
      const option = document.createElement('option');
      option.value = node.name;
      option.textContent = nodeText(node);
      if(node.active) option.selected = true;
      select.appendChild(option);
    });
    if(current && !(s.nodes || []).some(function(n){ return n.name === current; })) select.value = current;
  }
  async function activateNode(apply){
    const select = document.querySelector('#live-node-select');
    if(!select || !select.value){
      if(window.showToast) window.showToast('没有已保存节点');
      return;
    }
    try {
      await api('/api/nodes/activate', {method:'POST', body:JSON.stringify({name:select.value})});
      if(apply) await api('/api/apply', {method:'POST'});
      if(window.showToast) window.showToast(apply ? '节点已切换并应用' : '节点已切换，点击应用生效');
      refresh();
    } catch (err) {
      if(window.showToast) window.showToast('切换失败：' + err.message);
    }
  }
  async function refresh(){
    try {
      const s = await api('/api/status');
      const metrics = document.querySelectorAll('.metric-value');
      if(metrics[0]) metrics[0].textContent = ':2080';
      if(metrics[1]) metrics[1].textContent = String((s.split.policy.domains?.proxy||[]).length + (s.split.policy.ips?.proxy||[]).length + (s.split.policy.domains?.direct||[]).length + (s.split.policy.ips?.direct||[]).length + (s.split.policy.domains?.block||[]).length + (s.split.policy.ips?.block||[]).length);
      if(metrics[2]) metrics[2].textContent = ({office:'OFFICE',home:'HOME',hotel:'HOTEL',unknown:'UNKNOWN'})[s.network_mode] || 'UNKNOWN';
      if(metrics[3]) metrics[3].textContent = (s.engine_version || s.engine || 'sing-box').replace(/^sing-box version /,'');
      const note = document.querySelector('.demo-note');
      const version = s.version ? ('v' + s.version + (s.build ? ' · build ' + s.build : '')) : '';
      if(note) note.textContent = 'LIVE · ' + (s.engine || 'sing-box') + ' · ' + (s.platform || '') + (version ? ' · ' + version : '');
      setKV('服务器', s.node.server ? s.node.server + ':' + s.node.port : '尚未配置');
      setKV('上游', s.upstream.host ? s.upstream.host + ':' + s.upstream.port : '直连');
      setKV('TLS / SNI', s.node.tls?.server_name || '自动');
      setKV('密码', s.node.password || '***');
      renderNodes(s);
      const state = document.querySelector('.health .state');
      if(state) state.textContent = s.node_configured ? '运行正常' : '等待配置节点';
      const healthTime = document.querySelector('.health .time');
      if(healthTime) healthTime.textContent = '配置 ' + (s.config_path || '');
    } catch (err) {
      console.error(err);
    }
  }
  document.addEventListener('click', async function(event){
    const target = event.target.closest('[data-action]');
    if(!target) return;
    const action = target.getAttribute('data-action');
    try {
      if(action === 'import'){
        const input = document.querySelector('#node-url');
        if(!input) return;
        const result = await api('/api/node/import', {method:'POST', body:JSON.stringify({url:input.value})});
        target.textContent = '已导入';
        setTimeout(function(){ target.textContent = '解析并测试'; }, 1200);
        if(window.showToast) window.showToast('已导入 ' + result.node.protocol + ' ' + result.node.server);
        refresh();
      } else if(action === 'test-node' || action === 'test-all'){
        const result = await api('/api/node/test', {method:'POST'});
        if(window.showToast) window.showToast('引擎检查 ' + (result.ok ? 'PASS' : 'FAIL'));
      } else if(action === 'apply-rules' || action === 'apply-dns' || action === 'save-upstream'){
        await api('/api/apply', {method:'POST'});
        if(window.showToast) window.showToast('配置已应用');
        refresh();
      } else if(action === 'update-sources'){
        if(window.showToast) window.showToast('正在更新数据源…');
        const result = await api('/api/sources/update', {method:'POST'});
        if(window.showToast) window.showToast(result.message || '更新完成');
        refresh();
      } else if(action === 'bridge-status'){
        const result = await api('/api/network/detect', {method:'POST'});
        if(window.showToast) window.showToast(result.mode || '探测完成');
        refresh();
      }
    } catch (err) {
      if(window.showToast) window.showToast('操作失败：' + err.message);
    }
  }, true);
  refresh();
})();
</script>`
