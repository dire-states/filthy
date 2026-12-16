package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func build(t *testing.T) (*Schema, *gen) {
	t.Helper()
	g := newGen()
	s, err := g.build()
	if err != nil {
		t.Fatal(err)
	}
	return s, g
}

func fields(t *testing.T, s *Schema, name string) (enc string, names []string) {
	t.Helper()
	raw, ok := s.Types[name]
	if !ok {
		t.Fatalf("type %s not registered", name)
	}
	var ty struct {
		E string
		F [][]any
	}
	if err := json.Unmarshal(raw, &ty); err != nil {
		t.Fatal(err)
	}
	for _, f := range ty.F {
		names = append(names, f[0].(string))
	}
	return ty.E, names
}

func TestEveryMethodHasRefs(t *testing.T) {
	s, _ := build(t)
	for _, a := range actors {
		if len(s.Methods[a.name]) != len(a.methods) {
			t.Errorf("%s: %d methods emitted, %d in go-state-types", a.name, len(s.Methods[a.name]), len(a.methods))
		}
		for num, m := range s.Methods[a.name] {
			if m[0] == "" || m[1] == nil || m[2] == nil {
				t.Errorf("%s #%s: incomplete %v", a.name, num, m)
			}
		}
	}
	if m := s.Methods["evm"]["3844450837"]; m[0] != "InvokeContract" {
		t.Errorf("evm 3844450837 = %v", m)
	}
}

func TestGoldenFieldOrder(t *testing.T) {
	s, _ := build(t)
	enc, got := fields(t, s, "miner.SubmitWindowedPoStParams")
	want := "Deadline Partitions Proofs ChainCommitEpoch ChainCommitRand"
	if enc != "t" || strings.Join(got, " ") != want {
		t.Fatalf("got %s %v, want tuple %s", enc, got, want)
	}
	if _, got := fields(t, s, "batch.BatchReturn"); strings.Join(got, " ") != "SuccessCount FailCodes" {
		t.Fatalf("BatchReturn %v", got)
	}
	if enc, _ := fields(t, s, "miner.VestingFundsTail"); enc != "x" {
		t.Fatalf("VestingFundsTail should be transparent, got %s", enc)
	}
}

func TestHintsResolve(t *testing.T) {
	s, _ := build(t)
	if len(s.Hints) != len(hintSpecs) {
		t.Fatalf("%d hints, %d specs", len(s.Hints), len(hintSpecs))
	}
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case string:
			if strings.Contains(x, ".") {
				if _, ok := s.Types[x]; !ok {
					t.Errorf("hint refers to unregistered type %s", x)
				}
			}
		case []any:
			for _, e := range x {
				walk(e)
			}
		case Hint:
			walk(x.V)
		}
	}
	for k, h := range s.Hints {
		if !strings.Contains(k, ".") {
			t.Errorf("bad hint key %s", k)
		}
		walk(h)
	}
	if _, ok := s.Hints["miner.State.Sectors"]; !ok {
		t.Fatal("miner.State.Sectors hint missing")
	}
}

func TestStateTypes(t *testing.T) {
	s, _ := build(t)
	for _, a := range []string{"storageminer", "storagemarket", "storagepower", "init", "verifiedregistry", "datacap", "multisig", "system"} {
		if s.State[a] == "" {
			t.Errorf("no state type for %s", a)
		}
	}
}

func TestFewAnyFallbacks(t *testing.T) {
	_, g := build(t)
	for _, w := range g.warnings {
		t.Log(w)
	}
	if len(g.warnings) > 0 {
		t.Fatalf("%d types fell back to any; review the leaf list", len(g.warnings))
	}
}

// Every byteKinds entry must land in the schema: the type is registered and the field carries the kind.
func TestByteKinds(t *testing.T) {
	s, _ := build(t)
	for _, b := range byteKinds {
		name := shortName(b.on)
		raw, ok := s.Types[name]
		if !ok {
			t.Errorf("%s not registered", name)
			continue
		}
		var ty struct{ F [][]any }
		if err := json.Unmarshal(raw, &ty); err != nil {
			t.Fatal(err)
		}
		found := false
		for _, f := range ty.F {
			if f[0] != b.field {
				continue
			}
			found = true
			ref, _ := json.Marshal(f[1])
			if want := `"` + b.kind + `"`; string(ref) != want && string(ref) != `["list",`+want+`]` {
				t.Errorf("%s.%s: ref %s, want %s", name, b.field, ref, b.kind)
			}
		}
		if !found {
			t.Errorf("%s.%s: field missing", name, b.field)
		}
	}
}
