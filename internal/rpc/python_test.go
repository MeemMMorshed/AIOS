package rpc

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/MeemMMorshed/AIOS/internal/process"
)

func TestPythonBoundary(t *testing.T) {
	interpreter, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 required")
	}
	interpreter, _ = filepath.Abs(interpreter)
	t.Setenv("AIOS_RPC_TOKEN", "must-not-reach-python")
	for _, test := range []struct {
		name, code string
		want       process.State
	}{
		{"complete", `import json,sys,os
assert "AIOS_RPC_TOKEN" not in os.environ
assert json.load(sys.stdin)["run_id"] == "test-run"
print('{"version":1,"action":"complete"}')`, process.Completed},
		{"continue", `print('{"version":1,"action":"continue"}')`, process.Ready},
		{"wait", `print('{"version":1,"action":"wait"}')`, process.Waiting},
		{"extra", `print('{"version":1,"action":"complete","tool":"shell"}')`, ""},
		{"multiple", `print('{"version":1,"action":"complete"} {}')`, ""},
		{"oversize", `print("x"*5000)`, ""},
		{"failure", `raise RuntimeError("private-error")`, ""},
		{"deadline", `import time; time.sleep(10)`, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "agent.py")
			if err := os.WriteFile(path, []byte(test.code), 0600); err != nil {
				t.Fatal(err)
			}
			p := PythonStepper{Interpreter: interpreter, Program: path}
			got, err := p.Step(context.Background(), process.ACB{RunID: "test-run", Spec: process.Spec{Type: "python"}})
			if test.want == "" {
				if err == nil {
					t.Fatal("invalid reply accepted")
				}
				return
			}
			if err != nil || got.Next != test.want {
				t.Fatalf("%v %v", got, err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			if _, err = p.Step(ctx, process.ACB{Spec: process.Spec{Type: "python"}}); err == nil {
				t.Fatal("cancel ignored")
			}
		})
	}
}
