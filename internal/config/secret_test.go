package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSecret(t *testing.T) {
	const key = "AIOS_TEST_FILE_SECRET"
	p := filepath.Join(t.TempDir(), "credential")
	if err := os.WriteFile(p, []byte("private-value\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(key+"_FILE", p)
	if got, err := Secret(key); err != nil || got != "private-value" {
		t.Fatal("file secret not loaded")
	}
	if err := os.WriteFile(p, []byte(strings.Repeat("x", 4097)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Secret(key); err == nil {
		t.Fatal("oversized secret accepted")
	}
	t.Setenv(key, "private-value")
	if _, err := Secret(key); err == nil || strings.Contains(err.Error(), "private-value") {
		t.Fatal("ambiguous configuration accepted or leaked")
	}
}
