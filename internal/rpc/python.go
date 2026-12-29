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
// Each opportunity starts a fresh interpreter; only run identity and step cross
// the boundary. The process receives no inherited provider/operator credentials.
type PythonStepper struct{ Interpreter, Program string }

func (p PythonStepper) Step(ctx context.Context, a process.ACB) (process.Result, error) {
	if a.Type != "python" {
		return (DemoStepper{}).Step(ctx, a)
	}
	if !filepath.IsAbs(p.Interpreter) || !filepath.IsAbs(p.Program) {
		return process.Result{}, errors.New("absolute Python interpreter and program required")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	input, _ := json.Marshal(struct {
		Version int    `json:"version"`
		RunID   string `json:"run_id"`
		Step    uint64 `json:"step"`
	}{1, a.RunID, a.Step})
	cmd := exec.CommandContext(ctx, p.Interpreter, "-I", p.Program)
	cmd.Env = []string{"LANG=C.UTF-8"}
	cmd.Stdin = bytes.NewReader(input)
	output := &limitedOutput{}
	cmd.Stdout = output
	cmd.Stderr = io.Discard
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil {
		return process.Result{}, errors.New("Python step failed")
	}
	var reply struct {
		Version int    `json:"version"`
		Action  string `json:"action"`
	}
	decoder := json.NewDecoder(bytes.NewReader(output.Bytes()))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&reply) != nil || decoder.Decode(new(any)) != io.EOF || reply.Version != 1 {
		return process.Result{}, errors.New("invalid Python step response")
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

type limitedOutput struct{ buffer bytes.Buffer }

func (b *limitedOutput) Bytes() []byte { return b.buffer.Bytes() }

func (b *limitedOutput) Write(p []byte) (int, error) {
	if b.buffer.Len()+len(p) > 4096 {
		return 0, errors.New("Python output limit exceeded")
	}
	return b.buffer.Write(p)
}
