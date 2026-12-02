package app

import (
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"
)

type SiteProbe struct {
	Key       string `json:"key"`
	Name      string `json:"name"`
	OK        bool   `json:"ok"`
	LatencyMS int64  `json:"latency_ms"`
	Detail    string `json:"detail"`
	Via       string `json:"via"`
}

type SiteProbeResult struct {
	CheckedAt time.Time   `json:"checked_at"`
	Proxy     bool        `json:"proxy"`
	Sites     []SiteProbe `json:"sites"`
}

type siteTarget struct {
	key, name, url string
	domestic       bool
}

var siteProbeTargets = []siteTarget{
	{"baidu", "Baidu", "https://www.baidu.com/", true},
	{"taobao", "Taobao", "https://www.taobao.com/", true},
	{"google", "Google", "https://www.google.com/", false},
	{"youtube", "YouTube", "https://www.youtube.com/", false},
	{"netflix", "Netflix", "https://www.netflix.com/", false},
	{"github", "GitHub", "https://github.com/", false},
	{"claude", "Claude", "https://claude.ai/", false},
	{"chatgpt", "ChatGPT", "https://chatgpt.com/", false},
}

const localProxyURL = "http://127.0.0.1:2080"

func (s *Service) ProbeSites() (SiteProbeResult, error) {
	proxy := localProxyAvailable()
	result := SiteProbeResult{CheckedAt: time.Now(), Proxy: proxy, Sites: make([]SiteProbe, len(siteProbeTargets))}
	var wg sync.WaitGroup
	for i, target := range siteProbeTargets {
		wg.Add(1)
		go func(i int, target siteTarget) {
			defer wg.Done()
			useProxy := proxy && !target.domestic
			result.Sites[i] = probeSite(target, useProxy)
		}(i, target)
	}
	wg.Wait()
	return result, nil
}

func localProxyAvailable() bool {
	conn, err := net.DialTimeout("tcp", "127.0.0.1:2080", 350*time.Millisecond)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

func probeSite(target siteTarget, useProxy bool) SiteProbe {
	via := "direct"
	transport := &http.Transport{
		TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12},
		DisableKeepAlives:     true,
		ResponseHeaderTimeout: 8 * time.Second,
	}
	if useProxy {
		via = "proxy"
		if proxyURL, err := url.Parse(localProxyURL); err == nil {
			transport.Proxy = http.ProxyURL(proxyURL)
		}
	}
	client := &http.Client{
		Timeout:   9 * time.Second,
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	start := time.Now()
	request, err := http.NewRequest(http.MethodGet, target.url, nil)
	if err != nil {
		return SiteProbe{Key: target.key, Name: target.name, Detail: err.Error(), Via: via}
	}
	request.Header.Set("User-Agent", "Mozilla/5.0 Causeway/0.1")
	request.Header.Set("Range", "bytes=0-1024")
	response, err := client.Do(request)
	latency := time.Since(start).Milliseconds()
	if err != nil {
		return SiteProbe{Key: target.key, Name: target.name, LatencyMS: latency, Detail: err.Error(), Via: via}
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
	ok := response.StatusCode > 0 && response.StatusCode < 500
	return SiteProbe{
		Key: target.key, Name: target.name, OK: ok, LatencyMS: latency,
		Detail: fmt.Sprintf("HTTP %d", response.StatusCode), Via: via,
	}
}
