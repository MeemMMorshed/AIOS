package evaluation

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/MeemMMorshed/AIOS/internal/memory"
)

func TestPostgresContextEvaluation(t *testing.T) {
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
	session, err := store.ForPrincipal(fmt.Sprintf("eval-test-%d", time.Now().UnixNano()))
	if err != nil {
		t.Fatal(err)
	}
	d, err := Fixtures()
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		for _, c := range d.Contexts {
			for i := range c.Facts {
				_ = session.Delete(context.Background(), c.ID, fmt.Sprint(i))
			}
		}
	}()
	var out bytes.Buffer
	if err = Context(ctx, NewWriter(&out), d, session); err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, row := range rows(t, &out) {
		if row["strategy"] == "retrieval" && row["budget_bytes"] == float64(1024) {
			found++
			if row["success"] != true {
				t.Fatal(row)
			}
		}
	}
	if found != len(d.Contexts) {
		t.Fatal("missing retrieval observations", found)
	}
}
