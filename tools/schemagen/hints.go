package main

import (
	"fmt"
	"reflect"

	"github.com/filecoin-project/go-bitfield"
	"github.com/filecoin-project/go-state-types/abi"
	datacap "github.com/filecoin-project/go-state-types/builtin/v19/datacap"
	evm "github.com/filecoin-project/go-state-types/builtin/v19/evm"
	initactor "github.com/filecoin-project/go-state-types/builtin/v19/init"
	market "github.com/filecoin-project/go-state-types/builtin/v19/market"
	miner "github.com/filecoin-project/go-state-types/builtin/v19/miner"
	multisig "github.com/filecoin-project/go-state-types/builtin/v19/multisig"
	paych "github.com/filecoin-project/go-state-types/builtin/v19/paych"
	power "github.com/filecoin-project/go-state-types/builtin/v19/power"
	system "github.com/filecoin-project/go-state-types/builtin/v19/system"
	verifreg "github.com/filecoin-project/go-state-types/builtin/v19/verifreg"
	"github.com/ipfs/go-cid"
)

// Hint says what a CID-valued field points to. In JSON:
//
//	{"k":"obj","v":ref}                      one object of type ref
//	{"k":"amt","v":ref|hint}                 AMT (v4) of values
//	{"k":"hamt","key":K,"v":ref|hint}        HAMT (v3), keys decoded as K
//	{"k":"raw"} / {"k":"bitfield"} / {"k":"manifest"}
//
// A unit ("fil", "bytes", "datacap") says how the page shows big int values.
//
// Key kinds: addr (address bytes), actorid (uvarint, shown as f0…), uint (uvarint),
// int (zigzag varint), cid (CID bytes), addrpair (CBOR [addr, addr]).
// A value that is itself a hint means the entry is a CID of that nested collection.
type Hint struct {
	K    string `json:"k"`
	Key  string `json:"key,omitempty"`
	V    any    `json:"v,omitempty"`
	Unit string `json:"unit,omitempty"` // how to show big int values: fil, bytes, datacap (tokens, 10^18 per byte)
}

func T[X any]() reflect.Type { return reflect.TypeOf((*X)(nil)).Elem() }

// spec is a hint before its value types become refs.
type spec struct {
	k, key, unit string
	v            any // reflect.Type, *spec, or nil
}

func (s *spec) in(unit string) *spec { s.unit = unit; return s }

func obj(t reflect.Type) *spec     { return &spec{k: "obj", v: t} }
func amt(v any) *spec              { return &spec{k: "amt", v: v} }
func hamt(key string, v any) *spec { return &spec{k: "hamt", key: key, v: v} }
func set(key string) *spec         { return &spec{k: "hamt", key: key, v: T[abi.EmptyValue]()} }
func leaf(k string) *spec          { return &spec{k: k} }

type fieldHint struct {
	on    reflect.Type
	field string
	h     *spec
}

var bf = T[bitfield.BitField]()
var tokenAmount = T[abi.TokenAmount]()

var hintSpecs = []fieldHint{
	{T[system.State](), "BuiltinActors", leaf("manifest")},
	{T[initactor.State](), "AddressMap", hamt("addr", T[uint64]())},

	{T[miner.State](), "Info", obj(T[miner.MinerInfo]())},
	{T[miner.State](), "PreCommittedSectors", hamt("uint", T[miner.SectorPreCommitOnChainInfo]())},
	{T[miner.State](), "PreCommittedSectorsCleanUp", amt(bf)},
	{T[miner.State](), "AllocatedSectors", leaf("bitfield")},
	{T[miner.VestingFunds](), "Tail", obj(T[miner.VestingFundsTail]())},
	{T[miner.State](), "Sectors", amt(T[miner.SectorOnChainInfo]())},
	{T[miner.State](), "Deadlines", obj(T[miner.Deadlines]())},
	{T[miner.Deadlines](), "Due", obj(T[miner.Deadline]())},
	{T[miner.Deadline](), "Partitions", amt(T[miner.Partition]())},
	{T[miner.Deadline](), "ExpirationsEpochs", amt(bf)},
	{T[miner.Deadline](), "OptimisticPoStSubmissions", amt(T[miner.WindowedPoSt]())},
	{T[miner.Deadline](), "SectorsSnapshot", amt(T[miner.SectorOnChainInfo]())},
	{T[miner.Deadline](), "PartitionsSnapshot", amt(T[miner.Partition]())},
	{T[miner.Deadline](), "OptimisticPoStSubmissionsSnapshot", amt(T[miner.WindowedPoSt]())},
	{T[miner.Partition](), "ExpirationsEpochs", amt(T[miner.ExpirationSet]())},
	{T[miner.Partition](), "EarlyTerminated", amt(bf)},

	{T[market.State](), "Proposals", amt(T[market.DealProposal]())},
	{T[market.State](), "States", amt(T[market.DealState]())},
	{T[market.State](), "PendingProposals", set("cid")},
	{T[market.State](), "EscrowTable", hamt("addr", tokenAmount).in("fil")},
	{T[market.State](), "LockedTable", hamt("addr", tokenAmount).in("fil")},
	{T[market.State](), "DealOpsByEpoch", hamt("uint", set("uint"))},
	{T[market.State](), "ProviderSectors", hamt("actorid", hamt("uint", T[[]abi.DealID]()))},

	{T[power.State](), "Claims", hamt("addr", T[power.Claim]())},
	{T[power.State](), "CronEventQueue", hamt("int", amt(T[power.CronEvent]()))},

	{T[verifreg.State](), "Verifiers", hamt("addr", tokenAmount).in("bytes")},
	{T[verifreg.State](), "RemoveDataCapProposalIDs", hamt("addrpair", T[verifreg.RmDcProposalID]())},
	{T[verifreg.State](), "Allocations", hamt("actorid", hamt("uint", T[verifreg.Allocation]()))},
	{T[verifreg.State](), "Claims", hamt("actorid", hamt("uint", T[verifreg.Claim]()))},

	{T[datacap.TokenState](), "Balances", hamt("actorid", tokenAmount).in("datacap")},
	{T[datacap.TokenState](), "Allowances", hamt("actorid", hamt("actorid", tokenAmount).in("datacap"))},

	{T[multisig.State](), "PendingTxns", hamt("int", T[multisig.Transaction]())},
	{T[paych.State](), "LaneStates", amt(T[paych.LaneState]())},
	{T[evm.State](), "Bytecode", leaf("raw")},
}

var cidType = T[cid.Cid]()

// checkHints validates every hint against the Go types and converts it to JSON form.
func (g *gen) checkHints() (map[string]Hint, error) {
	out := map[string]Hint{}
	for _, fh := range hintSpecs {
		f, ok := fh.on.FieldByName(fh.field)
		if !ok {
			return nil, fmt.Errorf("hint %s.%s: no such field", shortName(fh.on), fh.field)
		}
		ft := f.Type
		for ft.Kind() == reflect.Pointer || ft.Kind() == reflect.Array || ft.Kind() == reflect.Slice {
			ft = ft.Elem()
		}
		if ft != cidType {
			return nil, fmt.Errorf("hint %s.%s: field is %s, not a CID", shortName(fh.on), fh.field, f.Type)
		}
		key := g.ref(fh.on).(string) + "." + fh.field
		out[key] = g.hint(fh.h)
	}
	return out, nil
}

func (g *gen) hint(s *spec) Hint {
	h := Hint{K: s.k, Key: s.key, Unit: s.unit}
	switch v := s.v.(type) {
	case reflect.Type:
		h.V = g.ref(v)
	case *spec:
		h.V = g.hint(v)
	}
	return h
}
