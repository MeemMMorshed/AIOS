package management

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/MeemMMorshed/AIOS/internal/config"
	"github.com/MeemMMorshed/AIOS/internal/runtime"
	"github.com/MeemMMorshed/AIOS/internal/telemetry"
)

const operatorToken = "operator-test-token-at-least-32-bytes"
const metricsToken = "metrics-test-token-at-least-32-bytes"

func setup(t *testing.T) *Server {
	t.Helper()
	h := telemetry.New(nil, nil)
	p, err := NewPrograms()
	if err != nil {
		t.Fatal(err)
	}
	r, err := runtime.NewObserved(config.Defaults(), p, h)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Shutdown(context.Background()); _ = h.Close(context.Background()) })
	s, err := New(r, h, p, Config{Host: "127.0.0.1:7400", Token: operatorToken, MetricsToken: metricsToken, StaticDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	return s
}
func call(s *Server, method, path, body, token string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://127.0.0.1:7400"+path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}
func TestAuthorityAndRequestBounds(t *testing.T) {
	s := setup(t)
	for _, c := range []struct {
		method, path, body, token string
		want                      int
	}{
		{"GET", "/api/state", "", "", 401}, {"GET", "/metrics", "", operatorToken, 401}, {"GET", "/api/state", "", metricsToken, 401}, {"GET", "/metrics", "", metricsToken, 200},
		{"POST", "/api/runs", `{"name":"x","kind":"shell"}`, operatorToken, 400}, {"POST", "/api/runs", `{"name":"x","kind":"mock","permissions":["shell"]}`, operatorToken, 400},
		{"POST", "/api/runs", strings.Repeat(" ", 5000), operatorToken, 400}, {"POST", "/api/runs", `{} {}`, operatorToken, 400},
		{"GET", "/api/state?token=" + operatorToken, "", "", 401},
	} {
		if w := call(s, c.method, c.path, c.body, c.token); w.Code != c.want {
			t.Fatal(c.path, w.Code, w.Body.String())
		}
	}
	for _, host := range []string{"evil.test:7400", "127.0.0.1:7400"} {
		r := httptest.NewRequest("POST", "http://"+host+"/api/runs", strings.NewReader(`{}`))
		r.Header.Set("Authorization", "Bearer "+operatorToken)
		r.Header.Set("Origin", "https://evil.test")
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != 403 {
			t.Fatal(w.Code)
		}
	}
}
func TestApprovalAndLiveHistory(t *testing.T) {
	s := setup(t)
	w := call(s, "POST", "/api/runs", `{"name":"review","kind":"calculator","priority":3}`, operatorToken)
	if w.Code != 201 {
		t.Fatal(w.Body.String())
	}
	var run Run
	if err := json.Unmarshal(w.Body.Bytes(), &run); err != nil {
		t.Fatal(err)
	}
	path := "/api/runs/" + run.ID + "/control"
	if w = call(s, "POST", path, `{"action":"start"}`, operatorToken); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	deadline := time.Now().Add(time.Second)
	for {
		a, _ := s.runtime.Status(run.ID)
		if string(a.State) == "Waiting" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("never waited")
		}
		time.Sleep(time.Millisecond)
	}
	if w = call(s, "POST", path, `{"action":"approve"}`, operatorToken); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, err := s.runtime.Wait(ctx, run.ID); err != nil {
		t.Fatal(err)
	}
	if w = call(s, "GET", "/api/runs/"+run.ID+"/history", "", operatorToken); w.Code != 200 || !strings.Contains(w.Body.String(), "Completed") {
		t.Fatal(w.Body.String())
	}
	if w = call(s, "POST", path, `{"action":"approve"}`, operatorToken); w.Code != 409 {
		t.Fatal("terminal approval", w.Code)
	}
	if w = call(s, "GET", "/api/state", "", operatorToken); strings.Contains(w.Body.String(), "Arguments") {
		t.Fatal("private arguments exposed")
	}
	if w = call(s, "GET", "/api/benchmarks", "", operatorToken); w.Code != 200 || !strings.Contains(w.Body.String(), "synthetic-v1") {
		t.Fatal(w.Code)
	}
}
func TestPolicyChangeRequiresIdleDispatch(t *testing.T) {
	s := setup(t)
	w := call(s, "POST", "/api/runs", `{"name":"slow","kind":"mock"}`, operatorToken)
	var run Run
	_ = json.Unmarshal(w.Body.Bytes(), &run)
	_ = call(s, "POST", "/api/runs/"+run.ID+"/control", `{"action":"start"}`, operatorToken)
	if w = call(s, "POST", "/api/policy", `{"policy":"rr"}`, operatorToken); w.Code != http.StatusConflict {
		t.Fatal(w.Code)
	}
}

func TestInternalMetricsAuthorityCannotControlRuntime(t *testing.T) {
	s := setup(t)
	cfg := s.cfg
	cfg.MetricsHost = "aios:7400"
	internal, err := New(s.runtime, s.hub, s.programs, cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		path, token, origin string
		want                int
	}{
		{"/metrics", metricsToken, "", 200},
		{"/metrics", operatorToken, "", 401},
		{"/api/state", operatorToken, "", 403},
		{"/healthz", "", "", 403},
		{"/", "", "", 403},
		{"/metrics", metricsToken, "http://aios:7400", 403},
	} {
		r := httptest.NewRequest("GET", "http://aios:7400"+c.path, nil)
		r.Header.Set("Authorization", "Bearer "+c.token)
		r.Header.Set("Origin", c.origin)
		w := httptest.NewRecorder()
		internal.ServeHTTP(w, r)
		if w.Code != c.want {
			t.Fatalf("%s: got %d want %d", c.path, w.Code, c.want)
		}
	}
	if w := call(s, "GET", "/healthz", "", ""); w.Code != 200 {
		t.Fatal(w.Code)
	}
}
