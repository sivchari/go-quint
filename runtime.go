package quint

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/sivchari/quintwasm2go/evaluator"
	"github.com/sivchari/quintwasm2go/evaluator/base"
)

// Analysis exposes the type checker's maps keyed by Quint IR id.
type Analysis struct {
	Types   map[string]json.RawMessage
	Effects map[string]json.RawMessage
	Modes   map[string]string
}

// Analyze returns the full Quint analysis, including effects and modes.
func (s *Spec) Analyze() (*Analysis, error) {
	data, err := invoke("typecheck", s.source)
	if err != nil {
		return nil, err
	}
	var out Analysis
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SourceMap returns Quint's compact mapping from IR identifiers to source positions.
func (s *Spec) SourceMap() (json.RawMessage, error) {
	req := s.source
	req.SourceMap = true
	res, err := execute("parse", req)
	return res.SourceMap, err
}

// Documentation describes a named declaration.
type Documentation struct{ Name, Signature, Documentation string }

// Docs groups the official documentation by module and declaration name.
func (s *Spec) Docs() (map[string]map[string]Documentation, error) {
	res, err := execute("docs", s.source)
	return res.Docs, err
}

// CompileOptions controls the compiler. By default it flattens imports.
// For TLA+ supply a printer that sends the prepared JSON to Apalache.
type CompileOptions struct {
	Main        string
	Init        string
	Step        string
	Invariants  []string
	Temporal    string
	Unflattened bool
	TLAPlus     func(input string) (string, error)
}

// Compilation contains the main module and lookup tables for JSON output,
// or the postprocessed TLA+ text when using a printer.
type Compilation struct {
	IR    []Module
	Table map[string]json.RawMessage
	Analysis
	TLA string
}

// Compile flattens the main module or prints it with the supplied TLA+ service.
func (s *Spec) Compile(options CompileOptions) (*Compilation, error) {
	req := s.source
	req.Main, req.Init, req.Step = options.Main, options.Init, options.Step
	req.Invariants = options.Invariants
	req.Temporal = options.Temporal
	flatten := !options.Unflattened
	req.Flatten = &flatten
	if options.TLAPlus != nil {
		req.Target = "tlaplus"
	}
	data, err := invoke("compile", req)
	if err != nil {
		return nil, err
	}
	if options.TLAPlus != nil {
		var prepared struct{ Apalache string }
		if err := json.Unmarshal(data, &prepared); err != nil {
			return nil, err
		}
		if prepared.Apalache == "" {
			return nil, fmt.Errorf("quint: missing Apalache input")
		}
		tla, err := options.TLAPlus(prepared.Apalache)
		if err != nil {
			return nil, err
		}
		data, err = invoke("postprocessTlaplus", request{TLA: tla})
		if err != nil {
			return nil, err
		}
	}
	var out Compilation
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Evaluate returns a Quint IR value from TypeScript or an ITF value from Rust.
func (s *Spec) Evaluate(options Options, expression string) (Value, error) {
	values, err := s.REPL(options, []string{expression})
	if err != nil {
		return nil, err
	}
	if len(values) != 1 || string(values[0]) == "null" {
		return nil, fmt.Errorf("quint: expected an expression")
	}
	return values[0], nil
}

// REPL evaluates a sequence in one session. A new call starts a fresh session.
func (s *Spec) REPL(options Options, inputs []string) ([]Value, error) {
	req := s.source
	req.Options, req.Inputs = options, inputs
	res, err := execute("repl", req)
	if err != nil {
		return nil, err
	}
	if res.Status != Prepared {
		return res.Values, nil
	}
	output, err := runRust(res.Command, strings.Join(res.Inputs, "\n")+"\n")
	if err != nil {
		return nil, err
	}
	for line := range bytes.SplitSeq(bytes.TrimSpace(output), []byte("\n")) {
		var reply struct {
			Response, Message string
			OK, Err           json.RawMessage
		}
		if err := json.Unmarshal(line, &reply); err != nil {
			return nil, err
		}
		if reply.Message != "" || len(reply.Err) > 0 {
			return nil, fmt.Errorf("quint: Rust evaluation: %s %s", reply.Message, reply.Err)
		}
		if reply.Response == "EvaluationResult" {
			res.Values = append(res.Values, reply.OK)
		}
	}
	return res.Values, nil
}

// TestResult preserves per-test diagnostics and backend-specific trace JSON.
type TestResult struct {
	Passed, Failed, Ignored []string
	Results, Traces         []json.RawMessage
}

// Test executes matching Quint tests. An empty match selects names ending in Test.
func (s *Spec) Test(options Options, match string) (*TestResult, error) {
	req := s.source
	req.Options, req.Match = options, match
	data, err := invoke("test", req)
	if err != nil {
		return nil, err
	}
	var res struct {
		TestResult
		Command string
		Inputs  []string
	}
	if err := json.Unmarshal(data, &res); err != nil {
		return nil, err
	}
	for _, input := range res.Inputs {
		data, err := runRust(res.Command, input)
		if err != nil {
			return nil, err
		}
		var test struct {
			Name, Status string
			Traces       []json.RawMessage
		}
		if err := json.Unmarshal(data, &test); err != nil {
			return nil, err
		}
		switch test.Status {
		case "passed":
			res.Passed = append(res.Passed, test.Name)
		case "failed":
			res.Failed = append(res.Failed, test.Name)
		case "ignored":
			res.Ignored = append(res.Ignored, test.Name)
		default:
			return nil, fmt.Errorf("quint: unknown test status %q", test.Status)
		}
		res.Results = append(res.Results, data)
		res.Traces = append(res.Traces, test.Traces...)
	}
	return &res.TestResult, nil
}

func runRust(command, input string) (output []byte, err error) {
	var stdout, stderr bytes.Buffer
	m := evaluator.NewWithWASI(base.NewWASI(base.WASIConfig{
		Args: []string{"evaluator", command}, Stdin: strings.NewReader(input), Stdout: &stdout, Stderr: &stderr,
	}))
	defer base.ReleaseMemory(m)
	// A nonzero WASI exit is an evaluator error, not a host panic.
	defer func() {
		if failure := recover(); failure != nil {
			exit, ok := failure.(*base.WasiExitError)
			if !ok {
				panic(failure)
			}
			err = fmt.Errorf("quint: %s: %w: %s", command, exit, stderr.String())
		}
	}()
	evaluator.Start(m)
	if stdout.Len() == 0 {
		return nil, fmt.Errorf("quint: %s: %s", command, stderr.String())
	}
	return stdout.Bytes(), nil
}
