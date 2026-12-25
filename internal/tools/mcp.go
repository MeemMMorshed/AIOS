package tools

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go.opentelemetry.io/otel/propagation"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"
)

const protocolVersion = "2025-11-25"
const wireLimit = 1024 * 1024

var ErrMCP = errors.New("MCP protocol, transport, or reviewed schema mismatch")

// MCPConfig is supplied by trusted host configuration, never by model arguments.
// HTTP is limited to literal loopback; remote endpoints require HTTPS. OAuth,
// subprocess transports, sampling, elicitation and asynchronous tasks are not offered.
type MCPConfig struct{ Endpoint, ServerName, ServerVersion, BearerToken string }
type MCPClient struct {
	config  MCPConfig
	http    *http.Client
	session string
	next    atomic.Uint64
}

type MCPTool struct {
	Name         string          `json:"name"`
	InputSchema  json.RawMessage `json:"inputSchema"`
	OutputSchema json.RawMessage `json:"outputSchema,omitempty"`
}

func ConnectMCP(ctx context.Context, cfg MCPConfig) (*MCPClient, error) {
	return connectMCP(ctx, cfg, nil)
}

func connectMCP(ctx context.Context, cfg MCPConfig, transport http.RoundTripper) (*MCPClient, error) {
	u, err := url.Parse(cfg.Endpoint)
	if err != nil || u.Host == "" || u.User != nil || u.Fragment != "" || u.RawQuery != "" || cfg.ServerName == "" || cfg.ServerVersion == "" {
		return nil, ErrMCP
	}
	if u.Scheme != "https" {
		ip := net.ParseIP(u.Hostname())
		if u.Scheme != "http" || ip == nil || !ip.IsLoopback() {
			return nil, ErrMCP
		}
	}
	if transport == nil {
		t := http.DefaultTransport.(*http.Transport).Clone()
		t.Proxy = nil
		transport = t
	}
	c := &MCPClient{config: cfg, http: &http.Client{Transport: transport, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	var result struct {
		Protocol     string `json:"protocolVersion"`
		Capabilities struct {
			Tools json.RawMessage `json:"tools"`
		} `json:"capabilities"`
		Server struct{ Name, Version string } `json:"serverInfo"`
	}
	err = c.request(ctx, "initialize", map[string]any{"protocolVersion": protocolVersion, "capabilities": map[string]any{}, "clientInfo": map[string]string{"name": "aios", "version": "1"}}, &result)
	if err != nil || result.Protocol != protocolVersion || result.Server.Name != cfg.ServerName || result.Server.Version != cfg.ServerVersion || len(result.Capabilities.Tools) == 0 || string(result.Capabilities.Tools) == "null" {
		c.http.CloseIdleConnections()
		return nil, ErrMCP
	}
	if err = c.request(ctx, "notifications/initialized", map[string]any{}, nil); err != nil {
		c.http.CloseIdleConnections()
		return nil, err
	}
	return c, nil
}

// Close releases the optional server session; 405 means server-managed expiry.
func (c *MCPClient) Close(ctx context.Context) error {
	defer c.http.CloseIdleConnections()
	if c.session == "" {
		return nil
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodDelete, c.config.Endpoint, nil)
	if err != nil {
		return ErrMCP
	}
	c.headers(r)
	resp, err := c.http.Do(r)
	if err != nil {
		return ErrMCP
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusAccepted && resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusMethodNotAllowed {
		return ErrMCP
	}
	return nil
}

func (c *MCPClient) headers(r *http.Request) {
	propagation.TraceContext{}.Inject(r.Context(), propagation.HeaderCarrier(r.Header))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	r.Header.Set("MCP-Protocol-Version", protocolVersion)
	if c.session != "" {
		r.Header.Set("Mcp-Session-Id", c.session)
	}
	if c.config.BearerToken != "" {
		r.Header.Set("Authorization", "Bearer "+c.config.BearerToken)
	}
}

func (c *MCPClient) request(ctx context.Context, method string, params any, target any) error {
	id := c.next.Add(1)
	message := map[string]any{"jsonrpc": "2.0", "method": method, "params": params}
	if target != nil {
		message["id"] = id
	}
	body, err := json.Marshal(message)
	if err != nil {
		return ErrMCP
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, c.config.Endpoint, bytes.NewReader(body))
	if err != nil {
		return ErrMCP
	}
	c.headers(r)
	resp, err := c.http.Do(r)
	if err != nil {
		return ErrMCP
	}
	defer resp.Body.Close()
	if target == nil {
		if resp.StatusCode != http.StatusAccepted {
			return ErrMCP
		}
		return nil
	}
	if resp.StatusCode != http.StatusOK {
		return ErrMCP
	}
	if method == "initialize" {
		session := resp.Header.Get("Mcp-Session-Id")
		if len(session) > 256 {
			return ErrMCP
		}
		for _, v := range session {
			if v < 0x21 || v > 0x7e {
				return ErrMCP
			}
		}
		c.session = session
	}
	contentType, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	limited := &io.LimitedReader{R: resp.Body, N: wireLimit + 1}
	if contentType == "application/json" {
		b, err := io.ReadAll(limited)
		if err != nil || len(b) > wireLimit {
			return ErrMCP
		}
		found, err := response(b, id, target)
		if !found || err != nil {
			return ErrMCP
		}
		return nil
	}
	if contentType != "text/event-stream" {
		return ErrMCP
	}
	scanner := bufio.NewScanner(limited)
	scanner.Buffer(make([]byte, 4096), wireLimit)
	var data []byte
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" && len(data) > 0 {
			found, err := response(data, id, target)
			if err != nil {
				return err
			}
			if found {
				return nil
			}
			data = nil
		} else if strings.HasPrefix(line, "data:") {
			data = append(data, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " ")...)
			data = append(data, '\n')
		}
		if limited.N <= 0 {
			return ErrMCP
		}
	}
	return ErrMCP
}

func response(b []byte, id uint64, target any) (bool, error) {
	// Reject ambiguous duplicate keys before interpreting routing or schema metadata.
	decoder := json.NewDecoder(bytes.NewReader(b))
	if uniqueValue(decoder, 0) != nil {
		return false, ErrMCP
	}
	if _, err := decoder.Token(); err != io.EOF {
		return false, ErrMCP
	}
	var envelope struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      *uint64         `json:"id"`
		Method  string          `json:"method"`
		Result  json.RawMessage `json:"result"`
		Error   json.RawMessage `json:"error"`
	}
	if json.Unmarshal(b, &envelope) != nil || envelope.JSONRPC != "2.0" {
		return false, ErrMCP
	}
	if envelope.ID == nil && strings.HasPrefix(envelope.Method, "notifications/") {
		return false, nil
	}
	if envelope.ID == nil || *envelope.ID != id || envelope.Method != "" || len(envelope.Error) > 0 || len(envelope.Result) == 0 {
		return false, ErrMCP
	}
	if json.Unmarshal(envelope.Result, target) != nil {
		return false, ErrMCP
	}
	return true, nil
}

// Discover is host-only. Discovery never adds grants or installs executable tools.
func (c *MCPClient) Discover(ctx context.Context) ([]MCPTool, error) {
	var all []MCPTool
	cursor := ""
	seen := map[string]bool{}
	names := map[string]bool{}
	for page := 0; page < 16; page++ {
		params := map[string]string{}
		if cursor != "" {
			params["cursor"] = cursor
		}
		var result struct {
			Tools []MCPTool `json:"tools"`
			Next  string    `json:"nextCursor"`
		}
		if err := c.request(ctx, "tools/list", params, &result); err != nil {
			return nil, err
		}
		for _, t := range result.Tools {
			if t.Name == "" || names[t.Name] || !json.Valid(t.InputSchema) {
				return nil, ErrMCP
			}
			names[t.Name] = true
			all = append(all, t)
		}
		if len(all) > 256 {
			return nil, ErrMCP
		}
		if result.Next == "" {
			return all, nil
		}
		if seen[result.Next] {
			return nil, ErrMCP
		}
		seen[result.Next] = true
		cursor = result.Next
	}
	return nil, ErrMCP
}

func sameJSON(a, b json.RawMessage) bool {
	if len(a) == 0 || len(b) == 0 {
		return len(a) == len(b)
	}
	var x, y any
	// UseNumber avoids rounding schema numeric bounds.
	d := json.NewDecoder(bytes.NewReader(a))
	d.UseNumber()
	if d.Decode(&x) != nil {
		return false
	}
	d = json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	if d.Decode(&y) != nil {
		return false
	}
	xb, _ := json.Marshal(x)
	yb, _ := json.Marshal(y)
	return bytes.Equal(xb, yb)
}

// Bind pins a reviewed descriptor and host validators. It does not trust remote
// annotations, descriptions or instructions. Metadata is checked again before each
// call; a server changing behavior after inspection remains a server trust risk.
// ValidateOutput validates the full MCP result envelope (including structuredContent).
func (c *MCPClient) Bind(d Definition, reviewed MCPTool) (Definition, error) {
	if reviewed.Name == "" || !sameJSON(d.InputSchema, reviewed.InputSchema) || d.Validate == nil || d.ValidateOutput == nil {
		return Definition{}, ErrMCP
	}
	reviewed.InputSchema = append(json.RawMessage(nil), reviewed.InputSchema...)
	reviewed.OutputSchema = append(json.RawMessage(nil), reviewed.OutputSchema...)
	d.Resource = fmt.Sprintf("%s#%s@%s/%s", c.config.Endpoint, c.config.ServerName, c.config.ServerVersion, reviewed.Name)
	d.Execute = func(ctx context.Context, args json.RawMessage) (json.RawMessage, error) {
		list, err := c.Discover(ctx)
		if err != nil {
			return nil, err
		}
		matched := false
		for _, t := range list {
			if t.Name == reviewed.Name {
				matched = sameJSON(t.InputSchema, reviewed.InputSchema) && sameJSON(t.OutputSchema, reviewed.OutputSchema)
			}
		}
		if !matched {
			return nil, ErrMCP
		}
		var result json.RawMessage
		if err := c.request(ctx, "tools/call", map[string]any{"name": reviewed.Name, "arguments": args}, &result); err != nil {
			return nil, err
		}
		var status struct {
			IsError bool              `json:"isError"`
			Content []json.RawMessage `json:"content"`
		}
		if json.Unmarshal(result, &status) != nil || status.IsError || status.Content == nil {
			return nil, ErrMCP
		}
		return result, nil
	}
	return d, nil
}
