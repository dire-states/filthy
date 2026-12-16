# filthy

An on-demand Filecoin chain explorer in one page with three columns:

1. **Chain**: recent tipsets, newest first. The list polls `ChainHead` every 6 s and shows null rounds as gaps. You can load older tipsets or jump to a height.
2. **Tipset / messages**: a tipset's blocks and its messages, with method names, value, exit code and gas. A message's detail view shows its params decoded through `StateDecodeParams`, its return value, receipt and events. There is also a lookup by message CID and a mempool view.
3. **Actor**: give it any `f0/f1/f2/f3/f4` or `0x` address. It shows type, balance, nonce, the other forms of the address and the decoded state (`StateReadState`). Miners also get info, power, sector counts, deadlines and market escrow. Every address and CID on the page is clickable; a CID opens the raw IPLD object, decoded from CBOR.

Nothing is preloaded: each panel fetches what it shows when you open it. It talks **only to a Lotus full node** (`/rpc/v1`), using read methods only, and never to a miner.

## Run

**On the web:** https://dire-states.github.io/filthy/ uses Glif mainnet and Glif calibration only. Opening `index.html` from disk behaves the same.

**Your own Lotus node:** local and custom endpoints are only offered when the page is served by the bundled proxy. Lotus sends no CORS headers anyway:

```sh
make
bin/filthy -node http://127.0.0.1:1234/rpc/v1            # then open http://127.0.0.1:8650
bin/filthy -node http://127.0.0.1:1234/rpc/v1 -token-file read.token -listen 127.0.0.1:8650
```

The proxy serves the page (embedded) and forwards `POST /rpc` to `-node`. It only forwards the read methods the page uses; anything else gets a 403, and batch requests are refused. A token file is optional, needs only read permission, and must be mode 0600. To reach a node on another host, run `filthy` there or tunnel to it: `ssh -L 1235:127.0.0.1:<api port> host`.

The view is kept in the URL hash (`#ep=glif-main&ts=6619467&msg=bafy…&actor=f05`), so a link reopens the same view.

## Decoding

Everything is decoded in the browser, so it also works when the page talks to Glif directly. Glif doesn't decode return values (`ReturnDec` is always null).

- **Message params and returns:** typed by the method's schema, with field names, addresses, FIL amounts and bitfields as ranges. Params use the node's `StateDecodeParams` first and fall back to local decoding. EVM calldata stays raw.
- **Actor state:** every CID in a state tree knows what it points to. Clicking one opens a typed object (e.g. `MinerInfo`, `Deadline`) or a **collection**: an AMT or HAMT shown as a paged table, walked lazily node by node, with lookup by index or key. Examples are miner sectors and partitions, market proposals and escrow, power claims, the init address map, verifreg allocations (nested per client), datacap balances and multisig transactions.
- **Peer IDs and multiaddrs** (miner info, `ChangePeerID`/`ChangeMultiaddrs`, `CreateMiner`) show as `12D3KooW…` and `/dns/…/tcp/443/wss`. A multiaddr the page can't read stays hex.
- **Toggle:** every typed view can switch to the raw CBOR.

The schemas come from `go-state-types` (actors v19, network version 29) and are generated into a marked block in `index.html`. Nothing is written by hand except `tools/schemagen/hints.go`: the collection hints, and which `[]byte` fields hold a peer ID or multiaddrs (Go's `abi.PeerID` and `abi.Multiaddrs` are plain aliases, so reflection can't tell). If the node runs another network version, the header shows ⚠ next to it. After an actors upgrade, bump the version in `tools/schemagen` and run:

```sh
make schemas    # regenerate the schema block in index.html
make fixtures   # regenerate tools/pagetest/fixtures.json (addresses, big ints, bitfields, AMT/HAMT blocks built by the Go libraries)
```

## Glif limits

Glif's public endpoints don't serve `ChainNotify`, `StateListActors`, `StateListMessages`, `StateReplay`/`StateCompute`, `StateMarketDeals`, `StateMinerFaults` or `StateCirculatingSupply`, and refuse lookbacks over 14 days. So the explorer has no websocket push, no "all actors" list, no per-address history and no execution traces. Actor type names come from the on-chain built-in actor manifest (`f00` → `BuiltinActors`), which works on every node.

## Test

```sh
make test     # proxy tests, schema generator tests, and the page decoders against Go-built fixtures (node --test)
```

## GitHub page

`.github/workflows/pages.yml` runs `make test` on every push to `main`, then publishes `index.html` alone (no sources, no fixtures) to https://dire-states.github.io/filthy/. The repo's Settings → Pages → Source must be *GitHub Actions*.
