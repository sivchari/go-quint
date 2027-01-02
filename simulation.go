package quint

import (
	"encoding/json"
	"fmt"
	"math/big"
)

// Options configures a simulation. Zero limits select the runtime defaults
// of 20 steps, one sample and one trace. A zero seed is a valid explicit seed.
type Options struct {
	Backend      string   `json:"backend,omitempty"`
	Init         string   `json:"init,omitempty"`
	Step         string   `json:"step,omitempty"`
	Invariants   []string `json:"invariants,omitempty"`
	NoInvariant  bool     `json:"noInvariant,omitzero"`
	Observations []string `json:"observation,omitempty"`
	Witnesses    []string `json:"witnesses,omitempty"`

	Main       string `json:"main,omitempty"`
	MaxSteps   int    `json:"maxSteps,omitempty"`
	MaxSamples int    `json:"maxSamples,omitempty"`
	NTraces    int    `json:"nTraces,omitempty"`
	Seed       uint64 `json:"seed,string"`
}

// Status is the outcome of a simulation or a retained trace.
type Status string

const (
	Observed  Status = "observed"
	Prepared  Status = "prepared"
	OK        Status = "ok"
	Violation Status = "violation"
)

// Result includes the actual number of samples and retained traces.
type Result struct {
	Observations          []string
	ViolatedInvariants    []int
	ObservingTraces       []int
	StoppedByObservations []int
	TraceStatistics       json.RawMessage

	Status  Status
	Samples int
	Traces  []Trace
}

// Trace records one execution, starting with the initial state.
type Trace struct {
	Seed   uint64
	Status Status
	Vars   []string
	States []State
}

// State exposes the operation, chosen inputs, and values after each step.
// Picks contains only the Some values, with the outer option removed.
type State struct {
	Index     int
	Action    string
	Picks     map[string]Value
	Variables map[string]Value
}

// Value preserves a value in Quint's JSON trace format (ITF).
type Value = json.RawMessage

// BigInt decodes an ITF integer without passing through floating point.
func BigInt(value Value) (*big.Int, error) {
	var encoded struct {
		Integer string `json:"#bigint"`
	}
	if err := json.Unmarshal(value, &encoded); err != nil {
		return nil, err
	}
	n, ok := new(big.Int).SetString(encoded.Integer, 10)
	if !ok {
		return nil, fmt.Errorf("quint: invalid ITF integer %s", value)
	}
	return n, nil
}

// UnmarshalJSON decodes an ITF state and separates the MBT metadata.
func (s *State) UnmarshalJSON(data []byte) error {
	var fields map[string]Value
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	var meta struct {
		Index int
	}
	var action string
	var choices map[string]struct {
		Tag   string
		Value Value
	}
	if err := json.Unmarshal(fields["#meta"], &meta); err != nil {
		return err
	}
	if err := json.Unmarshal(fields["mbt::actionTaken"], &action); err != nil {
		return err
	}
	if err := json.Unmarshal(fields["mbt::nondetPicks"], &choices); err != nil {
		return err
	}
	delete(fields, "#meta")
	delete(fields, "mbt::actionTaken")
	delete(fields, "mbt::nondetPicks")
	picks := make(map[string]Value)
	for name, pick := range choices {
		switch pick.Tag {
		case "Some":
			picks[name] = pick.Value
		case "None":
		default:
			return fmt.Errorf("quint: unexpected choice %q for %s", pick.Tag, name)
		}
	}
	*s = State{Index: meta.Index, Action: action, Variables: fields, Picks: picks}
	return nil
}

// Simulate samples runs of init and step. An invariant violation is returned
// as a result with status Violation so the caller can inspect its trace.
func (s *Spec) Simulate(options Options) (*Result, error) {
	req := s.source
	req.Options = options
	res, err := execute("simulate", req)
	if err != nil {
		return nil, err
	}
	if res.Status != Prepared {
		return &res.Result, nil
	}
	if len(res.Inputs) != 1 {
		return nil, fmt.Errorf("quint: expected one simulation job")
	}
	output, err := runRust(res.Command, res.Inputs[0])
	if err != nil {
		return nil, err
	}
	var raw struct {
		Result
		Errors     []Diagnostic
		BestTraces []struct {
			Seed   uint64
			States Trace
			Result bool
		}
	}
	if err := json.Unmarshal(output, &raw); err != nil {
		return nil, err
	}
	if raw.Status == "error" || len(raw.Errors) != 0 {
		return nil, &Error{Stage: "simulate", Diagnostics: raw.Errors}
	}
	for _, t := range raw.BestTraces {
		trace := t.States
		trace.Seed = t.Seed
		trace.Status = OK
		if !t.Result {
			trace.Status = Violation
		} else if raw.Status == Observed {
			trace.Status = Observed
		}
		raw.Traces = append(raw.Traces, trace)
	}
	return &raw.Result, nil
}
