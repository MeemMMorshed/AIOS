package rpc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/MeemMMorshed/AIOS/internal/process"
)

// PythonStepper executes trusted local code, not sandboxed user uploads.
// Each invocation starts a fresh interpreter. Requests contain run identity,
// step number and, after inference, a bounded observation. The process receives
// no inherited provider/operator credentials.
type PythonStepper struct {
	Interpreter, Program string
	Inference            *PythonInference
	Tools                *PythonTools
	// source is an immutable, host-loaded snapshot for durable programs.
	source string
}

type pythonInput struct {
	Version   int                    `json:"version"`
	RunID     string                 `json:"run_id"`
	Step      uint64                 `json:"step"`
	Inference *PythonObservation     `json:"inference,omitempty"`
	Tool      *pythonToolObservation `json:"tool,omitempty"`
	State     json.RawMessage        `json:"state,omitempty"`
}

type pythonReply struct {
	Version   int                     `json:"version"`
	Action    string                  `json:"action"`
	Inference *pythonInferenceRequest `json:"inference,omitempty"`
	Tool      *pythonToolRequest      `json:"tool,omitempty"`
	State     json.RawMessage         `json:"state,omitempty"`
}

type pythonInferenceRequest struct {
	Prompt string `json:"prompt"`
}

func (p PythonStepper) Step(ctx context.Context, a process.ACB) (process.Result, error) {
	if a.Type != "python" {
		return (DemoStepper{}).Step(ctx, a)
	}
	if !filepath.IsAbs(p.Interpreter) || !filepath.IsAbs(p.Program) {
		return process.Result{}, errors.New("absolute Python interpreter and program required")
	}
	input := pythonInput{Version: 1, RunID: a.RunID, Step: a.Step}
	reply, err := p.invoke(ctx, input)
	if err != nil {
		return process.Result{}, err
	}
	if reply.State != nil {
		return process.Result{}, errors.New("state requires the durable Python host")
	}
	switch reply.Action {
	case "infer":
		if p.Inference == nil || reply.Inference == nil || reply.Tool != nil {
			return process.Result{}, errors.New("Python inference unavailable or invalid")
		}
		observation, err := p.Inference.complete(ctx, a.AgentID, reply.Inference.Prompt)
		if err != nil {
			return process.Result{}, err
		}
		input.Inference = &observation
		reply, err = p.invoke(ctx, input)
		if err != nil {
			return process.Result{}, err
		}
	case "tool":
		if p.Tools == nil || reply.Tool == nil || reply.Inference != nil {
			return process.Result{}, errors.New("Python tool unavailable or invalid")
		}
		observation, err := p.Tools.execute(ctx, a, *reply.Tool)
		if err != nil {
			return process.Result{}, err
		}
		input.Tool = &observation
		reply, err = p.invoke(ctx, input)
		if err != nil {
			return process.Result{}, err
		}
	}
	if reply.Inference != nil || reply.Tool != nil || reply.State != nil {
		return process.Result{}, errors.New("unexpected Python action payload")
	}
	switch reply.Action {
	case "continue":
		return process.Result{Next: process.Ready}, nil
	case "complete":
		return process.Result{Next: process.Completed}, nil
	case "wait":
		return process.Result{Next: process.Waiting, WaitingReason: "Python requested wake"}, nil
	default:
		return process.Result{}, errors.New("unsupported Python action")
	}
}

func (p PythonStepper) invoke(ctx context.Context, request pythonInput) (pythonReply, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	input, _ := json.Marshal(request)
	cmd := exec.CommandContext(ctx, p.Interpreter, "-I", p.Program)
	if p.source != "" {
		input, _ = json.Marshal(struct {
			Source  string      `json:"source"`
			Request pythonInput `json:"request"`
		}{p.source, request})
		cmd = exec.CommandContext(ctx, p.Interpreter, "-I", "-c", pythonSnapshotLauncher)
	}
	cmd.Env = []string{"LANG=C.UTF-8"}
	cmd.Stdin = bytes.NewReader(input)
	output := &limitedOutput{}
	cmd.Stdout = output
	cmd.Stderr = io.Discard
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil {
		return pythonReply{}, errors.New("Python step failed")
	}
	var reply pythonReply
	decoder := json.NewDecoder(bytes.NewReader(output.Bytes()))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&reply) != nil || decoder.Decode(new(any)) != io.EOF || reply.Version != 1 {
		return pythonReply{}, errors.New("invalid Python step response")
	}
	return reply, nil
}

const pythonSnapshotLauncher = `import io,json,sys
data=json.load(sys.stdin)
sys.stdin=io.StringIO(json.dumps(data["request"]))
exec(compile(data["source"], "<aios-program>", "exec"), {"__name__":"__main__"})
`

type limitedOutput struct{ buffer bytes.Buffer }

func (b *limitedOutput) Bytes() []byte { return b.buffer.Bytes() }

func (b *limitedOutput) Write(p []byte) (int, error) {
	if b.buffer.Len()+len(p) > 4096 {
		return 0, errors.New("Python output limit exceeded")
	}
	return b.buffer.Write(p)
}
