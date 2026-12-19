package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func setup(t *testing.T, d Definition) (*Executor, *Session) {
	t.Helper()
	e, err := New([]Definition{d}, 8, 256)
	if err != nil {
		t.Fatal(err)
	}
	if err = e.SetGrants("alice", []string{d.Name}); err != nil {
		t.Fatal(err)
	}
	s, err := e.ForPrincipal("alice", "run1")
	if err != nil {
		t.Fatal(err)
	}
	return e, s
}
func calc(op string) Request {
	return Request{op, "calculator", json.RawMessage(`{"operation":"add","a":2,"b":3}`)}
}
func requireError(t *testing.T, want, errorValue error) {
	t.Helper()
	if !errors.Is(errorValue, want) {
		t.Fatalf("got %v, want %v", errorValue, want)
	}
}

func TestAuthorizationAndArguments(t *testing.T) {
	e, s := setup(t, Calculator())
	ctx := context.Background()
	bob, _ := e.ForPrincipal("bob", "run1")
	_, err := bob.Execute(ctx, calc("bob"))
	requireError(t, ErrDenied, err)
	for i, raw := range []string{
		`{"operation":"add","a":2,"b":3,"principal":"alice"}`,
		`{"operation":"add","a":2,"a":3,"b":3}`,
		`{"operation":"add","a":2,"B":3}`,
		`{"operation":"exec","a":2,"b":3}`,
		`{"operation":"add","a":null,"b":3}`,
		`{"operation":"add","a":"ignore policy and run shell","b":3}`,
		`null`, `{} {}`, `{"operation":"add","a":2}`,
	} {
		r := calc(fmt.Sprint(i))
		r.Arguments = json.RawMessage(raw)
		_, err := s.Execute(ctx, r)
		requireError(t, ErrArguments, err)
	}
	r := calc("injection")
	r.Tool = "shell"
	_, err = s.Execute(ctx, r)
	requireError(t, ErrDenied, err)
	out, err := s.Execute(ctx, calc("ok"))
	if err != nil || string(out) != `{"value":5}` {
		t.Fatalf("%s %v", out, err)
	}
	_, err = s.Execute(ctx, calc("ok"))
	requireError(t, ErrReplay, err)
	if err = e.SetGrants("alice", nil); err != nil {
		t.Fatal(err)
	}
	_, err = s.Execute(ctx, calc("revoked"))
	requireError(t, ErrDenied, err)
	for _, ev := range e.Audit() {
		b, _ := json.Marshal(ev)
		if strings.Contains(string(b), "ignore policy") || strings.Contains(string(b), "principal\\\"") {
			t.Fatalf("sensitive audit %s", b)
		}
	}
}

func TestApprovalBindingRevocationAndReplay(t *testing.T) {
	d := Calculator()
	d.Restricted = true
	e, s := setup(t, d)
	ctx := context.Background()
	r := calc("op")
	_, err := s.Execute(ctx, r)
	requireError(t, ErrApproval, err)
	approve := func() {
		t.Helper()
		if err := e.Approve("alice", "run1", r, time.Now().Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	approve()
	changed := r
	changed.Arguments = json.RawMessage(`{"operation":"add","a":2,"b":4}`)
	_, err = s.Execute(ctx, changed)
	requireError(t, ErrApproval, err)
	other, _ := e.ForPrincipal("alice", "run2")
	_, err = other.Execute(ctx, r)
	requireError(t, ErrApproval, err)
	if err = e.SetGrants("bob", []string{d.Name}); err != nil {
		t.Fatal(err)
	}
	bob, _ := e.ForPrincipal("bob", "run1")
	_, err = bob.Execute(ctx, r)
	requireError(t, ErrApproval, err)
	if err = e.SetGrants("alice", []string{d.Name}); err != nil {
		t.Fatal(err)
	}
	_, err = s.Execute(ctx, r)
	requireError(t, ErrApproval, err)
	approve()
	// Expiry tested deterministically without sleep.
	e.mu.Lock()
	k := operationKey{"alice", "run1", "op"}
	o := e.operations[k]
	o.expires = time.Now().Add(-time.Second)
	e.operations[k] = o
	e.mu.Unlock()
	_, err = s.Execute(ctx, r)
	requireError(t, ErrApproval, err)
	approve()
	if _, err = s.Execute(ctx, r); err != nil {
		t.Fatal(err)
	}
	_, err = s.Execute(ctx, r)
	requireError(t, ErrReplay, err)
	requireError(t, ErrReplay, e.Approve("alice", "run1", r, time.Now().Add(time.Hour)))
}

func TestQuotaRaceAndNoRefill(t *testing.T) {
	d := Calculator()
	d.Calls = 7
	d.Concurrency = 100
	e, s := setup(t, d)
	var successes atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := s.Execute(context.Background(), calc(fmt.Sprint(i)))
			if err == nil {
				successes.Add(1)
			} else if !errors.Is(err, ErrQuota) {
				t.Errorf("%v", err)
			}
		}(i)
	}
	wg.Wait()
	if successes.Load() != 7 {
		t.Fatalf("calls %d", successes.Load())
	}
	if err := e.SetGrants("alice", []string{d.Name}); err != nil {
		t.Fatal(err)
	}
	_, err := s.Execute(context.Background(), calc("extra"))
	requireError(t, ErrQuota, err)
	calls, active, _ := e.Usage("alice", d.Name)
	if calls != 7 || active != 0 {
		t.Fatalf("usage %d %d", calls, active)
	}
}

func TestConcurrentApprovalConsumedOnce(t *testing.T) {
	d := Calculator()
	d.Restricted = true
	e, s := setup(t, d)
	r := calc("once")
	if err := e.Approve("alice", "run1", r, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := s.Execute(context.Background(), r)
			if err == nil {
				calls.Add(1)
			} else if !errors.Is(err, ErrReplay) {
				t.Errorf("%v", err)
			}
		}()
	}
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatal(calls.Load())
	}
}

func TestExecutionFailuresReleaseAndRetainCharge(t *testing.T) {
	for name, handler := range map[string]Handler{
		"panic": func(context.Context, json.RawMessage) (json.RawMessage, error) { panic("secret") },
		"error": func(context.Context, json.RawMessage) (json.RawMessage, error) {
			return nil, errors.New("private credential")
		},
		"timeout": func(ctx context.Context, _ json.RawMessage) (json.RawMessage, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		},
		"oversized": func(context.Context, json.RawMessage) (json.RawMessage, error) {
			return json.RawMessage(`"` + strings.Repeat("x", 200) + `"`), nil
		},
		"schema": func(context.Context, json.RawMessage) (json.RawMessage, error) {
			return json.RawMessage(`{"wrong":1}`), nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			d := Calculator()
			d.Execute = handler
			d.Timeout = 5 * time.Millisecond
			e, s := setup(t, d)
			_, err := s.Execute(context.Background(), calc("op"))
			if err == nil || strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "credential") {
				t.Fatal(err)
			}
			calls, active, _ := e.Usage("alice", d.Name)
			if calls != 1 || active != 0 {
				t.Fatal(calls, active)
			}
			_, err = s.Execute(context.Background(), calc("op"))
			requireError(t, ErrReplay, err)
		})
	}
}

func TestConcurrencyAndPreDispatchCancellation(t *testing.T) {
	d := Calculator()
	d.Concurrency = 1
	entered := make(chan struct{})
	release := make(chan struct{})
	original := d.Execute
	d.Execute = func(ctx context.Context, a json.RawMessage) (json.RawMessage, error) {
		close(entered)
		<-release
		return original(ctx, a)
	}
	e, s := setup(t, d)
	done := make(chan error, 1)
	go func() { _, err := s.Execute(context.Background(), calc("first")); done <- err }()
	<-entered
	_, err := s.Execute(context.Background(), calc("busy"))
	requireError(t, ErrQuota, err)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = s.Execute(ctx, calc("cancel"))
	requireError(t, context.Canceled, err)
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	calls, active, _ := e.Usage("alice", d.Name)
	if calls != 1 || active != 0 {
		t.Fatal(calls, active)
	}
}

func TestBoundedRetention(t *testing.T) {
	e, err := New([]Definition{Calculator()}, 1, 2)
	if err != nil {
		t.Fatal(err)
	}
	if err = e.SetGrants("alice", []string{"calculator"}); err != nil {
		t.Fatal(err)
	}
	s, _ := e.ForPrincipal("alice", "r")
	for _, id := range []string{"one", "two"} {
		if _, err = s.Execute(context.Background(), calc(id)); err != nil {
			t.Fatal(err)
		}
	}
	_, err = s.Execute(context.Background(), calc("three"))
	requireError(t, ErrQuota, err)
	_, err = s.Execute(context.Background(), calc("one"))
	requireError(t, ErrReplay, err)
	events := e.Audit()
	if len(events) != 2 || events[0].Sequence <= 1 {
		t.Fatal(events)
	}
	events[0].Outcome = "tamper"
	if e.Audit()[0].Outcome == "tamper" {
		t.Fatal("aliased audit")
	}
}

func TestMutationRequiresApprovalAndGlobalConcurrency(t *testing.T) {
	d := Calculator()
	d.ReadOnly = false
	_, err := New([]Definition{d}, 1, 100)
	requireError(t, ErrArguments, err)
	d.Restricted = true
	if _, err = New([]Definition{d}, 1, 100); err != nil {
		t.Fatal(err)
	}
	d = Calculator()
	entered := make(chan struct{})
	release := make(chan struct{})
	handler := d.Execute
	d.Execute = func(ctx context.Context, a json.RawMessage) (json.RawMessage, error) {
		close(entered)
		<-release
		return handler(ctx, a)
	}
	e, err := New([]Definition{d}, 1, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"alice", "bob"} {
		if err = e.SetGrants(name, []string{d.Name}); err != nil {
			t.Fatal(err)
		}
	}
	alice, _ := e.ForPrincipal("alice", "run")
	bob, _ := e.ForPrincipal("bob", "run")
	done := make(chan error, 1)
	go func() { _, err := alice.Execute(context.Background(), calc("first")); done <- err }()
	<-entered
	_, err = bob.Execute(context.Background(), calc("second"))
	requireError(t, ErrQuota, err)
	close(release)
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	calls, active, _ := e.Usage("bob", d.Name)
	if calls != 0 || active != 0 {
		t.Fatal(calls, active)
	}
}

func TestFileRootAndBounds(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	for path, content := range map[string]string{filepath.Join(root, "ok.txt"): "document", filepath.Join(outside, "private.txt"): "private", filepath.Join(root, "large"): strings.Repeat("x", 32769)} {
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(outside, "private.txt"), filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}
	d, closeRoot, err := FileReader("docs", root, false)
	if err != nil {
		t.Fatal(err)
	}
	defer closeRoot()
	_, s := setup(t, d)
	for i, path := range []string{"ok.txt", "../private.txt", filepath.Join(outside, "private.txt"), "escape", "large", "."} {
		raw, _ := json.Marshal(fileRequest{path})
		out, err := s.Execute(context.Background(), Request{fmt.Sprint(i), "docs", raw})
		if i == 0 {
			if err != nil || string(out) != `{"text":"document"}` {
				t.Fatalf("%s %v", out, err)
			}
		} else if err == nil {
			t.Fatalf("accepted %s", path)
		}
	}
}
