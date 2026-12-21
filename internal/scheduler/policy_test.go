package scheduler

import (
	"fmt"
	"testing"
	"time"
)

func TestPolicies(t *testing.T) {
	now := time.Unix(100, 0)
	q := []Work{{ID: "a", Agent: "a", Priority: 0, Tokens: 8, ReadyAt: now}, {ID: "b", Agent: "b", Priority: 9, Tokens: 2, ReadyAt: now}}
	for _, tc := range []struct {
		name string
		want int
	}{{"fcfs", 0}, {"rr", 0}, {"priority", 1}, {"token", 1}} {
		p, err := New(tc.name, time.Second)
		if err != nil {
			t.Fatal(err)
		}
		if got := p.Select(q, now, 10); got != tc.want {
			t.Fatalf("%s: %d", tc.name, got)
		}
		if tc.name == "rr" && p.Select(q, now, 10) != 1 {
			t.Fatal("RR did not rotate agents")
		}
		if p.Select(q, now, 1) != -1 {
			t.Fatal("ineligible request selected")
		}
	}
}

func TestAgingAndFIFOAmongAged(t *testing.T) {
	now := time.Unix(100, 0)
	for _, name := range []string{"priority", "token"} {
		p, _ := New(name, time.Second)
		q := []Work{{Agent: "old", Tokens: 8, ReadyAt: now.Add(-2 * time.Second)}, {Agent: "new", Priority: 100, Tokens: 1, ReadyAt: now}}
		if p.Select(q, now, 10) != 0 {
			t.Fatal("aged request starved", name)
		}
		if p.Select(q, now, 2) != 1 {
			t.Fatal("aging bypassed eligibility")
		}
		q[1].ReadyAt = now.Add(-3 * time.Second)
		if p.Select(q, now, 10) != 1 {
			t.Fatal("oldest eligible aged request did not win", name)
		}
		q[1].ReadyAt = q[0].ReadyAt
		if p.Select(q, now, 10) != 0 {
			t.Fatal("aging tie did not preserve queue order", name)
		}
	}
}

func BenchmarkSelection(b *testing.B) {
	for _, name := range []string{"fcfs", "rr", "priority", "token"} {
		b.Run(name, func(b *testing.B) {
			p, _ := New(name, time.Second)
			now := time.Unix(100, 0)
			q := make([]Work, 100)
			for i := range q {
				q[i] = Work{Agent: fmt.Sprint(i), Priority: i % 10, Tokens: int64(i + 1), ReadyAt: now}
			}
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				p.Select(q, now, 100)
			}
		})
	}
}

func TestRoundRobinBacklog(t *testing.T) {
	now := time.Unix(0, 0)
	p, _ := New("rr", time.Second)
	q := []Work{{ID: "a1", Agent: "a", ReadyAt: now}, {ID: "a2", Agent: "a", ReadyAt: now}, {ID: "b1", Agent: "b", ReadyAt: now}}
	for _, want := range []string{"a1", "b1", "a2"} {
		i := p.Select(q, now, 0)
		if i < 0 || q[i].ID != want {
			t.Fatalf("want %s, selected %d", want, i)
		}
		q = append(q[:i], q[i+1:]...)
	}
	if p.Select(q, now, 0) != -1 {
		t.Fatal("empty selection")
	}
}

func TestFCFSFirstEligible(t *testing.T) {
	now := time.Unix(100, 0)
	for _, name := range []string{"fcfs", ""} {
		p, err := New(name, time.Second)
		if err != nil {
			t.Fatal(err)
		}
		q := []Work{{Tokens: -1}, {Tokens: 11}, {Tokens: 8, Priority: -10, ReadyAt: now}, {Tokens: 1, Priority: 100, ReadyAt: now.Add(-time.Hour)}}
		if p.Select(q, now, 10) != 2 || p.Select(q, now, 1) != 3 || p.Select(q, now, 0) != -1 || p.Select(nil, now, 10) != -1 {
			t.Fatal("FCFS changed eligibility or queue ordering")
		}
	}
}
