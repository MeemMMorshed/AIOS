// Package benchmarks exposes preserved synthetic observations, never invented live data.
package benchmarks

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/json"
	"io"
)

//go:embed results/evaluation-20261221/evaluation.jsonl.gz
var observations []byte

func Summaries() ([]map[string]any, error) {
	reader, err := gzip.NewReader(bytes.NewReader(observations))
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	decoder := json.NewDecoder(io.LimitReader(reader, 32<<20))
	rows := []map[string]any{}
	for {
		var row map[string]any
		if err = decoder.Decode(&row); err == io.EOF {
			return rows, nil
		} else if err != nil {
			return nil, err
		}
		if row["kind"] != "task" {
			rows = append(rows, row)
		}
	}
}
