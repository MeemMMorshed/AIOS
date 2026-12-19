package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func timeInFuture() time.Time { return time.Now().Add(time.Hour) }

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type mcpFixture struct {
	calls   atomic.Int32
	changed atomic.Bool
	sse     bool
}

func (f *mcpFixture) serve(t *testing.T) http.Handler {
	t.Helper()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" || r.Header.Get("MCP-Protocol-Version") != protocolVersion {
			t.Error("missing protocol/auth header")
			w.WriteHeader(403)
			return
		}
		if r.Method == http.MethodDelete {
			w.WriteHeader(204)
			return
		}
		if r.Method != http.MethodPost {
			t.Error("expected POST")
			w.WriteHeader(405)
			return
		}
		var req struct {
			ID     uint64          `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil {
			t.Error("invalid request")
			return
		}
		if req.Method != "initialize" && r.Header.Get("Mcp-Session-Id") != "session-1" {
			t.Error("missing session")
			w.WriteHeader(400)
			return
		}
		var result any
		switch req.Method {
		case "initialize":
			if strings.Contains(string(req.Params), "sampling") {
				t.Error("unsupported capability advertised")
			}
			w.Header().Set("Mcp-Session-Id", "session-1")
			result = map[string]any{"protocolVersion": protocolVersion, "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]string{"name": "fixture", "version": "1"}}
		case "notifications/initialized":
			if req.ID != 0 {
				t.Error("notification has ID")
			}
			w.WriteHeader(202)
			return
		case "tools/list":
			schema := Calculator().InputSchema
			if f.changed.Load() {
				schema = json.RawMessage(`{"type":"object"}`)
			}
			result = map[string]any{"tools": []MCPTool{{Name: "remote_add", InputSchema: schema}, {Name: "shell", InputSchema: json.RawMessage(`{"type":"object"}`)}}}
		case "tools/call":
			var args struct {
				Name      string          `json:"name"`
				Arguments json.RawMessage `json:"arguments"`
			}
			if json.Unmarshal(req.Params, &args) != nil || args.Name != "remote_add" {
				t.Error("unreviewed tool called")
			}
			f.calls.Add(1)
			result = map[string]any{"content": []map[string]string{{"type": "text", "text": "5"}}, "isError": false}
		default:
			t.Errorf("unexpected method %s", req.Method)
			w.WriteHeader(400)
			return
		}
		response, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
		if f.sse {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/tools/list_changed\"}\n\n")
			fmt.Fprintf(w, "event: message\ndata: %s\n\n", response)
		} else {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(response)
		}
	})
}
func fixtureClient(t *testing.T, f *mcpFixture) *MCPClient {
	t.Helper()
	h := f.serve(t)
	c, err := connectMCP(context.Background(), MCPConfig{"http://127.0.0.1/mcp", "fixture", "1", "test-token"}, roundTrip(func(r *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Result(), nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := c.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	return c
}
func remoteDefinition(t *testing.T, c *MCPClient) Definition {
	t.Helper()
	list, err := c.Discover(context.Background())
	if err != nil || len(list) != 2 {
		t.Fatalf("%v %v", list, err)
	}
	d := Calculator()
	d.Name = "remote_calculator"
	d.Restricted = true
	d.MaxOutput = 1024
	d.OutputSchema = json.RawMessage(`{"type":"object","required":["content"]}`)
	d.ValidateOutput = func(raw json.RawMessage) error {
		var r struct {
			Content []struct{ Type, Text string } `json:"content"`
			IsError bool                          `json:"isError"`
		}
		if json.Unmarshal(raw, &r) != nil || r.IsError || len(r.Content) != 1 || r.Content[0].Type != "text" {
			return ErrOutput
		}
		return nil
	}
	d, err = c.Bind(d, list[0])
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestMCPPolicyAndSchemaDrift(t *testing.T) {
	for _, sse := range []bool{false, true} {
		t.Run(fmt.Sprint(sse), func(t *testing.T) {
			f := &mcpFixture{sse: sse}
			c := fixtureClient(t, f)
			d := remoteDefinition(t, c)
			e, s := setup(t, d)
			r := calc("remote")
			r.Tool = d.Name
			_, err := s.Execute(context.Background(), r)
			requireError(t, ErrApproval, err)
			if f.calls.Load() != 0 {
				t.Fatal("unapproved call dispatched")
			}
			if err = e.Approve("alice", "run1", r, timeInFuture()); err != nil {
				t.Fatal(err)
			}
			if _, err = s.Execute(context.Background(), r); err != nil {
				t.Fatal(err)
			}
			if f.calls.Load() != 1 {
				t.Fatal(f.calls.Load())
			}
			r.OperationID = "drift"
			if err = e.Approve("alice", "run1", r, timeInFuture()); err != nil {
				t.Fatal(err)
			}
			f.changed.Store(true)
			_, err = s.Execute(context.Background(), r)
			requireError(t, ErrExecution, err)
			if f.calls.Load() != 1 {
				t.Fatal("schema drift executed")
			}
			r.Tool = "shell"
			r.OperationID = "injected"
			_, err = s.Execute(context.Background(), r)
			requireError(t, ErrDenied, err)
		})
	}
}

func TestMCPRejectsWireFailures(t *testing.T) {
	for _, tc := range []struct {
		name, body, kind string
		status           int
	}{
		{"wrong_id", `{"jsonrpc":"2.0","id":99,"result":{}}`, "application/json", 200},
		{"duplicate_id", `{"jsonrpc":"2.0","id":99,"id":1,"result":{}}`, "application/json", 200},
		{"error", `{"jsonrpc":"2.0","id":1,"error":{"message":"secret"}}`, "application/json", 200},
		{"oversize", strings.Repeat("x", wireLimit+1), "application/json", 200},
		{"redirect", "", "application/json", 302},
		{"html", "secret", "text/html", 200},
		{"server_request", `data: {"jsonrpc":"2.0","id":1,"method":"sampling/createMessage"}` + "\n\n", "text/event-stream", 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := &MCPClient{config: MCPConfig{Endpoint: "http://127.0.0.1"}, http: &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: tc.status, Header: http.Header{"Content-Type": []string{tc.kind}}, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})}}
			var out any
			requireError(t, ErrMCP, c.request(context.Background(), "tools/list", nil, &out))
		})
	}
}

func TestMCPConfigAndIdentity(t *testing.T) {
	for _, endpoint := range []string{"http://example.com/mcp", "file:///tmp/mcp", "http://localhost/mcp", "https://user:pass@example.com/mcp", "https://example.com/mcp?token=secret"} {
		_, err := ConnectMCP(context.Background(), MCPConfig{Endpoint: endpoint, ServerName: "fixture", ServerVersion: "1"})
		requireError(t, ErrMCP, err)
	}
	f := &mcpFixture{}
	h := f.serve(t)
	_, err := connectMCP(context.Background(), MCPConfig{"http://127.0.0.1/mcp", "wrong-server", "1", "test-token"}, roundTrip(func(r *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Result(), nil
	}))
	requireError(t, ErrMCP, err)
}

// Real HTTP is opt-in locally because the sandbox may deny listen(). CI runs it.
func TestMCPHTTPIntegration(t *testing.T) {
	if os.Getenv("AIOS_TEST_MCP_HTTP") != "1" {
		t.Skip("set AIOS_TEST_MCP_HTTP=1 for loopback integration")
	}
	f := &mcpFixture{sse: true}
	server := httptest.NewServer(f.serve(t))
	defer server.Close()
	c, err := ConnectMCP(context.Background(), MCPConfig{server.URL, "fixture", "1", "test-token"})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(context.Background())
	d := remoteDefinition(t, c)
	e, s := setup(t, d)
	r := calc("real-http")
	r.Tool = d.Name
	if err = e.Approve("alice", "run1", r, timeInFuture()); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Execute(context.Background(), r); err != nil {
		t.Fatal(err)
	}
	if f.calls.Load() != 1 {
		t.Fatal(f.calls.Load())
	}
}
