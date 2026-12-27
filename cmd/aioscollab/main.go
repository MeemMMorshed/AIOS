// aioscollab demonstrates bounded delegation and asynchronous child results.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/MeemMMorshed/AIOS/internal/config"
	"github.com/MeemMMorshed/AIOS/internal/recovery"
	"github.com/MeemMMorshed/AIOS/internal/runtime"
	"github.com/MeemMMorshed/AIOS/internal/workflowdemo"
)

func main() {
	create := flag.String("create-values", "", "create a sum-of-squares workflow, e.g. 2,3,4; prints run ID")
	work := flag.Bool("work", false, "process collaboration workflows until interrupted")
	until := flag.String("until", "", "with --work, exit when this root finishes")
	status := flag.String("status", "", "inspect a workflow and its descendants")
	flag.Parse()
	modes := 0
	for _, on := range []bool{*create != "", *work, *status != ""} {
		if on {
			modes++
		}
	}
	if modes == 0 {
		flag.Usage()
		return
	}
	if modes != 1 || (*until != "" && !*work) {
		fmt.Fprintln(os.Stderr, "choose one mode; --until requires --work")
		os.Exit(2)
	}
	if dsn, err := config.Secret("AIOS_RECOVERY_DSN"); err != nil || dsn == "" {
		fmt.Fprintln(os.Stderr, "set AIOS_RECOVERY_DSN or AIOS_RECOVERY_DSN_FILE to the PostgreSQL connection string")
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, *create, *work, *until, *status); err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintln(os.Stderr, "workflow operation failed; inspect configuration and workflow status")
		os.Exit(1)
	}
}

func run(ctx context.Context, values string, work bool, until, status string) error {
	dsn, err := config.Secret("AIOS_RECOVERY_DSN")
	if err != nil || dsn == "" {
		return errors.New("database credential required")
	}
	dbctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	store, err := recovery.Open(dbctx, dsn)
	cancel()
	if err != nil {
		return err
	}
	defer store.Close()
	dbctx, cancel = context.WithTimeout(ctx, 5*time.Second)
	err = store.Migrate(dbctx)
	cancel()
	if err != nil {
		return err
	}
	if values != "" {
		parts := strings.Split(values, ",")
		if len(parts) > 8 {
			return recovery.ErrInvalid
		}
		var numbers []int
		for _, part := range parts {
			n, err := strconv.Atoi(strings.TrimSpace(part))
			if err != nil {
				return recovery.ErrInvalid
			}
			numbers = append(numbers, n)
		}
		spec, policy, err := workflowdemo.Spec("collab", numbers)
		if err != nil {
			return err
		}
		dbctx, cancel = context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		r, err := store.Create(dbctx, spec)
		if err != nil {
			return err
		}
		if err = store.ConfigureWorkflow(dbctx, r.ID, policy); err != nil {
			return err
		}
		if err = store.Control(dbctx, r.ID, "start"); err != nil {
			return err
		}
		fmt.Println(r.ID)
		return nil
	}
	if status != "" {
		dbctx, cancel = context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		report, err := store.WorkflowStatus(dbctx, status)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(report)
	}
	if !work {
		return recovery.ErrInvalid
	}
	cfg := runtime.DurableConfig{Owner: fmt.Sprintf("collab-%d-%d", os.Getpid(), time.Now().UnixNano()), Workers: 2, PollInterval: 25 * time.Millisecond, LeaseTTL: 3 * time.Second, StepTimeout: 15 * time.Second, DBTimeout: time.Second}
	r, err := runtime.NewDurable(store, cfg, workflowdemo.Programs(store, "collab"))
	if err != nil {
		return err
	}
	if until != "" {
		_, err = r.Wait(ctx, until)
		if err == nil {
			var report recovery.WorkflowReport
			report, err = store.WorkflowStatus(ctx, until)
			if err == nil {
				err = json.NewEncoder(os.Stdout).Encode(report)
			}
		}
	} else {
		<-ctx.Done()
	}
	shutdown, finish := context.WithTimeout(context.Background(), 5*time.Second)
	defer finish()
	stopErr := r.Shutdown(shutdown)
	if err != nil {
		return err
	}
	return stopErr
}
