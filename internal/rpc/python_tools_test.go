package rpc

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/MeemMMorshed/AIOS/internal/process"
	"github.com/MeemMMorshed/AIOS/internal/tools"
)

func TestPythonToolAuthorityQuotaAndReplay(t *testing.T) {
	p, err := NewPythonTools(2)
	if err != nil {
		t.Fatal(err)
	}
	a := process.ACB{AgentID: "agent", RunID: "run"}
	request := pythonToolRequest{Name: "calculator", Arguments: json.RawMessage(`{"operation":"add","a":2,"b":3}`)}
	out, err := p.execute(context.Background(), a, request)
	if err != nil || string(out.Result) != `{"value":5}` {
		t.Fatal(out, err)
	}
	if _, err = p.execute(context.Background(), a, request); err == nil {
		t.Fatal("replay accepted")
	}
	a.RunID = "another-attempt"
	for i := 1; i < 100; i++ {
		a.Step = uint64(i)
		if _, err = p.execute(context.Background(), a, request); err != nil {
			t.Fatal(err)
		}
	}
	a.Step = 100
	if _, err = p.execute(context.Background(), a, request); err == nil {
		t.Fatal("quota refilled across attempts")
	}
	a.AgentID = "second-agent"
	if _, err = p.execute(context.Background(), a, request); err != nil {
		t.Fatal(err)
	}
	a.Step++
	request.Name = "shell"
	if _, err = p.execute(context.Background(), a, request); err == nil {
		t.Fatal("unknown tool accepted")
	}
	request.Name = "calculator"
	request.Arguments = json.RawMessage(`{"operation":"add","a":2,"b":3,"approved":true}`)
	if _, err = p.execute(context.Background(), a, request); err == nil {
		t.Fatal("invalid arguments accepted")
	}
}

func TestPythonCannotApproveRestrictedTool(t *testing.T) {
	definition := tools.Calculator()
	definition.Restricted = true
	executor, err := tools.New([]tools.Definition{definition}, 1, 100)
	if err != nil {
		t.Fatal(err)
	}
	p := &PythonTools{executor: executor, principals: map[string]bool{}}
	if _, err = p.execute(context.Background(), process.ACB{AgentID: "agent", RunID: "run"}, pythonToolRequest{Name: "calculator", Arguments: json.RawMessage(`{"operation":"add","a":2,"b":3}`)}); err == nil {
		t.Fatal("restricted call auto-approved")
	}
	for _, event := range executor.Audit() {
		if event.Outcome == "dispatched" {
			t.Fatal("restricted call dispatched")
		}
	}
}

func TestPythonToolProtocol(t *testing.T) {
	interpreter, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 required")
	}
	interpreter, _ = filepath.Abs(interpreter)
	for _, test := range []struct {
		name, code string
		success    bool
	}{
		{"round-trip", `import json,sys
r=json.load(sys.stdin)
if "tool" in r:
 assert r["tool"]["result"] == {"value":5}
 print('{"version":1,"action":"complete"}')
else:
 print('{"version":1,"action":"tool","tool":{"name":"calculator","arguments":{"operation":"add","a":2,"b":3}}}')`, true},
		{"repeat", `print('{"version":1,"action":"tool","tool":{"name":"calculator","arguments":{"operation":"add","a":2,"b":3}}}')`, false},
		{"identity-override", `print('{"version":1,"action":"tool","tool":{"name":"calculator","operation_id":"other","arguments":{}}}')`, false},
		{"mixed-actions", `print('{"version":1,"action":"tool","inference":{"prompt":"x"},"tool":{"name":"calculator","arguments":{}}}')`, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "agent.py")
			if err := os.WriteFile(path, []byte(test.code), 0600); err != nil {
				t.Fatal(err)
			}
			p, _ := NewPythonTools(1)
			stepper := PythonStepper{Interpreter: interpreter, Program: path, Tools: p}
			_, err := stepper.Step(context.Background(), process.ACB{AgentID: "agent", RunID: "run", Spec: process.Spec{Type: "python"}})
			if (err == nil) != test.success {
				t.Fatal(err)
			}
			dispatched := 0
			for _, event := range p.executor.Audit() {
				if event.Outcome == "dispatched" {
					dispatched++
				}
			}
			if dispatched > 1 {
				t.Fatal("multiple actions in one step")
			}
		})
	}
}
