package main

// TestFixtures writes tools/pagetest/fixtures.json: values encoded by the
// real Go libraries (addresses, big ints, bitfields, typed params, AMTs and
// HAMTs as raw blocks), which the page's JS decoders are tested against.
// It only writes when FILTHY_FIXTURES is set: make fixtures.

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/filecoin-project/go-address"
	"github.com/filecoin-project/go-bitfield"
	rle "github.com/filecoin-project/go-bitfield/rle"
	"github.com/filecoin-project/go-state-types/abi"
	"github.com/filecoin-project/go-state-types/batch"
	"github.com/filecoin-project/go-state-types/big"
	"github.com/filecoin-project/go-state-types/builtin"
	miner "github.com/filecoin-project/go-state-types/builtin/v19/miner"
	"github.com/filecoin-project/go-state-types/builtin/v19/util/adt"
	"github.com/filecoin-project/go-state-types/exitcode"
	block "github.com/ipfs/go-block-format"
	"github.com/ipfs/go-cid"
	cbornode "github.com/ipfs/go-ipld-cbor"
	ma "github.com/multiformats/go-multiaddr"
	cbg "github.com/whyrusleeping/cbor-gen"
)

type memBlocks map[cid.Cid][]byte

func (m memBlocks) Get(_ context.Context, c cid.Cid) (block.Block, error) {
	b, ok := m[c]
	if !ok {
		return nil, fmt.Errorf("not found: %s", c)
	}
	return block.NewBlockWithCid(b, c)
}

func (m memBlocks) Put(_ context.Context, b block.Block) error {
	m[b.Cid()] = b.RawData()
	return nil
}

func (m memBlocks) dump() map[string]string {
	out := map[string]string{}
	for c, b := range m {
		out[c.String()] = base64.StdEncoding.EncodeToString(b)
	}
	return out
}

func cborHex(t *testing.T, v cbg.CBORMarshaler) string {
	t.Helper()
	var buf bytes.Buffer
	if err := v.MarshalCBOR(&buf); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(buf.Bytes())
}

func TestFixtures(t *testing.T) {
	path := os.Getenv("FILTHY_FIXTURES")
	if path == "" {
		t.Skip("set FILTHY_FIXTURES=<file> to write fixtures")
	}
	fx := map[string]any{}

	// addresses: payload bytes -> mainnet string
	var addrs []map[string]string
	mk := func(a address.Address, err error) {
		if err != nil {
			t.Fatal(err)
		}
		addrs = append(addrs, map[string]string{"hex": hex.EncodeToString(a.Bytes()), "str": a.String()})
	}
	mk(address.NewIDAddress(0))
	mk(address.NewIDAddress(1000))
	mk(address.NewIDAddress(1<<40 + 7))
	pub := bytes.Repeat([]byte{4}, 65)
	mk(address.NewSecp256k1Address(pub))
	mk(address.NewActorAddress([]byte("filthy")))
	mk(address.NewBLSAddress(bytes.Repeat([]byte{0xab}, 48)))
	mk(address.NewDelegatedAddress(10, bytes.Repeat([]byte{0x11}, 20)))
	fx["addresses"] = addrs

	// big ints: decimal -> bytes (the CBOR byte string payload)
	var bigs []map[string]string
	for _, s := range []string{"0", "1", "-1", "1000000000000000000", "-123456789012345678901234567890", "255", "256"} {
		v, _ := big.FromString(s)
		b, err := v.Bytes()
		if err != nil {
			t.Fatal(err)
		}
		bigs = append(bigs, map[string]string{"dec": s, "hex": hex.EncodeToString(b)})
	}
	fx["bigints"] = bigs

	// bitfields: set -> RLE+ bytes
	var bfs []map[string]any
	for _, set := range [][]uint64{{}, {0}, {5}, {0, 1, 2, 3}, {1, 3, 5, 7}, {0, 1, 2, 100, 101, 5000, 5001, 5002, 1 << 20}} {
		bf := bitfield.NewFromSet(set)
		ri, err := bf.RunIterator()
		if err != nil {
			t.Fatal(err)
		}
		b, err := rle.EncodeRuns(ri, nil)
		if err != nil {
			t.Fatal(err)
		}
		if set == nil || len(set) == 0 {
			set = []uint64{}
		}
		bfs = append(bfs, map[string]any{"set": set, "hex": hex.EncodeToString(b)})
	}
	fx["bitfields"] = bfs

	// typed values
	parts := bitfield.NewFromSet([]uint64{0, 2})
	post := &miner.SubmitWindowedPoStParams{
		Deadline:         36,
		Partitions:       []miner.PoStPartition{{Index: 1, Skipped: parts}},
		Proofs:           nil,
		ChainCommitEpoch: 6619442,
		ChainCommitRand:  abi.Randomness{1, 2, 3},
	}
	ret := &batch.BatchReturn{SuccessCount: 5, FailCodes: []batch.FailCode{{Idx: 2, Code: exitcode.ErrIllegalArgument}}}
	owner, _ := address.NewIDAddress(1234)
	wd := &miner.WithdrawBalanceParams{AmountRequested: big.NewInt(1500000000000000000)}
	// multiaddrs as go-multiaddr writes and prints them
	peer := append([]byte{0x00, 0x24, 0x08, 0x01, 0x12, 0x20}, bytes.Repeat([]byte{0xb9}, 32)...)
	pm, err := ma.NewMultiaddrBytes(append(append([]byte{0xa5, 0x03}, byte(len(peer))), peer...))
	if err != nil {
		t.Fatal(err)
	}
	peerStr := strings.TrimPrefix(pm.String(), "/p2p/")
	var mas []map[string]any
	var maBytes [][]byte
	for _, s := range []string{
		"/ip4/203.0.113.7/tcp/24001",
		"/ip4/0.0.0.0/udp/0/quic-v1",
		"/ip6/2001:db8::1/tcp/443",
		"/ip6/::/udp/4001/quic-v1/webtransport/certhash/uEiDDq4_xNyDorZBH3TlGazyJdOWSwvo4PUo5YHFMrvDE8g",
		"/ip6/fe80:0:0:1:0:0:0:2/tcp/1",
		"/ip6/::ffff:1.2.3.4/tcp/1",
		"/dns4/sp.example.com/tcp/443/wss",
		"/dns/sp.example.com/tcp/80/http",
		"/dnsaddr/example.com",
		"/ip4/203.0.113.7/tcp/24001/p2p/" + peerStr,
		"/ip4/1.2.3.4/tcp/1/tls/sni/example.com/ws",
	} {
		m, err := ma.NewMultiaddr(s)
		if err != nil {
			t.Fatal(s, err)
		}
		mas = append(mas, map[string]any{"hex": hex.EncodeToString(m.Bytes()), "str": m.String()})
		maBytes = append(maBytes, m.Bytes())
	}
	fx["multiaddrs"] = mas

	// a MinerInfo with a peer ID, two multiaddrs and one junk entry, as miners sometimes store
	worker, _ := address.NewIDAddress(1235)
	info := &miner.MinerInfo{
		Owner: owner, Worker: worker, Beneficiary: owner,
		PeerId:     peer,
		Multiaddrs: [][]byte{maBytes[0], maBytes[6], {0xde, 0xad}},
	}

	fx["typed"] = []map[string]any{
		{"ref": "miner.MinerInfo", "hex": cborHex(t, info), "expect": map[string]any{"PeerId": peerStr, "Multiaddrs.0": mas[0]["str"], "Multiaddrs.1": mas[6]["str"], "Multiaddrs.2": "0xdead"}},
		{"ref": "miner.SubmitWindowedPoStParams", "hex": cborHex(t, post), "expect": map[string]any{"Deadline": 36, "ChainCommitEpoch": 6619442, "ChainCommitRand": "0x010203", "Partitions.0.Index": 1, "Partitions.0.Skipped": []uint64{0, 2}}},
		{"ref": "batch.BatchReturn", "hex": cborHex(t, ret), "expect": map[string]any{"SuccessCount": 5, "FailCodes.0.Idx": 2, "FailCodes.0.Code": 16}},
		{"ref": "miner.WithdrawBalanceParams", "hex": cborHex(t, wd), "expect": map[string]any{"AmountRequested": "1500000000000000000"}},
		{"ref": "address", "hex": cborHex(t, &owner), "expect": map[string]any{"": owner.String()}},
	}
	_ = builtin.DefaultHamtBitwidth

	// AMT (bitwidth 3 forces height > 0) and HAMT (bitwidth 5, enough entries for links and buckets)
	ctx := context.Background()
	bs := memBlocks{}
	store := adt.WrapStore(ctx, cbornode.NewCborStore(bs))
	arr, err := adt.MakeEmptyArray(store, 3)
	if err != nil {
		t.Fatal(err)
	}
	amtEntries := map[string]int64{}
	for _, i := range []uint64{0, 1, 7, 8, 63, 64, 500, 4097} {
		v := cbg.CborInt(int64(i) * 10)
		if err := arr.Set(i, &v); err != nil {
			t.Fatal(err)
		}
		amtEntries[fmt.Sprint(i)] = int64(i) * 10
	}
	amtRoot, err := arr.Root()
	if err != nil {
		t.Fatal(err)
	}
	m, err := adt.MakeEmptyMap(store, 5)
	if err != nil {
		t.Fatal(err)
	}
	hamtEntries := map[string]int64{}
	for k := uint64(0); k < 300; k++ {
		v := cbg.CborInt(int64(k) + 1)
		if err := m.Put(abi.UIntKey(k*7), &v); err != nil {
			t.Fatal(err)
		}
		hamtEntries[fmt.Sprint(k*7)] = int64(k) + 1
	}
	hamtRoot, err := m.Root()
	if err != nil {
		t.Fatal(err)
	}
	am, err := adt.MakeEmptyMap(store, 5)
	if err != nil {
		t.Fatal(err)
	}
	addrEntries := map[string]int64{}
	for k := uint64(100); k < 140; k++ {
		a, _ := address.NewIDAddress(k)
		v := cbg.CborInt(int64(k))
		if err := am.Put(abi.AddrKey(a), &v); err != nil {
			t.Fatal(err)
		}
		addrEntries[a.String()] = int64(k)
	}
	addrRoot, err := am.Root()
	if err != nil {
		t.Fatal(err)
	}
	fx["amt"] = map[string]any{"root": amtRoot.String(), "entries": amtEntries}
	fx["hamt"] = map[string]any{"root": hamtRoot.String(), "key": "uint", "bitwidth": 5, "entries": hamtEntries}
	fx["hamtAddr"] = map[string]any{"root": addrRoot.String(), "key": "addr", "bitwidth": 5, "entries": addrEntries}
	fx["blocks"] = bs.dump()

	out, err := json.MarshalIndent(fx, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, out, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("wrote %s (%d blocks)", path, len(bs))
}
