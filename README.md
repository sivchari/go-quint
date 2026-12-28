# go-quint

Parse, type-check and simulate [Quint](https://quint.sh) specifications in Go.
The package runs the compiled [quintwasm2go](https://github.com/sivchari/quintwasm2go)
module in process. It uses Go 1.27 or later and requires no external runtime.

## Simulate a counter

```go
package main

import (
    "fmt"
    "log"

    "github.com/sivchari/go-quint"
)

func main() {
    spec, err := quint.Parse(`module counter {
        var n: int
        action init = n' = 0
        action step = n' = n + 1
        invariant small = n < 2
    }`)
    if err != nil {
        log.Fatal(err)
    }
    result, err := spec.Simulate(quint.Options{Seed: 42, MaxSteps: 3})
    if err != nil {
        log.Fatal(err)
    }
    fmt.Println(result.Status)
    for _, state := range result.Traces[0].States {
        n, err := quint.BigInt(state.Variables["n"])
        if err != nil {
            log.Fatal(err)
        }
        fmt.Println(state.Index, state.Action, n)
    }
}
```

The simulation stops when the invariant fails and retains the counterexample.

```text
violation
0 init 0
1 step 1
2 step 2
```

## Working with specifications

- `ParseFiles("main.qnt", files)` accepts a map of normalized, slash-separated
  paths to source text. Include the entry file and every imported source.
  Set `Options.Main` to the module name when the source contains multiple modules.
- Inspect `spec.Modules` for declarations. `spec.TypeCheck()` checks types and
  effects. `spec.Types()` returns the cached inferred types keyed by declaration
  and expression ID. Each type includes its kind and the original type JSON.
- `Simulate` performs type checking before running the model. Zero limits use
  20 steps, one sample and one trace. Set `MaxSamples` and `NTraces` to retain
  additional runs. Seed zero selects the deterministic seed 0.
- A `quint.Violation` result contains a failing trace. `quint.OK` covers the
  sampled runs only. Use `errors.As` with `*quint.Error` to inspect the stage
  and diagnostics of a failed operation.
- Each state separates the action, chosen inputs and variables. `Picks` omits
  absent choices and unwraps the outer Some. Values retain their ITF JSON
  encoding. `BigInt` decodes arbitrary precision integers.

## Dependencies

CI uses the checked-in vendor directory because the runtime is private.
Other Go modules importing this library need access to both repositories.
Configure Git authentication and include both module paths in GOPRIVATE.
When updating the runtime, refresh go.mod, go.sum and vendor together.
