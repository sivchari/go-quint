package quint_test

import (
	"errors"
	"testing"

	"github.com/sivchari/go-quint"
)

func TestSimulate(t *testing.T) {
	spec, err := quint.Parse(`module pick {
    var n: int
    action init = n' = 0
    action add(amount: int): bool = n' = n + amount
    action step = { nondet amount = Set(1, 2, 3).oneOf() add(amount) }
    invariant zero = n == 0
}`)
	if err != nil {
		t.Fatal(err)
	}
	result, err := spec.Simulate(quint.Options{Seed: 42, MaxSteps: 3})
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != quint.Violation || len(result.Traces) != 1 {
		t.Fatalf("expected a counterexample, got %+v", result)
	}
	states := result.Traces[0].States
	if len(states) != 2 || len(states[0].Picks) != 0 || states[0].Action != "init" {
		t.Fatalf("unexpected trace: %+v", states)
	}
	last := states[1]
	if last.Action != "step" || last.Index != 1 || len(last.Variables) != 1 {
		t.Fatalf("unexpected step: %+v", last)
	}
	for _, value := range []quint.Value{last.Picks["amount"], last.Variables["n"]} {
		n, err := quint.BigInt(value)
		if err != nil || n.String() != "2" {
			t.Fatalf("expected Quint's seed 42 choice of 2, got %v (%v)", n, err)
		}
	}
}

func TestImportsAndTypes(t *testing.T) {
	files := map[string]string{
		"lib.qnt": "module lib { pure val initial = 9007199254740992 }",
		"main.qnt": `module main {
      import lib.* from "./lib"
      var n: int
      action init = n' = initial
      action step = n' = n + 1
    }`,
	}
	spec, err := quint.ParseFiles("main.qnt", files)
	if err != nil {
		t.Fatal(err)
	}
	clear(files)
	if err := spec.TypeCheck(); err != nil {
		t.Fatal(err)
	}
	types, err := spec.Types()
	if err != nil {
		t.Fatal(err)
	}
	var variableID string
	for _, module := range spec.Modules {
		for _, decl := range module.Declarations {
			if module.Name == "main" && decl.Name == "n" {
				variableID = decl.ID
			}
		}
	}
	if variableID == "" || types[variableID].Kind != "int" {
		t.Fatalf("missing int for variable %q: %+v", variableID, types)
	}
	res, err := spec.Simulate(quint.Options{Main: "main", MaxSteps: 1, MaxSamples: 2, NTraces: 2})
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != quint.OK || len(res.Traces) != 2 || res.Samples != 2 {
		t.Fatalf("unexpected result: %+v", res)
	}
	n, err := quint.BigInt(res.Traces[0].States[1].Variables["n"])
	if err != nil || n.String() != "9007199254740993" {
		t.Fatalf("wrong integer: %v (%v)", n, err)
	}
}

func TestErrors(t *testing.T) {
	_, err := quint.Parse("module bad {")
	checkStage(t, err, "parse")
	spec, err := quint.Parse("module bad { var n: int action init = n' = true }")
	if err != nil {
		t.Fatal(err)
	}
	checkStage(t, spec.TypeCheck(), "typecheck")
	if _, err := quint.BigInt(quint.Value("false")); err == nil {
		t.Fatal("accepted a boolean as an integer")
	}
}

func checkStage(t *testing.T, err error, stage string) {
	t.Helper()
	var failure *quint.Error
	if !errors.As(err, &failure) || failure.Stage != stage || len(failure.Diagnostics) == 0 {
		t.Fatalf("expected %s diagnostics, got %v", stage, err)
	}
}
