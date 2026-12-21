package recovery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/MeemMMorshed/AIOS/internal/process"
)

func workflow(t *testing.T, p WorkflowPolicy) (*Store, Run, string) {
	t.Helper()
	s, name := database(t)
	childProgram := name + "-child"
	ctx := context.Background()
	r, err := s.Create(ctx, Spec{Name: "parent", Program: name, CodeVersion: "1", Checkpoint: json.RawMessage(`0`), TokenBudget: 100, CostBudget: 100, CallBudget: 100, Capabilities: []string{"message.send", "message.receive", "read", "spawn:" + childProgram + ":1"}})
	if err != nil {
		t.Fatal(err)
	}
	if err = s.ConfigureWorkflow(ctx, r.ID, p); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, table := range []string{"aios_durable_events", "aios_operations"} {
			if _, err := s.db.Exec("DELETE FROM "+table+" WHERE run_id IN (SELECT id FROM aios_durable_runs WHERE document->>'RootID'=$1 AND id<>$1)", r.ID); err != nil {
				t.Error(err)
			}
		}
		if _, err := s.db.Exec("DELETE FROM aios_durable_runs WHERE document->>'RootID'=$1 AND id<>$1", r.ID); err != nil {
			t.Error(err)
		}
	})
	if err = s.Control(ctx, r.ID, "start"); err != nil {
		t.Fatal(err)
	}
	return s, claim(t, s, name, "parent-worker"), childProgram
}
func limits() WorkflowPolicy {
	return WorkflowPolicy{MaxDepth: 2, MaxDescendants: 8, MaxOutstanding: 4, MailboxCapacity: 8, MaxMessages: 32}
}
func childRequest(id, program string, caps []string) Delegation {
	return Delegation{ID: id, Spec: Spec{Name: "child", Program: program, CodeVersion: "1", Checkpoint: json.RawMessage(`0`), TokenBudget: 10, CostBudget: 5, CallBudget: 5, Capabilities: caps}}
}
func beginStep(t *testing.T, s *Store, r Run, pure bool) {
	t.Helper()
	if _, err := s.Plan(context.Background(), r.Lease(), intent(pure)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Dispatch(context.Background(), r.Lease()); err != nil {
		t.Fatal(err)
	}
}
func finishStep(t *testing.T, s *Store, r Run, next process.State, a *Actions) error {
	t.Helper()
	return s.Complete(context.Background(), r.Lease(), Outcome{Checkpoint: json.RawMessage(`1`), Result: json.RawMessage(`1`), Next: next, UsageKnown: true, Actions: a})
}
func childID(t *testing.T, s *Store, parent, request string) string {
	t.Helper()
	var id string
	if err := s.db.QueryRow(`SELECT child_id FROM aios_delegations WHERE parent_id=$1 AND request_id=$2`, parent, request).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}
func message(id, recipient string) Message {
	return Message{ID: id, Recipient: recipient, Type: "task.request", CorrelationID: "request-1", SchemaVersion: 1, Payload: json.RawMessage(`{"value":7}`), ExpiresAt: time.Now().Add(time.Hour)}
}

func TestWorkflowBudgetSettlementAndNotifications(t *testing.T) {
	s, parent, program := workflow(t, limits())
	ctx := context.Background()
	d := childRequest("child", program, []string{"read"})
	beginStep(t, s, parent, true)
	if err := finishStep(t, s, parent, process.Waiting, &Actions{Delegate: []Delegation{d}}); err != nil {
		t.Fatal(err)
	}
	reserved, _ := s.Get(ctx, parent.ID)
	if reserved.ReservedTokens != 10 || reserved.ReservedCalls != 5 || reserved.Calls != 1 {
		t.Fatal(reserved)
	}
	child := claim(t, s, program, "child-worker")
	if child.ParentID != parent.ID || child.Depth != 1 || child.RootID != parent.ID || HasCapabilities(child.Capabilities, []string{"message.send"}) {
		t.Fatal(child)
	}
	beginStep(t, s, child, false)
	if err := s.Complete(ctx, child.Lease(), outcome(process.Completed)); err != nil {
		t.Fatal(err)
	}
	settled, _ := s.Get(ctx, parent.ID)
	if settled.ReservedTokens != 0 || settled.ReservedCalls != 0 || settled.Calls != 2 || settled.TokensCharged != 2 || settled.CostCharged != 1 {
		t.Fatal(settled)
	}
	if n, err := s.DeliverFor(ctx, parent.Program, "1", 10); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	parent = claim(t, s, parent.Program, "parent-worker")
	inbox, err := s.Inbox(ctx, parent.Lease(), 10)
	if err != nil || len(inbox) != 1 || inbox[0].Sender != child.ID || inbox[0].Type != "runtime.child_result" {
		t.Fatal(inbox, err)
	}
	children, err := s.Children(ctx, parent.Lease(), "", 10)
	if err != nil || len(children) != 1 || !children[0].Settled || string(children[0].Result) != `{"ok": true}` {
		t.Fatal(children, err)
	}
	beginStep(t, s, parent, true)
	ack := Acknowledgement{Sender: child.ID, ID: "runtime.completed"}
	if err = finishStep(t, s, parent, process.Completed, &Actions{Acknowledge: []Acknowledgement{ack}}); err != nil {
		t.Fatal(err)
	}
	final, _ := s.Get(ctx, parent.ID)
	if final.Calls != 3 || final.ReservedCalls != 0 {
		t.Fatal(final)
	}
}

func TestTransactionalMessagingDedupeAndAuthority(t *testing.T) {
	s, parent, program := workflow(t, limits())
	ctx := context.Background()
	beginStep(t, s, parent, true)
	d := childRequest("child", program, []string{"message.send", "message.receive"})
	if err := finishStep(t, s, parent, process.Ready, &Actions{Delegate: []Delegation{d}}); err != nil {
		t.Fatal(err)
	}
	parent = claim(t, s, parent.Program, "parent")
	beginStep(t, s, parent, true)
	recipient := childID(t, s, parent.ID, "child")
	m := message("message-1", recipient)
	if err := finishStep(t, s, parent, process.Ready, &Actions{Send: []Message{m}}); err != nil {
		t.Fatal(err)
	}
	parent = claim(t, s, parent.Program, "parent")
	beginStep(t, s, parent, true)
	if err := finishStep(t, s, parent, process.Ready, &Actions{Send: []Message{m}, Delegate: []Delegation{d}}); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := s.db.QueryRow(`SELECT count(*) FROM aios_messages WHERE sender=$1`, parent.ID).Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
	parent = claim(t, s, parent.Program, "parent")
	beginStep(t, s, parent, true)
	changed := m
	changed.Payload = json.RawMessage(`{"value":8}`)
	checkErr(t, finishStep(t, s, parent, process.Ready, &Actions{Send: []Message{changed}}), ErrConflict)
	foreign, err := s.Create(ctx, Spec{Name: "foreign", Program: parent.Program, CodeVersion: "1", Checkpoint: json.RawMessage(`0`), CallBudget: 1})
	if err != nil {
		t.Fatal(err)
	}
	forged := message("foreign", foreign.ID)
	checkErr(t, finishStep(t, s, parent, process.Ready, &Actions{Send: []Message{forged}}), ErrDenied)
	badLease := parent.Lease()
	badLease.Generation++
	_, err = s.Inbox(ctx, badLease, 10)
	checkErr(t, err, ErrFence)
	if _, err = s.DeliverFor(ctx, program, "1", 100); err != nil {
		t.Fatal(err)
	}
	child := claim(t, s, program, "child")
	first, err := s.Inbox(ctx, child.Lease(), 10)
	if err != nil || len(first) != 1 {
		t.Fatal(first, err)
	}
	again, err := s.Inbox(ctx, child.Lease(), 10)
	if err != nil || len(again) != 1 {
		t.Fatal(again, err)
	}
	beginStep(t, s, child, true)
	ack := Acknowledgement{Sender: parent.ID, ID: m.ID}
	if err = finishStep(t, s, child, process.Waiting, &Actions{Acknowledge: []Acknowledgement{ack}}); err != nil {
		t.Fatal(err)
	}
	status, err := s.MessageStatus(ctx, parent.Lease(), m.ID)
	if err != nil || status != "acknowledged" {
		t.Fatal(status, err)
	}
}

func TestMailboxExpiryRevocationAndLimits(t *testing.T) {
	p := limits()
	p.MailboxCapacity = 1
	s, parent, program := workflow(t, p)
	ctx := context.Background()
	beginStep(t, s, parent, true)
	d := childRequest("child", program, []string{"message.receive"})
	if err := finishStep(t, s, parent, process.Ready, &Actions{Delegate: []Delegation{d}}); err != nil {
		t.Fatal(err)
	}
	parent = claim(t, s, parent.Program, "parent")
	beginStep(t, s, parent, true)
	recipient := childID(t, s, parent.ID, "child")
	m := message("first", recipient)
	checkErr(t, finishStep(t, s, parent, process.Ready, &Actions{Send: []Message{m, message("second", recipient)}}), ErrMailbox)
	var count int
	if err := s.db.QueryRow(`SELECT count(*) FROM aios_messages WHERE sender=$1`, parent.ID).Scan(&count); err != nil || count != 0 {
		t.Fatal("partial send survived rollback", count, err)
	}
	if err := finishStep(t, s, parent, process.Ready, &Actions{Send: []Message{m}}); err != nil {
		t.Fatal(err)
	}
	if err := s.GrantRoute(ctx, parent.ID, parent.ID, recipient, false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DeliverFor(ctx, program, "1", 10); err != nil {
		t.Fatal(err)
	}
	parent = claim(t, s, parent.Program, "parent")
	status, err := s.MessageStatus(ctx, parent.Lease(), m.ID)
	if err != nil || status != "rejected" {
		t.Fatal(status, err)
	}
	if err = s.GrantRoute(ctx, parent.ID, parent.ID, recipient, true); err != nil {
		t.Fatal(err)
	}
	beginStep(t, s, parent, true)
	expired := message("expires", recipient)
	if err = finishStep(t, s, parent, process.Ready, &Actions{Send: []Message{expired}}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`UPDATE aios_messages SET expires_at=clock_timestamp()-interval '1 second' WHERE sender=$1 AND id=$2`, parent.ID, expired.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.DeliverFor(ctx, program, "1", 10); err != nil {
		t.Fatal(err)
	}
	parent = claim(t, s, parent.Program, "parent")
	status, err = s.MessageStatus(ctx, parent.Lease(), expired.ID)
	if err != nil || status != "expired" {
		t.Fatal(status, err)
	}
}

func TestDelegationBoundsAndCancellation(t *testing.T) {
	p := limits()
	p.MaxOutstanding = 1
	p.MaxDepth = 1
	s, parent, program := workflow(t, p)
	ctx := context.Background()
	beginStep(t, s, parent, true)
	d := childRequest("child", program, []string{"spawn:" + program + ":1"})
	wide := d
	wide.Spec.Capabilities = []string{"root.admin"}
	checkErr(t, finishStep(t, s, parent, process.Waiting, &Actions{Delegate: []Delegation{wide}}), ErrDenied)
	expensive := d
	expensive.Spec.TokenBudget = 101
	checkErr(t, finishStep(t, s, parent, process.Waiting, &Actions{Delegate: []Delegation{expensive}}), ErrBudget)
	if err := finishStep(t, s, parent, process.Ready, &Actions{Delegate: []Delegation{d}}); err != nil {
		t.Fatal(err)
	}
	parent = claim(t, s, parent.Program, "parent")
	beginStep(t, s, parent, true)
	second := d
	second.ID = "second"
	checkErr(t, finishStep(t, s, parent, process.Waiting, &Actions{Delegate: []Delegation{second}}), ErrDelegation)
	child := claim(t, s, program, "child")
	beginStep(t, s, child, true)
	grand := d
	grand.Spec.TokenBudget = 0
	grand.Spec.CostBudget = 0
	grand.Spec.CallBudget = 1
	checkErr(t, finishStep(t, s, child, process.Waiting, &Actions{Delegate: []Delegation{grand}}), ErrDelegation)
	if err := s.Control(ctx, parent.ID, "cancel"); err != nil {
		t.Fatal(err)
	}
	current, _ := s.Get(ctx, child.ID)
	if !current.CancelRequested {
		t.Fatal("cancellation did not propagate")
	}
	if err := s.Abandon(ctx, child.Lease(), true); err != nil {
		t.Fatal(err)
	}
	if err := s.Abandon(ctx, parent.Lease(), true); err != nil {
		t.Fatal(err)
	}
	current, _ = s.Get(ctx, parent.ID)
	if current.State != process.Cancelled || current.ReservedCalls != 0 || current.Calls != 3 {
		t.Fatal(current)
	}
}

func TestUnknownChildKeepsReservationUntilReconciled(t *testing.T) {
	s, parent, program := workflow(t, limits())
	ctx := context.Background()
	beginStep(t, s, parent, true)
	if err := finishStep(t, s, parent, process.Waiting, &Actions{Delegate: []Delegation{childRequest("child", program, nil)}}); err != nil {
		t.Fatal(err)
	}
	child := claim(t, s, program, "child")
	beginStep(t, s, child, false)
	if err := s.Abandon(ctx, child.Lease(), false); err != nil {
		t.Fatal(err)
	}
	if err := s.Control(ctx, parent.ID, "cancel"); err != nil {
		t.Fatal(err)
	}
	root, _ := s.Get(ctx, parent.ID)
	if root.ReservedTokens != 10 || root.ReservedCalls != 5 {
		t.Fatal(root)
	}
	unknown, _ := s.Get(ctx, child.ID)
	if unknown.State != process.Suspended || !unknown.CancelRequested {
		t.Fatal(unknown)
	}
	op, err := s.Operation(ctx, child.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Resolve(ctx, child.ID, unknown.Version, op.ID, "verified", outcome(process.Completed)); err != nil {
		t.Fatal(err)
	}
	root, _ = s.Get(ctx, parent.ID)
	if root.ReservedCalls != 0 || root.TokensCharged != 2 || root.CostCharged != 1 || root.Calls != 2 {
		t.Fatal(root)
	}
}

func TestConcurrentCompletionCreatesOneChild(t *testing.T) {
	s, parent, program := workflow(t, limits())
	beginStep(t, s, parent, true)
	var wg sync.WaitGroup
	var mu sync.Mutex
	success := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := finishStep(t, s, parent, process.Waiting, &Actions{Delegate: []Delegation{childRequest("child", program, nil)}})
			if err == nil {
				mu.Lock()
				success++
				mu.Unlock()
			} else if !errors.Is(err, ErrFence) {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if success != 1 {
		t.Fatal(success)
	}
	var count int
	if err := s.db.QueryRow(`SELECT count(*) FROM aios_delegations WHERE parent_id=$1`, parent.ID).Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
}

func TestWorkflowActionBounds(t *testing.T) {
	if validCapabilities([]string{"x", "x"}) {
		t.Fatal("duplicate capability")
	}
	a := &Actions{}
	for i := 0; i < 17; i++ {
		a.Send = append(a.Send, Message{ID: fmt.Sprint(i)})
	}
	if validActions(a) {
		t.Fatal("unbounded batch")
	}
}

func TestConcurrentSendRespectsReservedNotificationSlots(t *testing.T) {
	p := limits()
	p.MailboxCapacity = 3
	s, parent, program := workflow(t, p)
	ctx := context.Background()
	beginStep(t, s, parent, true)
	a := childRequest("a", program, []string{"message.send"})
	b := a
	b.ID = "b"
	if err := finishStep(t, s, parent, process.Waiting, &Actions{Delegate: []Delegation{a, b}}); err != nil {
		t.Fatal(err)
	}
	first := claim(t, s, program, "first")
	second := claim(t, s, program, "second")
	beginStep(t, s, first, true)
	beginStep(t, s, second, true)
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for _, child := range []Run{first, second} {
		wg.Add(1)
		go func(child Run) {
			defer wg.Done()
			results <- finishStep(t, s, child, process.Waiting, &Actions{Send: []Message{message("request", parent.ID)}})
		}(child)
	}
	wg.Wait()
	close(results)
	ok, full := 0, 0
	for err := range results {
		if err == nil {
			ok++
		} else if errors.Is(err, ErrMailbox) {
			full++
		} else {
			t.Fatal(err)
		}
	}
	if ok != 1 || full != 1 {
		t.Fatal(ok, full)
	}
	report, err := s.WorkflowStatus(ctx, parent.ID)
	if err != nil || report.Messages != 3 || report.Outstanding != 2 {
		t.Fatal(report, err)
	}
}

func TestNestedCancellationRetainsUnknownGrandchildBudget(t *testing.T) {
	s, parent, program := workflow(t, limits())
	ctx := context.Background()
	beginStep(t, s, parent, true)
	d := childRequest("child", program, []string{"spawn:" + program + ":1"})
	if err := finishStep(t, s, parent, process.Waiting, &Actions{Delegate: []Delegation{d}}); err != nil {
		t.Fatal(err)
	}
	child := claim(t, s, program, "child")
	beginStep(t, s, child, true)
	grand := childRequest("grandchild", program, nil)
	grand.Spec.TokenBudget = 5
	grand.Spec.CostBudget = 3
	grand.Spec.CallBudget = 2
	if err := finishStep(t, s, child, process.Waiting, &Actions{Delegate: []Delegation{grand}}); err != nil {
		t.Fatal(err)
	}
	g := claim(t, s, program, "grandchild")
	beginStep(t, s, g, false)
	if err := s.Abandon(ctx, g.Lease(), false); err != nil {
		t.Fatal(err)
	}
	if err := s.Control(ctx, parent.ID, "cancel"); err != nil {
		t.Fatal(err)
	}
	report, err := s.WorkflowStatus(ctx, parent.ID)
	if err != nil || report.Outstanding != 2 || report.Root.ReservedTokens != 10 {
		t.Fatal(report, err)
	}
	unknown, err := s.Get(ctx, g.ID)
	if err != nil || unknown.State != process.Suspended || !unknown.CancelRequested {
		t.Fatal(unknown, err)
	}
	op, err := s.Operation(ctx, g.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Resolve(ctx, g.ID, unknown.Version, op.ID, "verified-grandchild", outcome(process.Completed)); err != nil {
		t.Fatal(err)
	}
	report, err = s.WorkflowStatus(ctx, parent.ID)
	if err != nil || report.Outstanding != 0 || report.Root.ReservedTokens != 0 || report.Root.TokensCharged != 2 || report.Root.CostCharged != 1 || report.Root.Calls != 3 {
		t.Fatal(report, err)
	}
	for _, m := range report.Members {
		if m.State != process.Cancelled {
			t.Fatal(m)
		}
	}
}

func TestOrdinaryMessageCannotOccupyCompletionID(t *testing.T) {
	s, parent, program := workflow(t, limits())
	ctx := context.Background()
	beginStep(t, s, parent, true)
	if err := finishStep(t, s, parent, process.Waiting, &Actions{Delegate: []Delegation{childRequest("child", program, []string{"message.send"})}}); err != nil {
		t.Fatal(err)
	}
	child := claim(t, s, program, "child")
	beginStep(t, s, child, true)
	for _, m := range []Message{message("runtime.completed", parent.ID), func() Message { m := message("normal", parent.ID); m.Type = "runtime.child_result"; return m }()} {
		checkErr(t, finishStep(t, s, child, process.Completed, &Actions{Send: []Message{m}}), ErrInvalid)
	}
	if err := finishStep(t, s, child, process.Completed, nil); err != nil {
		t.Fatal(err)
	}
	report, err := s.WorkflowStatus(ctx, parent.ID)
	if err != nil || report.Outstanding != 0 || report.Root.ReservedCalls != 0 || report.Messages != 1 {
		t.Fatal(report, err)
	}
	if _, err = s.DeliverFor(ctx, parent.Program, "1", 10); err != nil {
		t.Fatal(err)
	}
	parent = claim(t, s, parent.Program, "parent")
	inbox, err := s.Inbox(ctx, parent.Lease(), 10)
	if err != nil || len(inbox) != 1 || inbox[0].ID != "runtime.completed" || inbox[0].Type != "runtime.child_result" {
		t.Fatal(inbox, err)
	}
}
