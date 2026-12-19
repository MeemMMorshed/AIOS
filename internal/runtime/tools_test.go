package runtime

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/MeemMMorshed/AIOS/internal/config"
	"github.com/MeemMMorshed/AIOS/internal/process"
	"github.com/MeemMMorshed/AIOS/internal/tools"
)

func TestToolApprovalWaitWakeAndIdentity(t *testing.T) {
	d := tools.Calculator()
	d.Restricted = true
	e, err := tools.New([]tools.Definition{d}, 1, 100)
	if err != nil {
		t.Fatal(err)
	}
	request := tools.Request{OperationID: "sum", Tool: "calculator", Arguments: json.RawMessage(`{"operation":"add","a":2,"b":3}`)}
	step := ToolStep{Executor: e, Prepare: func(process.ACB) (tools.Request, error) { return request, nil }, Accept: func(_ context.Context, _ process.ACB, out json.RawMessage) (process.Result, error) {
		if string(out) != `{"value":5}` {
			t.Errorf("%s", out)
		}
		return process.Result{Next: process.Completed}, nil
	}}
	cfg := config.Defaults()
	cfg.Workers = 1
	r := newRuntime(t, cfg, step)
	a := registerRun(t, r, "tool")
	if err = e.SetGrants(a.AgentID, []string{"calculator"}); err != nil {
		t.Fatal(err)
	}
	startRun(t, r, a.RunID)
	awaitState(t, r, a.RunID, process.Waiting)
	// The single worker is available to process another run, whose claimed Tools
	// metadata does not grant authority in the host-owned executor policy.
	b, err := r.Register(process.Spec{Name: "untrusted", Type: "tool", Tools: []string{"calculator"}})
	if err != nil {
		t.Fatal(err)
	}
	startRun(t, r, b.RunID)
	if out := waitRun(t, r, b.RunID); out.State != process.Failed {
		t.Fatal(out.State)
	}
	if err = e.Approve(a.AgentID, a.RunID, request, time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err = r.Wake(a.RunID); err != nil {
		t.Fatal(err)
	}
	if out := waitRun(t, r, a.RunID); out.State != process.Completed {
		t.Fatal(out.State)
	}
	calls, active, _ := e.Usage(a.AgentID, "calculator")
	if calls != 1 || active != 0 {
		t.Fatal(calls, active)
	}
	for _, event := range e.Audit() {
		if event.Outcome == "succeeded" && (event.Principal != a.AgentID || event.RunID != a.RunID) {
			t.Fatal(event)
		}
	}
}

func TestToolRevokedWhileWaiting(t *testing.T) {
	d := tools.Calculator()
	d.Restricted = true
	e, err := tools.New([]tools.Definition{d}, 1, 100)
	if err != nil {
		t.Fatal(err)
	}
	request := tools.Request{OperationID: "sum", Tool: "calculator", Arguments: json.RawMessage(`{"operation":"add","a":2,"b":3}`)}
	step := ToolStep{Executor: e, Prepare: func(process.ACB) (tools.Request, error) { return request, nil }, Accept: func(context.Context, process.ACB, json.RawMessage) (process.Result, error) {
		t.Error("revoked operation executed")
		return process.Result{Next: process.Completed}, nil
	}}
	r := newRuntime(t, config.Defaults(), step)
	a := registerRun(t, r, "tool")
	if err = e.SetGrants(a.AgentID, []string{"calculator"}); err != nil {
		t.Fatal(err)
	}
	startRun(t, r, a.RunID)
	awaitState(t, r, a.RunID, process.Waiting)
	if err = e.Approve(a.AgentID, a.RunID, request, time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err = e.SetGrants(a.AgentID, nil); err != nil {
		t.Fatal(err)
	}
	if _, err = r.Wake(a.RunID); err != nil {
		t.Fatal(err)
	}
	if out := waitRun(t, r, a.RunID); out.State != process.Failed {
		t.Fatal(out.State)
	}
	calls, _, _ := e.Usage(a.AgentID, "calculator")
	if calls != 0 {
		t.Fatal(calls)
	}
}
