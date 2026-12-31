package rpc

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MeemMMorshed/AIOS/internal/process"
	"github.com/MeemMMorshed/AIOS/internal/recovery"
)

func TestDurablePythonSnapshotAndValidation(t *testing.T) {
	interpreter, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 required")
	}
	interpreter, _ = filepath.Abs(interpreter)
	path := filepath.Join(t.TempDir(), "agent.py")
	source := `import json,sys
r=json.load(sys.stdin)
s=r["state"]
s["value"]+=1
print(json.dumps({"version":1,"action":"complete","state":s}))`
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	p, err := NewDurablePython(interpreter, path, "test-env")
	if err != nil {
		t.Fatal(err)
	}
	same, err := NewDurablePython(interpreter, path, "test-env")
	if err != nil || same.Version != p.Version {
		t.Fatal("unstable source version")
	}
	state := json.RawMessage(`{"value":0}`)
	intent, err := p.Prepare(recovery.Run{Spec: recovery.Spec{Checkpoint: state}})
	if err != nil || !intent.Pure {
		t.Fatal(intent, err)
	}
	// The already loaded program must keep executing its original source bytes.
	if err := os.WriteFile(path, []byte(`raise RuntimeError("changed")`), 0600); err != nil {
		t.Fatal(err)
	}
	changed, err := NewDurablePython(interpreter, path, "test-env")
	if err != nil || changed.Version == p.Version {
		t.Fatal("changed source retained identity")
	}
	other, err := NewDurablePython(interpreter, path, "other-env")
	if err != nil || other.Version == changed.Version {
		t.Fatal("environment version ignored")
	}
	out, err := p.Execute(context.Background(), recovery.Run{ID: "run"}, recovery.Operation{Intent: intent})
	if err != nil || out.Next != process.Completed || !out.UsageKnown {
		t.Fatal(out, err)
	}
	var result map[string]int
	if json.Unmarshal(out.Checkpoint, &result) != nil || result["value"] != 1 {
		t.Fatal(string(out.Checkpoint))
	}
	for _, bad := range []string{`null`, `[]`, `{"a":1,"a":2}`, `{"x":"` + strings.Repeat("x", 2048) + `"}`} {
		if p.ValidateCheckpoint(json.RawMessage(bad)) == nil {
			t.Fatal("invalid checkpoint accepted")
		}
	}
}

func TestDurablePythonRejectsExternalActions(t *testing.T) {
	interpreter, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 required")
	}
	interpreter, _ = filepath.Abs(interpreter)
	for _, reply := range []string{
		`{"version":1,"action":"infer","inference":{"prompt":"x"},"state":{}}`,
		`{"version":1,"action":"tool","tool":{"name":"calculator","arguments":{}},"state":{}}`,
		`{"version":1,"action":"wait","state":{}}`,
		`{"version":1,"action":"complete"}`,
	} {
		path := filepath.Join(t.TempDir(), "agent.py")
		if err := os.WriteFile(path, []byte("print('"+reply+"')"), 0600); err != nil {
			t.Fatal(err)
		}
		p, err := NewDurablePython(interpreter, path, "test")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = p.Execute(context.Background(), recovery.Run{ID: "run"}, recovery.Operation{Intent: recovery.Intent{Input: json.RawMessage(`{}`)}}); err == nil {
			t.Fatal("unsafe durable response accepted")
		}
	}
}
