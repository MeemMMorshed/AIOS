package rpc

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"unicode/utf8"

	"github.com/MeemMMorshed/AIOS/internal/process"
	"github.com/MeemMMorshed/AIOS/internal/recovery"
	"github.com/MeemMMorshed/AIOS/internal/runtime"
	"github.com/MeemMMorshed/AIOS/internal/tools"
)

// NewDurablePython is only for trusted deterministic state transformations.
// The host must attest that the program performs no external effects or calls.
// Source bytes are snapshotted and versioned; environmentVersion identifies the
// pinned interpreter/dependency environment supplied by the operator.
func NewDurablePython(interpreter, program, environmentVersion string) (runtime.DurableProgram, error) {
	if !filepath.IsAbs(interpreter) || !filepath.IsAbs(program) || !regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,31}$`).MatchString(environmentVersion) {
		return runtime.DurableProgram{}, recovery.ErrInvalid
	}
	f, err := os.Open(program)
	if err != nil {
		return runtime.DurableProgram{}, recovery.ErrInvalid
	}
	defer f.Close()
	source, err := io.ReadAll(io.LimitReader(f, 65537))
	if err != nil || len(source) == 0 || len(source) > 65536 || !utf8.Valid(source) {
		return runtime.DurableProgram{}, recovery.ErrInvalid
	}
	hash := sha256.Sum256(source)
	stepper := PythonStepper{Interpreter: interpreter, Program: program, source: string(source)}
	validate := func(state json.RawMessage) error {
		var object map[string]json.RawMessage
		if len(state) > 2048 || tools.Decode(state, &object) != nil || object == nil {
			return recovery.ErrInvalid
		}
		return nil
	}
	return runtime.DurableProgram{
		Name: "python-state", Version: "v1-" + environmentVersion + "-" + hex.EncodeToString(hash[:]), ValidateCheckpoint: validate,
		Prepare: func(r recovery.Run) (recovery.Intent, error) {
			return recovery.Intent{Name: "python-state", Input: r.Checkpoint, Pure: true}, nil
		},
		Execute: func(ctx context.Context, r recovery.Run, op recovery.Operation) (recovery.Outcome, error) {
			if validate(op.Input) != nil || r.Step < 0 {
				return recovery.Outcome{}, recovery.ErrInvalid
			}
			reply, err := stepper.invoke(ctx, pythonInput{Version: 1, RunID: r.ID, Step: uint64(r.Step), State: op.Input})
			if err != nil {
				return recovery.Outcome{}, err
			}
			if reply.Inference != nil || reply.Tool != nil || validate(reply.State) != nil {
				return recovery.Outcome{}, recovery.ErrInvalid
			}
			next := process.Ready
			switch reply.Action {
			case "continue":
			case "complete":
				next = process.Completed
			default:
				return recovery.Outcome{}, recovery.ErrInvalid
			}
			return recovery.Outcome{Checkpoint: reply.State, Result: reply.State, Next: next, UsageKnown: true}, nil
		},
	}, nil
}
