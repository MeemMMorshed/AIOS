package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
)

// Decode rejects unknown fields, duplicate keys, trailing values and excessive nesting.
// Each tool additionally checks required fields and semantic bounds.
func Decode(raw json.RawMessage, target any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	if err := uniqueValue(d, 0); err != nil {
		return ErrArguments
	}
	if _, err := d.Token(); err != io.EOF {
		return ErrArguments
	}
	// encoding/json accepts case-insensitive field matches; schemas do not.
	t := reflect.TypeOf(target)
	if t.Kind() == reflect.Pointer && t.Elem().Kind() == reflect.Struct {
		var fields map[string]json.RawMessage
		if json.Unmarshal(raw, &fields) != nil || fields == nil {
			return ErrArguments
		}
		allowed := map[string]bool{}
		t = t.Elem()
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			name := strings.Split(f.Tag.Get("json"), ",")[0]
			if name == "" {
				name = f.Name
			}
			allowed[name] = true
		}
		for name := range fields {
			if !allowed[name] {
				return ErrArguments
			}
		}
	}
	d = json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(target); err != nil {
		return ErrArguments
	}
	return nil
}

func uniqueValue(d *json.Decoder, depth int) error {
	if depth > 16 {
		return ErrArguments
	}
	t, err := d.Token()
	if err != nil {
		return err
	}
	delim, ok := t.(json.Delim)
	if !ok {
		return nil
	}
	if delim != '{' && delim != '[' {
		return ErrArguments
	}
	seen := map[string]bool{}
	for d.More() {
		if delim == '{' {
			k, err := d.Token()
			if err != nil {
				return err
			}
			key, ok := k.(string)
			if !ok || seen[key] {
				return ErrArguments
			}
			seen[key] = true
		}
		if err := uniqueValue(d, depth+1); err != nil {
			return err
		}
	}
	_, err = d.Token()
	return err
}

type calculation struct {
	Operation string   `json:"operation"`
	A         *float64 `json:"a"`
	B         *float64 `json:"b"`
}
type numberResult struct {
	Value *float64 `json:"value"`
}

func Calculator() Definition {
	validate := func(raw json.RawMessage) error {
		var a calculation
		if Decode(raw, &a) != nil || a.A == nil || a.B == nil || (a.Operation != "add" && a.Operation != "multiply") {
			return ErrArguments
		}
		return nil
	}
	return Definition{
		Name: "calculator", Version: "1", Description: "Add or multiply two finite numbers", Resource: "arithmetic", Effects: "none", ReadOnly: true,
		InputSchema:  json.RawMessage(`{"type":"object","properties":{"operation":{"enum":["add","multiply"]},"a":{"type":"number"},"b":{"type":"number"}},"required":["operation","a","b"],"additionalProperties":false}`),
		OutputSchema: json.RawMessage(`{"type":"object","properties":{"value":{"type":"number"}},"required":["value"],"additionalProperties":false}`),
		Timeout:      time.Second, MaxInput: 1024, MaxOutput: 128, Calls: 100, Concurrency: 4, Validate: validate,
		ValidateOutput: func(raw json.RawMessage) error {
			var v numberResult
			if Decode(raw, &v) != nil || v.Value == nil {
				return ErrOutput
			}
			return nil
		},
		Execute: func(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
			var a calculation
			if err := Decode(raw, &a); err != nil {
				return nil, err
			}
			v := *a.A + *a.B
			if a.Operation == "multiply" {
				v = *a.A * *a.B
			}
			if math.IsInf(v, 0) || math.IsNaN(v) {
				return nil, ErrOutput
			}
			return json.Marshal(numberResult{&v})
		},
	}
}

type fileRequest struct {
	Path string `json:"path"`
}
type fileResult struct {
	Text *string `json:"text"`
}

// FileReader opens a persistent OS root handle. The host closes it after executions stop.
// os.Root prevents traversal and symlink escapes, including concurrent symlink swaps.
// Roots must be host-managed regular-file trees (no device nodes, FIFOs or mounts).
func FileReader(name, directory string, restricted bool) (Definition, func() error, error) {
	root, err := os.OpenRoot(directory)
	if err != nil {
		return Definition{}, nil, err
	}
	const limit = 32 * 1024
	d := Definition{
		Name: name, Version: "1", Description: "Read a bounded UTF-8 document from an approved root", Resource: directory, Effects: "read file", ReadOnly: true, Restricted: restricted,
		InputSchema:  json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}},"required":["path"],"additionalProperties":false}`),
		OutputSchema: json.RawMessage(`{"type":"object","properties":{"text":{"type":"string"}},"required":["text"],"additionalProperties":false}`),
		Timeout:      time.Second, MaxInput: 4096, MaxOutput: 6*limit + 32, Calls: 100, Concurrency: 4,
		Validate: func(raw json.RawMessage) error {
			var a fileRequest
			if Decode(raw, &a) != nil || !filepath.IsLocal(a.Path) || a.Path == "." {
				return ErrArguments
			}
			return nil
		},
		ValidateOutput: func(raw json.RawMessage) error {
			var v fileResult
			if Decode(raw, &v) != nil || v.Text == nil {
				return ErrOutput
			}
			return nil
		},
		Execute: func(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
			var a fileRequest
			if err := Decode(raw, &a); err != nil {
				return nil, err
			}
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			info, err := root.Stat(a.Path)
			if err != nil || !info.Mode().IsRegular() {
				return nil, ErrExecution
			}
			f, err := root.OpenFile(a.Path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
			if err != nil {
				return nil, err
			}
			defer f.Close()
			info, err = f.Stat()
			if err != nil || !info.Mode().IsRegular() {
				return nil, ErrExecution
			}
			b, err := io.ReadAll(io.LimitReader(f, limit+1))
			if err != nil {
				return nil, err
			}
			if len(b) > limit || !utf8.Valid(b) {
				return nil, ErrOutput
			}
			text := string(b)
			return json.Marshal(fileResult{&text})
		},
	}
	return d, root.Close, nil
}
