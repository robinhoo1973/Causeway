package app

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/robinhoo1973/causeway/internal/core"
	"github.com/robinhoo1973/causeway/internal/platform"
)

type helperRequest struct {
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
}

type helperResponse struct {
	OK     bool            `json:"ok"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
}

func ServeHelper() error {
	if !platform.IsElevated() {
		return fmt.Errorf("helper requires root")
	}
	service := New()
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 64*1024), 4<<20)
	writer := bufio.NewWriter(os.Stdout)
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(strings.TrimSpace(string(line))) == 0 {
			continue
		}
		var request helperRequest
		response := helperResponse{}
		if err := json.Unmarshal(line, &request); err != nil {
			response.Error = err.Error()
		} else {
			result, err := handleHelper(service, request)
			if err != nil {
				response.Error = err.Error()
			} else {
				response.OK = true
				if result != nil {
					data, err := json.Marshal(result)
					if err != nil {
						response.OK = false
						response.Error = err.Error()
					} else {
						response.Result = data
					}
				}
			}
		}
		data, err := json.Marshal(response)
		if err != nil {
			return err
		}
		if _, err := writer.Write(append(data, '\n')); err != nil {
			return err
		}
		if err := writer.Flush(); err != nil {
			return err
		}
	}
	if err := scanner.Err(); err != nil && err != io.EOF {
		return err
	}
	return nil
}

func handleHelper(service *Service, request helperRequest) (any, error) {
	switch request.Method {
	case "status":
		return service.Status(), nil
	case "node.import":
		var params struct {
			URL string `json:"url"`
		}
		if err := json.Unmarshal(request.Params, &params); err != nil {
			return nil, err
		}
		return service.ImportNode(params.URL)
	case "node.save":
		var node core.Node
		if err := json.Unmarshal(request.Params, &node); err != nil {
			return nil, err
		}
		return service.SaveNode(node)
	case "node.test":
		return service.TestNode()
	case "nodes.list":
		return service.Nodes(), nil
	case "node.activate":
		var params struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal(request.Params, &params); err != nil {
			return nil, err
		}
		return service.ActivateNode(params.Name)
	case "upstream.save":
		var params core.Upstream
		if err := json.Unmarshal(request.Params, &params); err != nil {
			return nil, err
		}
		return nil, service.SaveUpstream(params)
	case "split.save":
		var params core.SplitConfig
		if err := json.Unmarshal(request.Params, &params); err != nil {
			return nil, err
		}
		return nil, service.SaveSplit(params)
	case "bridge.save":
		var params core.BridgeConfig
		if err := json.Unmarshal(request.Params, &params); err != nil {
			return nil, err
		}
		return nil, service.SaveBridge(params)
	case "lan.save":
		var params core.LANGatewayConfig
		if err := json.Unmarshal(request.Params, &params); err != nil {
			return nil, err
		}
		return nil, service.SaveLANGateway(params)
	case "dns.save":
		var params core.DNSConfig
		if err := json.Unmarshal(request.Params, &params); err != nil {
			return nil, err
		}
		return nil, service.SaveDNS(params)
	case "sources.save":
		var params core.SourceConfig
		if err := json.Unmarshal(request.Params, &params); err != nil {
			return nil, err
		}
		return nil, service.SaveSources(params)
	case "sources.refresh":
		message, err := service.RefreshSources()
		if err != nil {
			return message, err
		}
		return message, nil
	case "apply":
		return service.Apply()
	case "service.stop":
		return nil, service.StopService()
	case "service.restart":
		var params struct {
			Name string `json:"name"`
		}
		_ = json.Unmarshal(request.Params, &params)
		return nil, service.RestartService(params.Name)
	case "logs":
		var params struct {
			Lines int `json:"lines"`
		}
		_ = json.Unmarshal(request.Params, &params)
		return service.Logs(params.Lines)
	case "network.reconcile":
		return service.ReconcileNetwork()
	case "upstream.probe":
		return service.ProbeUpstream()
	case "sites.probe":
		return service.ProbeSites()
	case "dns.leak":
		return service.DNSLeakTest()
	case "dns.restore":
		return service.RestoreDNS()
	case "bridge.trust":
		var params struct {
			Mode core.NetworkMode `json:"mode"`
		}
		if err := json.Unmarshal(request.Params, &params); err != nil {
			return nil, err
		}
		return nil, service.TrustNetwork(params.Mode)
	default:
		return nil, fmt.Errorf("unknown helper method: %s", request.Method)
	}
}
