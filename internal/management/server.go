// Package management serves a local operator console over the runtime's domain API.
package management

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	goruntime "runtime"
	"strconv"
	"strings"
	"time"

	"github.com/MeemMMorshed/AIOS/benchmarks"
	"github.com/MeemMMorshed/AIOS/internal/process"
	"github.com/MeemMMorshed/AIOS/internal/runtime"
	"github.com/MeemMMorshed/AIOS/internal/telemetry"
)

type Config struct{ Host, MetricsHost, Token, MetricsToken, StaticDir string }
type Server struct {
	runtime  *runtime.Runtime
	hub      *telemetry.Hub
	programs *Programs
	cfg      Config
	handler  http.Handler
}
type Run struct {
	PauseRequested  bool          `json:"pause_requested"`
	CancelRequested bool          `json:"cancel_requested"`
	ID              string        `json:"run_id"`
	AgentID         string        `json:"agent_id"`
	Name            string        `json:"name"`
	Kind            string        `json:"kind"`
	State           process.State `json:"state"`
	Priority        int           `json:"priority"`
	Step            uint64        `json:"step"`
	Version         uint64        `json:"version"`
	Created         time.Time     `json:"created_at"`
	Failure         string        `json:"failure_code,omitempty"`
	Tokens          *int64        `json:"tokens"`
	Cost            *int64        `json:"cost_units"`
	Permissions     []string      `json:"tool_permissions"`
	Approval        bool          `json:"approval_pending"`
}

func New(r *runtime.Runtime, h *telemetry.Hub, p *Programs, cfg Config) (*Server, error) {
	if r == nil || h == nil || p == nil || len(cfg.Token) < 32 || len(cfg.MetricsToken) < 32 || cfg.Host == "" {
		return nil, errors.New("runtime, telemetry, programs, host and 32-byte credentials required")
	}
	s := &Server{runtime: r, hub: h, programs: p, cfg: cfg}
	data, err := benchmarks.Summaries()
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { respond(w, 200, map[string]string{"status": "ready"}) })
	mux.HandleFunc("GET /api/state", s.state)
	mux.HandleFunc("POST /api/runs", s.register)
	mux.HandleFunc("POST /api/runs/{id}/control", s.control)
	mux.HandleFunc("GET /api/runs/{id}/history", s.history)
	mux.HandleFunc("GET /api/runs/{id}/traces", func(w http.ResponseWriter, r *http.Request) {
		if _, err := s.runtime.Status(r.PathValue("id")); err != nil {
			s.fail(w, err)
			return
		}
		respond(w, 200, map[string]any{"spans": h.Spans(r.PathValue("id")), "evicted": h.Totals().Evicted})
	})
	mux.HandleFunc("POST /api/policy", s.policy)
	mux.HandleFunc("GET /api/benchmarks", func(w http.ResponseWriter, r *http.Request) {
		respond(w, 200, map[string]any{"source": "5e938845486343ebb75ffceeae844a3c2bbfceb3", "dataset": "synthetic-v1", "recorded": "2026-12-21", "observations": data})
	})
	mux.Handle("GET /metrics", h.Handler())
	apiSlots := make(chan struct{}, 16)
	for _, file := range []string{"index.html", "app.js", "app.css"} {
		file := file
		route := "/" + file
		if file == "index.html" {
			route = "/{$}"
		}
		mux.HandleFunc("GET "+route, func(w http.ResponseWriter, r *http.Request) { http.ServeFile(w, r, filepath.Join(cfg.StaticDir, file)) })
	}
	s.handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
		if r.Host != cfg.Host && !(r.URL.Path == "/metrics" && cfg.MetricsHost != "" && r.Host == cfg.MetricsHost) {
			respond(w, 403, map[string]string{"error": "host denied"})
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+cfg.Host {
			respond(w, 403, map[string]string{"error": "origin denied"})
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/metrics" {
			token := cfg.Token
			if r.URL.Path == "/metrics" {
				token = cfg.MetricsToken
			}
			auth := r.Header.Values("Authorization")
			if len(auth) != 1 || subtle.ConstantTimeCompare([]byte(auth[0]), []byte("Bearer "+token)) != 1 {
				h.Event("permission_denied")
				respond(w, 401, map[string]string{"error": "operator credential required"})
				return
			}
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			select {
			case apiSlots <- struct{}{}:
				defer func() { <-apiSlots }()
			default:
				respond(w, 429, map[string]string{"error": "management capacity reached"})
				return
			}
		}
		mux.ServeHTTP(w, r)
	})
	return s, nil
}
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.handler.ServeHTTP(w, r) }
func respond(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if strings.Split(r.Header.Get("Content-Type"), ";")[0] != "application/json" {
		respond(w, 415, map[string]string{"error": "JSON required"})
		return false
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(v); err != nil {
		respond(w, 400, map[string]string{"error": "invalid request"})
		return false
	}
	var extra any
	if decoder.Decode(&extra) != io.EOF {
		respond(w, 400, map[string]string{"error": "one JSON value required"})
		return false
	}
	return true
}
func (s *Server) fail(w http.ResponseWriter, err error) {
	status, message := 409, "operation conflicts with current state"
	switch {
	case errors.Is(err, process.ErrNotFound):
		status, message = 404, "run not found"
	case errors.Is(err, runtime.ErrClosed):
		status, message = 503, "runtime closing"
	case errors.Is(err, runtime.ErrQueueFull), errors.Is(err, process.ErrCapacity):
		status, message = 429, "runtime capacity reached"
	}
	respond(w, status, map[string]string{"error": message})
}
func (s *Server) view(a process.ACB) Run {
	r := Run{ID: a.RunID, AgentID: a.AgentID, Name: a.Name, Kind: a.Type, State: a.State, Priority: a.Priority, Step: a.Step, Version: a.Version, Created: a.CreatedAt, Permissions: []string{}}
	r.PauseRequested, r.CancelRequested = a.PauseRequested, a.CancelRequested
	if a.Failure != nil {
		r.Failure = a.Failure.Code
	}
	if a.Type == "calculator" {
		r.Permissions = []string{"calculator (approval required)"}
		r.Approval = a.State == process.Waiting
	}
	if account, ok := s.programs.Inference.Account(a.AgentID); ok {
		tokens := a.TokenBudget - account.RemainingTokens
		cost := a.FinancialBudgetMicros - account.RemainingCost
		r.Tokens = &tokens
		r.Cost = &cost
	}
	return r
}
func (s *Server) state(w http.ResponseWriter, r *http.Request) {
	var mem goruntime.MemStats
	goruntime.ReadMemStats(&mem)
	rows := []Run{}
	for _, a := range s.runtime.List(false) {
		rows = append(rows, s.view(a))
	}
	respond(w, 200, map[string]any{"runs": rows, "stats": s.runtime.Stats(), "policy": s.runtime.Policy(), "telemetry": s.hub.Totals(), "system": map[string]any{"heap_bytes": mem.HeapAlloc, "goroutines": goruntime.NumGoroutine()}, "scope": "in-memory operator runtime", "inference_mode": "synthetic", "durable_store": false, "sampled_at": time.Now().UTC()})
}
func (s *Server) register(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name     string `json:"name"`
		Kind     string `json:"kind"`
		Priority int    `json:"priority"`
	}
	if !decode(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.Name) == "" || len(req.Name) > 128 || req.Priority < 0 || req.Priority > 9 {
		respond(w, 400, map[string]string{"error": "name and priority 0..9 required"})
		return
	}
	switch req.Kind {
	case "mock", "waiting", "inference", "calculator":
	default:
		respond(w, 400, map[string]string{"error": "unsupported program"})
		return
	}
	a, err := s.runtime.Register(process.Spec{Name: req.Name, Type: req.Kind, Priority: req.Priority, TokenBudget: 100, EstimatedTokens: 1})
	if err != nil {
		s.fail(w, err)
		return
	}
	if req.Kind == "calculator" {
		if err = s.programs.Tools.SetGrants(a.AgentID, []string{"calculator"}); err != nil {
			s.fail(w, err)
			return
		}
	}
	respond(w, 201, s.view(a))
}
func (s *Server) control(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Action   string `json:"action"`
		Priority int    `json:"priority"`
	}
	if !decode(w, r, &req) {
		return
	}
	id := r.PathValue("id")
	var a process.ACB
	var err error
	switch req.Action {
	case "start":
		a, err = s.runtime.Start(id)
	case "pause":
		a, err = s.runtime.Pause(id)
	case "resume":
		a, err = s.runtime.Resume(id)
	case "cancel":
		a, err = s.runtime.Cancel(id)
	case "wake":
		a, err = s.runtime.Wake(id)
	case "priority":
		if req.Priority < 0 || req.Priority > 9 {
			respond(w, 400, map[string]string{"error": "priority must be 0..9"})
			return
		}
		a, err = s.runtime.SetPriority(id, req.Priority)
	case "approve":
		a, err = s.runtime.Status(id)
		if err == nil {
			if a.Type != "calculator" || a.State != process.Waiting {
				err = process.ErrTransition
			} else {
				err = s.programs.Tools.Approve(a.AgentID, a.RunID, calculation(), time.Now().Add(time.Minute))
				if err == nil {
					a, err = s.runtime.Wake(id)
				}
			}
		}
	default:
		respond(w, 400, map[string]string{"error": "unknown control"})
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	respond(w, 200, s.view(a))
}
func (s *Server) history(w http.ResponseWriter, r *http.Request) {
	var after uint64
	var err error
	if raw := r.URL.Query().Get("after"); raw != "" {
		after, err = strconv.ParseUint(raw, 10, 64)
		if err != nil {
			respond(w, 400, map[string]string{"error": "invalid cursor"})
			return
		}
	}
	page, err := s.runtime.History(r.PathValue("id"), after, 100)
	if err != nil {
		s.fail(w, err)
		return
	}
	respond(w, 200, page)
}
func (s *Server) policy(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Policy string `json:"policy"`
	}
	if !decode(w, r, &req) {
		return
	}
	switch req.Policy {
	case "fcfs", "rr", "priority", "token":
	default:
		respond(w, 400, map[string]string{"error": "unknown policy"})
		return
	}
	if err := s.runtime.SetPolicy(req.Policy); err != nil {
		s.fail(w, err)
		return
	}
	respond(w, 200, map[string]string{"policy": s.runtime.Policy()})
}
