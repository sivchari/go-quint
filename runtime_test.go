package quint_test

import (
	"encoding/json"
	"testing"

	"github.com/sivchari/go-quint"
)

func TestRuntime(t *testing.T) {
	spec, err := quint.Parse(`module demo {
 /// Initial value
 pure val base = 1
 var n: int
 action init = n' = base
 action step = n' = n + 1
 run incTest = init.then(step)
 }`)
	if err != nil {
		t.Fatal(err)
	}
	docs, err := spec.Docs()
	if err != nil || docs["demo"]["base"].Documentation != "Initial value" {
		t.Fatalf("docs: %v %v", docs, err)
	}
	compiled, err := spec.Compile(quint.CompileOptions{})
	if err != nil || len(compiled.IR) != 1 {
		t.Fatalf("compile: %v %v", compiled, err)
	}
	for _, backend := range []string{"typescript", "rust"} {
		t.Run(backend, func(t *testing.T) {
			opts := quint.Options{Backend: backend, MaxSteps: 2, Seed: 42}
			res, err := spec.Simulate(opts)
			if err != nil {
				t.Fatal(err)
			}
			got, err := quint.BigInt(res.Traces[0].States[2].Variables["n"])
			if err != nil || got.String() != "3" {
				t.Fatalf("state: %v %v", got, err)
			}
			result, err := spec.Test(opts, "incTest")
			if err != nil || len(result.Passed) != 1 {
				t.Fatalf("test: %v %v", result, err)
			}
			values, err := spec.REPL(opts, []string{"init", "step", "n"})
			if err != nil || len(values) != 3 || !json.Valid(values[2]) {
				t.Fatalf("repl: %s %v", values, err)
			}
			var n struct {
				IR  string `json:"value"`
				ITF string `json:"#bigint"`
			}
			if err := json.Unmarshal(values[2], &n); err != nil || n.IR+n.ITF != "2" {
				t.Fatalf("n after step: %s, %v", values[2], err)
			}
		})
	}
}
