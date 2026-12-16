package main

import (
	"bytes"
	"encoding/json"
	"io"
	"testing"
)

func TestSimulationConservesWorkAndIsReproducible(t *testing.T) {
	var a, b bytes.Buffer
	if err := simulate(&a, 10, 42, false); err != nil {
		t.Fatal(err)
	}
	if err := simulate(&b, 10, 42, false); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a.Bytes(), b.Bytes()) {
		t.Fatal("seeded run changed")
	}
	dec := json.NewDecoder(&a)
	counts := map[string]int{}
	last := map[string]float64{}
	steps := map[string]float64{}
	for {
		var row map[string]any
		err := dec.Decode(&row)
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		p := row["policy"].(string)
		id := p + "/" + row["agent"].(string)
		if row["step"].(float64) != steps[id]+1 {
			t.Fatal("duplicated/lost step")
		}
		steps[id]++
		if row["finish_ns"].(float64) != last[p]+row["service_ns"].(float64) {
			t.Fatal("service work not conserved")
		}
		last[p] = row["finish_ns"].(float64)
		if row["wait_ns"].(float64) < 0 {
			t.Fatal("negative wait")
		}
		counts[p]++
	}
	for _, p := range []string{"fcfs", "rr", "priority", "token"} {
		if counts[p] != 50 || last[p] != last["fcfs"] {
			t.Fatal("unequal workloads", p)
		}
	}
}

func TestSummarySingleAgent(t *testing.T) {
	var out bytes.Buffer
	if err := simulate(&out, 1, 42, true); err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(&out)
	for range 4 {
		var row map[string]any
		if err := dec.Decode(&row); err != nil {
			t.Fatal(err)
		}
		if row["mean_wait_ms"].(float64) != 0 || row["jain_first_n_dispatches"].(float64) != 1 || row["operations"].(float64) != 5 {
			t.Fatal(row)
		}
	}
}
