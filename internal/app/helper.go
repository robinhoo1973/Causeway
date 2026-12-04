package app

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"

	"github.com/robinhoo1973/causeway/internal/core"
	"github.com/robinhoo1973/causeway/internal/platform"
)

type helperRequest struct {
	ID     uint64          `json:"id,omitempty"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
}

type helperResponse struct {
	ID     uint64          `json:"id,omitempty"`
	OK     bool            `json:"ok"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
	// Code and Field carry *Error across the pipe (see errors.go).
	Code  string `json:"code,omitempty"`
	Field string `json:"field,omitempty"`
}

// helperMaxLine bounds one request line. A longer line is answered with an
// error and skipped; it never ends the session.
const helperMaxLine = 4 << 20

// helperOrdered lists the methods that change configuration or system state.
// They run one at a time in arrival order, so "save then apply" is applied in
// that order. Everything else (status, probes, logs, rule downloads) runs
// concurrently and can never be stuck behind a slow request.
var helperOrdered = map[string]bool{
	"node.import": true, "node.save": true, "node.activate": true, "node.delete": true,
	"upstream.save": true, "split.save": true, "split.mode": true, "bridge.save": true, "section.save": true,
	"lan.save": true, "dns.save": true, "sources.save": true, "bridge.trust": true,
	"apply": true, "service.stop": true, "service.restart": true, "dns.restore": true,
	"network.reconcile": true, "network.pin": true, "network.unpin": true,
}

const helperParallel = 8

func ServeHelper() error {
	if !platform.IsElevated() {
		return fmt.Errorf("helper requires root")
	}
	service := New()
	return serveHelper(func(request helperRequest) (any, error) {
		return handleHelper(service, request)
	}, os.Stdin, os.Stdout)
}

type helperHandler func(helperRequest) (any, error)

// serveHelper answers newline-delimited JSON requests. Responses carry the
// request ID and may arrive out of order. On EOF it waits for every accepted
// request to finish before returning.
func serveHelper(handle helperHandler, in io.Reader, out io.Writer) error {
	reader := bufio.NewReaderSize(in, 64<<10)
	writer := bufio.NewWriter(out)
	var writeMu sync.Mutex
	var writeErr error
	respond := func(response helperResponse) {
		data, err := json.Marshal(response)
		if err != nil {
			data, _ = json.Marshal(helperResponse{ID: response.ID, Error: err.Error()})
		}
		writeMu.Lock()
		defer writeMu.Unlock()
		if writeErr != nil {
			return
		}
		if _, err := writer.Write(append(data, '\n')); err != nil {
			writeErr = err
			return
		}
		writeErr = writer.Flush()
	}
	var wg sync.WaitGroup
	ordered := make(chan helperRequest, 64)
	wg.Add(1)
	go func() {
		defer wg.Done()
		for request := range ordered {
			respond(runHelper(handle, request))
		}
	}()
	slots := make(chan struct{}, helperParallel)
	var readErr error
	for {
		line, tooLong, err := readHelperLine(reader, helperMaxLine)
		if tooLong {
			respond(helperResponse{Error: fmt.Sprintf("请求超过 %d 字节，已忽略", helperMaxLine), Code: CodeInvalid})
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				readErr = err
			}
			if len(line) == 0 {
				break
			}
		}
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			if err != nil {
				break
			}
			continue
		}
		var request helperRequest
		if err := json.Unmarshal(line, &request); err != nil {
			respond(helperResponse{Error: "请求无效: " + err.Error(), Code: CodeInvalid})
			continue
		}
		if helperOrdered[request.Method] {
			ordered <- request
			continue
		}
		slots <- struct{}{}
		wg.Add(1)
		go func(request helperRequest) {
			defer wg.Done()
			defer func() { <-slots }()
			respond(runHelper(handle, request))
		}(request)
	}
	close(ordered)
	wg.Wait()
	if readErr != nil {
		return readErr
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	return writeErr
}

// readHelperLine returns the next line without its newline. A line longer
// than max is consumed up to its newline and reported as tooLong with no data.
func readHelperLine(reader *bufio.Reader, max int) (line []byte, tooLong bool, err error) {
	for {
		chunk, err := reader.ReadSlice('\n')
		if !tooLong {
			if len(line)+len(chunk) > max+1 {
				tooLong, line = true, nil
			} else {
				line = append(line, chunk...)
			}
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if tooLong {
			return nil, true, err
		}
		return bytes.TrimSuffix(line, []byte{'\n'}), false, err
	}
}

// runHelper executes one request; a panic becomes an error response instead
// of taking the privileged backend down.
func runHelper(handle helperHandler, request helperRequest) (response helperResponse) {
	response.ID = request.ID
	defer func() {
		if recovered := recover(); recovered != nil {
			response = helperResponse{ID: request.ID, Error: fmt.Sprintf("后端内部错误（%s）: %v", request.Method, recovered), Code: CodeInternal}
		}
	}()
	result, err := handle(request)
	if err != nil {
		typed := asError(err)
		response.Error, response.Code, response.Field = typed.Message, typed.Code, typed.Field
		return response
	}
	response.OK = true
	if result != nil {
		data, err := json.Marshal(result)
		if err != nil {
			return helperResponse{ID: request.ID, Error: err.Error(), Code: CodeInternal}
		}
		response.Result = data
	}
	return response
}

// decodeParams decodes request parameters; malformed ones are CodeInvalid.
func decodeParams(request helperRequest, target any) error {
	if err := json.Unmarshal(request.Params, target); err != nil {
		return &Error{Code: CodeInvalid, Message: "请求参数无效（" + request.Method + "）: " + err.Error()}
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
		if err := decodeParams(request, &params); err != nil {
			return nil, err
		}
		return service.ImportNode(params.URL)
	case "node.save":
		var node core.Node
		if err := decodeParams(request, &node); err != nil {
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
		if err := decodeParams(request, &params); err != nil {
			return nil, err
		}
		return service.ActivateNode(params.Name)
	case "upstream.save":
		var params core.Upstream
		if err := decodeParams(request, &params); err != nil {
			return nil, err
		}
		return nil, service.SaveUpstream(params)
	case "split.save":
		var params core.SplitConfig
		if err := decodeParams(request, &params); err != nil {
			return nil, err
		}
		return nil, service.SaveSplit(params)
	case "bridge.save":
		var params core.BridgeConfig
		if err := decodeParams(request, &params); err != nil {
			return nil, err
		}
		return nil, service.SaveBridge(params)
	case "lan.save":
		var params core.LANGatewayConfig
		if err := decodeParams(request, &params); err != nil {
			return nil, err
		}
		return nil, service.SaveLANGateway(params)
	case "dns.save":
		var params core.DNSConfig
		if err := decodeParams(request, &params); err != nil {
			return nil, err
		}
		return nil, service.SaveDNS(params)
	case "sources.save":
		var params core.SourceConfig
		if err := decodeParams(request, &params); err != nil {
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
	case "split.mode":
		var params struct {
			Mode core.SplitMode `json:"mode"`
		}
		if err := decodeParams(request, &params); err != nil {
			return nil, err
		}
		return nil, service.SetSplitMode(params.Mode)
	case "network.pin":
		var params struct {
			Mode core.NetworkMode `json:"mode"`
		}
		if err := decodeParams(request, &params); err != nil {
			return nil, err
		}
		return nil, service.PinNetwork(params.Mode)
	case "network.unpin":
		return nil, service.UnpinNetwork()
	case "node.delete":
		var params struct {
			Name string `json:"name"`
		}
		if err := decodeParams(request, &params); err != nil {
			return nil, err
		}
		return nil, service.DeleteNode(params.Name)
	case "section.save":
		var params struct {
			Section  string          `json:"section"`
			Data     json.RawMessage `json:"data"`
			Revision string          `json:"revision"`
		}
		if err := decodeParams(request, &params); err != nil {
			return nil, err
		}
		return nil, service.SaveSection(params.Section, params.Data, params.Revision)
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
		if err := decodeParams(request, &params); err != nil {
			return nil, err
		}
		return nil, service.TrustNetwork(params.Mode)
	default:
		return nil, &Error{Code: CodeInvalid, Field: "method", Message: "unknown helper method: " + request.Method}
	}
}
