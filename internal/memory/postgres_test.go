package memory_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/MeemMMorshed/AIOS/internal/contextmgr"
	"github.com/MeemMMorshed/AIOS/internal/memory"
)

func TestPostgresIsolationAndPersistence(t *testing.T) {
	dsn := os.Getenv("AIOS_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("AIOS_TEST_POSTGRES_DSN required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	store, err := memory.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err = store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	owner := fmt.Sprintf("owner-%d", time.Now().UnixNano())
	alice, _ := store.ForPrincipal(owner)
	bob, _ := store.ForPrincipal(owner + "-bob")
	record := memory.Record{Namespace: "facts", ID: "fact", RunID: "run", Kind: "episodic", SchemaVersion: 1, Payload: "private zebra"}
	if _, err = alice.Put(ctx, record, 0); err != nil {
		t.Fatal(err)
	}
	defer alice.Delete(context.Background(), "facts", "fact")
	if _, err = bob.Get(ctx, owner, "facts", "fact"); !errors.Is(err, memory.ErrUnavailable) {
		t.Fatal(err)
	}
	found, err := bob.Search(ctx, "facts", "zebra", 10)
	if err != nil || len(found) != 0 {
		t.Fatal(found, err)
	}
	forged := record
	forged.Owner = owner
	if _, err = bob.Put(ctx, forged, 0); !errors.Is(err, memory.ErrUnavailable) {
		t.Fatal(err)
	}
	invalid := record
	invalid.SchemaVersion = 2
	if _, err = alice.Put(ctx, invalid, 0); err == nil {
		t.Fatal("unsupported schema version accepted")
	}
	if err = bob.Grant(ctx, "facts", "fact", owner+"-bob", true); !errors.Is(err, memory.ErrUnavailable) {
		t.Fatal(err)
	}
	if err = alice.Grant(ctx, "facts", "fact", owner+"-bob", true); err != nil {
		t.Fatal(err)
	}
	if _, err = bob.Get(ctx, owner, "facts", "fact"); err != nil {
		t.Fatal(err)
	}
	manager := contextmgr.Manager{Count: contextmgr.EstimateBytes}
	selection, err := manager.Retrieve(ctx, contextmgr.Conversation{RunID: "run", Groups: []contextmgr.Group{{Messages: []contextmgr.Message{{Role: "user", Content: "question"}}}}}, contextmgr.Options{InputBudget: 4096}, bob, "facts", "zebra", 10)
	if err != nil || len(selection.Groups) != 2 {
		t.Fatal(selection, err)
	}
	if err = alice.Grant(ctx, "facts", "fact", owner+"-bob", false); err != nil {
		t.Fatal(err)
	}
	found, err = bob.Search(ctx, "facts", "zebra", 10)
	if err != nil || len(found) != 0 {
		t.Fatal("revoked data returned by search", found, err)
	}
	if _, err = alice.Get(ctx, owner, "different-namespace", "fact"); !errors.Is(err, memory.ErrUnavailable) {
		t.Fatal("namespace isolation failed", err)
	}
	if _, err = bob.Get(ctx, owner, "facts", "fact"); !errors.Is(err, memory.ErrUnavailable) {
		t.Fatal(err)
	}
	// Concurrent writers holding the same revision must not lose updates silently.
	results := make(chan error, 2)
	var writers sync.WaitGroup
	for range 2 {
		writers.Add(1)
		go func() { defer writers.Done(); _, e := alice.Put(ctx, record, 1); results <- e }()
	}
	writers.Wait()
	close(results)
	success, conflict := 0, 0
	for e := range results {
		if e == nil {
			success++
		} else if errors.Is(e, memory.ErrConflict) {
			conflict++
		} else {
			t.Fatal(e)
		}
	}
	if success != 1 || conflict != 1 {
		t.Fatal(success, conflict)
	}
	past := time.Now().Add(-time.Hour)
	record.ExpiresAt = &past
	if _, err = alice.Put(ctx, record, 2); err != nil {
		t.Fatal(err)
	}
	if _, err = alice.Get(ctx, owner, "facts", "fact"); !errors.Is(err, memory.ErrUnavailable) {
		t.Fatal(err)
	}
	found, err = alice.Search(ctx, "facts", "zebra", 10)
	if err != nil || len(found) != 0 {
		t.Fatal(found, err)
	}
	conversation := contextmgr.Conversation{RunID: "saved-run", Groups: []contextmgr.Group{{Messages: []contextmgr.Message{{Role: "user", Content: "persist me"}}}}}
	if _, err = contextmgr.Save(ctx, alice, conversation, 0); err != nil {
		t.Fatal(err)
	}
	defer alice.Delete(context.Background(), "context", "saved-run")
	reopened, err := memory.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	restored, _ := reopened.ForPrincipal(owner)
	loaded, revision, err := contextmgr.Load(ctx, restored, owner, "saved-run")
	if err != nil || revision != 1 || loaded.Groups[0].Messages[0].Content != "persist me" {
		t.Fatal(loaded, revision, err)
	}
	if _, _, err = contextmgr.Load(ctx, bob, owner, "saved-run"); !errors.Is(err, memory.ErrUnavailable) {
		t.Fatal(err)
	}
}
