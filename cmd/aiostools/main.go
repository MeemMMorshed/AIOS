// aiostools demonstrates a host-approved calculator operation through the runtime.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/MeemMMorshed/AIOS/internal/config"
	"github.com/MeemMMorshed/AIOS/internal/process"
	"github.com/MeemMMorshed/AIOS/internal/runtime"
	"github.com/MeemMMorshed/AIOS/internal/tools"
)

func main() {
	approve := flag.Bool("approve", false, "approve the fixed demo operation: calculator v1, add 2 and 3")
	flag.Parse()
	if err := run(*approve); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(approve bool) error {
	d := tools.Calculator()
	d.Restricted = true
	e, err := tools.New([]tools.Definition{d}, 1, 100)
	if err != nil {
		return err
	}
	req := tools.Request{OperationID: "demo-sum", Tool: "calculator", Arguments: json.RawMessage(`{"operation":"add","a":2,"b":3}`)}
	step := runtime.ToolStep{Executor: e, Prepare: func(process.ACB) (tools.Request, error) { return req, nil }, Accept: func(_ context.Context, _ process.ACB, out json.RawMessage) (process.Result, error) {
		fmt.Printf("Result: %s\n", out)
		return process.Result{Next: process.Completed}, nil
	}}
	r, err := runtime.New(config.Defaults(), step)
	if err != nil {
		return err
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = r.Shutdown(ctx)
	}()
	a, err := r.Register(process.Spec{Name: "approved-calculation", Type: "tool"})
	if err != nil {
		return err
	}
	if err = e.SetGrants(a.AgentID, []string{"calculator"}); err != nil {
		return err
	}
	if _, err = r.Start(a.RunID); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for {
		a, err = r.Status(a.RunID)
		if err != nil {
			return err
		}
		if a.State == process.Waiting {
			break
		}
		if a.State.Terminal() {
			return fmt.Errorf("unexpected state %s", a.State)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
	fmt.Printf("Waiting: %s, calculator v1, resource arithmetic, arguments %s\n", a.RunID, req.Arguments)
	if !approve {
		fmt.Println("Run with --approve to authorize this fixed calculation in a new demo run.")
		return nil
	}
	if err = e.Approve(a.AgentID, a.RunID, req, time.Now().Add(time.Minute)); err != nil {
		return err
	}
	if _, err = r.Wake(a.RunID); err != nil {
		return err
	}
	a, err = r.Wait(ctx, a.RunID)
	if err != nil {
		return err
	}
	if a.State != process.Completed {
		return fmt.Errorf("run ended %s", a.State)
	}
	fmt.Printf("State: %s; audit events: %d\n", a.State, len(e.Audit()))
	return nil
}
