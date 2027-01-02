// Package quint parses, type-checks and simulates Quint specifications.
package quint

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"sync"

	"github.com/sivchari/quintwasm2go"
)

// Module contains the declarations of a parsed Quint module.
type Module struct {
	ID           string
	Name         string
	Declarations []Declaration
}

// Declaration retains its expression and type annotation as Quint IR.
type Declaration struct {
	ID             string
	Kind           string
	Name           string
	Qualifier      string
	Expr           json.RawMessage
	TypeAnnotation json.RawMessage
}

// Type holds the kind and full Quint encoding of an inferred type.
type Type struct {
	Kind string
	Raw  json.RawMessage
}

// Spec is a snapshot of a specification and its imported sources.
type Spec struct {
	Modules []Module
	source  request
	infer   func() (map[string]Type, error)
}

// Parse reads a self-contained Quint specification.
func Parse(source string) (*Spec, error) {
	return ParseFiles("input.qnt", map[string]string{"input.qnt": source})
}

// ParseFiles resolves imports using slash-separated paths relative to the entry file.
func ParseFiles(entry string, files map[string]string) (*Spec, error) {
	source, ok := files[entry]
	if !ok || entry == "" {
		return nil, fmt.Errorf("quint: missing entry file %q", entry)
	}
	imports := maps.Clone(files)
	delete(imports, entry)
	req := request{File: entry, Source: source, Files: imports}
	result, err := execute("parse", req)
	if err != nil {
		return nil, err
	}
	spec := &Spec{Modules: result.IR, source: req}
	spec.infer = sync.OnceValues(func() (map[string]Type, error) {
		checked, err := execute("typecheck", req)
		if err != nil {
			return nil, err
		}
		types := make(map[string]Type, len(checked.Types))
		for id, scheme := range checked.Types {
			var typ Type
			if err := json.Unmarshal(scheme.Type, &typ); err != nil {
				return nil, fmt.Errorf("quint: type %s: %w", id, err)
			}
			typ.Raw = scheme.Type
			types[id] = typ
		}
		return types, nil
	})
	return spec, nil
}

// TypeCheck checks types and effects. The result is cached per specification.
func (s *Spec) TypeCheck() error {
	_, err := s.infer()
	return err
}

// Types returns inferred types keyed by Quint IR identifier.
func (s *Spec) Types() (map[string]Type, error) {
	types, err := s.infer()
	if err != nil {
		return nil, err
	}
	out := maps.Clone(types)
	for id, typ := range out {
		typ.Raw = bytes.Clone(typ.Raw)
		out[id] = typ
	}
	return out, nil
}

// Diagnostic describes one error reported by Quint.
type Diagnostic struct {
	Code      string
	Message   string
	Reference string
	Data      json.RawMessage
}

// Error contains the stage and diagnostics for a failed Quint operation.
type Error struct {
	Stage       string
	Diagnostics []Diagnostic
}

func (e *Error) Error() string {
	if len(e.Diagnostics) == 0 {
		return "quint: " + e.Stage + " failed"
	}
	return fmt.Sprintf("quint: %s: %s", e.Stage, e.Diagnostics[0].Message)
}

type request struct {
	Operation string            `json:"operation"`
	Source    string            `json:"source"`
	File      string            `json:"file"`
	Files     map[string]string `json:"files,omitempty"`
	SourceMap bool              `json:"sourceMap,omitempty"`
	Match     string            `json:"match,omitempty"`
	Inputs    []string          `json:"inputs,omitempty"`
	Target    string            `json:"target,omitempty"`
	TLA       string            `json:"tla,omitempty"`
	Temporal  string            `json:"temporal,omitempty"`
	Flatten   *bool             `json:"flatten,omitempty"`
	Options
}

type response struct {
	TestResult
	Values    []Value
	Command   string
	Inputs    []string
	SourceMap json.RawMessage
	Docs      map[string]map[string]Documentation

	Result
	Stage  string
	Errors []Diagnostic
	IR     []Module
	Types  map[string]struct{ Type json.RawMessage }
}

func invoke(operation string, req request) ([]byte, error) {
	req.Operation = operation
	input, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	var stdout, stderr bytes.Buffer
	module := quintwasm2go.NewWithWASI(quintwasm2go.NewWASI(quintwasm2go.WASIConfig{
		Stdin:  bytes.NewReader(input),
		Stdout: &stdout,
		Stderr: &stderr,
	}))
	defer module.ReleaseMemory()
	module.Start()

	var header struct {
		Status Status
		Stage  string
		Errors []Diagnostic
	}
	if err := json.Unmarshal(stdout.Bytes(), &header); err != nil {
		return nil, fmt.Errorf("quint: decode %s response: %w (%s)", operation, err, stderr.String())
	}
	if header.Status == "error" || len(header.Errors) > 0 {
		if header.Stage == "" {
			header.Stage = operation
		}
		return nil, &Error{Stage: header.Stage, Diagnostics: header.Errors}
	}
	return stdout.Bytes(), nil
}

func execute(operation string, req request) (response, error) {
	data, err := invoke(operation, req)
	if err != nil {
		return response{}, err
	}
	var res response
	if err := json.Unmarshal(data, &res); err != nil {
		return response{}, fmt.Errorf("quint: decode %s: %w", operation, err)
	}
	if res.Status != OK && res.Status != Violation && res.Status != Observed && res.Status != Prepared && res.Status != "failed" {
		return response{}, fmt.Errorf("quint: unexpected %s status %q", operation, res.Status)
	}
	return res, nil
}
