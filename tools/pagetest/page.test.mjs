// Tests for the pure decoding layer of index.html, against fixtures encoded
// by the Go libraries (tools/schemagen fixtures_test.go; make fixtures).
// Run: node --test tools/pagetest/
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import vm from "node:vm";

const here = new URL(".", import.meta.url);
const html = readFileSync(new URL("../../index.html", here), "utf8");
const script = html.match(/<script>([\s\S]*)<\/script>/)[1];
const sandbox = { module: { exports: {} }, TextEncoder, TextDecoder, crypto, atob, btoa, console };
vm.runInNewContext(script, sandbox);
const L = sandbox.module.exports;
const fx = JSON.parse(readFileSync(new URL("fixtures.json", here), "utf8"));

const fromHex = h => Uint8Array.from(h.match(/../g) || [], x => parseInt(x, 16));
const fromB64 = b => Uint8Array.from(atob(b), c => c.charCodeAt(0));
const read = async cid => {
  const b = fx.blocks[cid];
  if (!b) throw new Error("missing block " + cid);
  return L.cborDecode(fromB64(b));
};
const plain = v => JSON.parse(JSON.stringify(v));

test("blake2b vectors", () => {
  assert.equal(L.hex(L.blake2b(new Uint8Array())), "786a02f742015903c6c6fd852552d272912f4740e15847618a86e217f71f5419d25e1031afee585313896444934eb04b903a685b1448b755d56f701afe9be2ce");
  assert.equal(L.hex(L.blake2b(new TextEncoder().encode("abc"))).slice(0, 16), "ba80a53f981c4d0d");
  assert.equal(L.blake2b(new Uint8Array(300).fill(7), 4).length, 4);
});

test("addresses decode and encode like go-address", () => {
  for (const a of fx.addresses) {
    assert.equal(L.addrFromBytes(fromHex(a.hex), "f"), a.str, a.str);
    assert.equal(L.hex(L.addrToBytes(a.str)), a.hex, a.str);
  }
  assert.equal(L.addrFromBytes(fromHex(fx.addresses[1].hex), "t"), "t01000");
});

test("big ints", () => {
  for (const b of fx.bigints) assert.equal(L.bigFromBytes(fromHex(b.hex)), b.dec, b.dec);
});

test("RLE+ bitfields", () => {
  for (const b of fx.bitfields) {
    const d = L.rleDecode(fromHex(b.hex));
    const bits = d.ranges.flatMap(([a, z]) => Array.from({ length: z - a + 1 }, (_, i) => a + i));
    assert.deepEqual(plain(bits), b.set, b.hex);
    assert.equal(d.count, b.set.length);
  }
  assert.equal(L.bitfieldText(L.rleDecode(fromHex(fx.bitfields[3].hex))), "4 set: 0–3");
});

test("typed values decode with field names", () => {
  for (const t of fx.typed) {
    const v = plain(L.decodeTyped(t.ref, L.cborDecode(fromHex(t.hex))));
    assert.ok(!v || !v.$mismatch, `${t.ref}: ${v && v.$mismatch}`);
    for (const [path, want] of Object.entries(t.expect)) {
      let got = path ? path.split(".").reduce((o, k) => o[k], v) : v;
      if (got && got.$bitfield) got = got.$bitfield.ranges.flatMap(([a, z]) => Array.from({ length: z - a + 1 }, (_, i) => a + i));
      assert.deepEqual(got, want, `${t.ref} ${path}`);
    }
  }
});

test("schema mismatch never throws", () => {
  const v = L.decodeTyped("miner.SubmitWindowedPoStParams", [1, 2]);
  assert.ok(v.$mismatch);
  const w = plain(L.decodeTyped("batch.BatchReturn", [5, "nope"]));
  assert.equal(w.SuccessCount, 5);
  assert.ok(w.FailCodes.$mismatch);
});

test("hints are attached to CIDs, also on StateReadState JSON", () => {
  const st = plain(L.annotate("miner.State", { Info: { "/": "bafyinfo" }, Sectors: { "/": "bafysec" }, LockedFunds: "1" }));
  assert.deepEqual(st.Info.$hint, { k: "obj", v: "miner.MinerInfo" });
  assert.equal(st.Sectors.$hint.k, "amt");
  assert.equal(st.LockedFunds, "1");
  const dc = plain(L.annotate("datacap.State", { Token: { Balances: { "/": "bafyb" } } }));
  assert.equal(dc.Token.Balances.$hint.key, "actorid");
});

test("method names and types from the schema", () => {
  assert.equal(L.methodName("storageminer", 5), "SubmitWindowedPoSt");
  assert.equal(L.methodName(null, 3844450837), "InvokeContract");
  assert.equal(L.methodName(null, 0), "Send");
  assert.equal(L.methodName(null, 77), "#77");
  assert.equal(L.methodInfo("storageminer", 34)[2], "batch.BatchReturn");
});

test("AMT walk and get", async () => {
  const root = await L.amtOpen(fx.amt.root, read);
  assert.ok(root.height > 0, "fixture should have height > 0");
  assert.equal(root.count, Object.keys(fx.amt.entries).length);
  const got = {};
  for await (const [i, v] of L.amtEntries(root, read)) got[i] = v;
  assert.deepEqual(got, Object.fromEntries(Object.entries(fx.amt.entries).map(([k, v]) => [k, v])));
  assert.equal(await L.amtGet(root, 4097, read), 40970);
  assert.equal(await L.amtGet(root, 2, read), undefined);
});

test("HAMT walk and get (uint and address keys)", async () => {
  for (const h of [fx.hamt, fx.hamtAddr]) {
    const got = {};
    for await (const [k, v] of L.hamtEntries(h.root, read)) got[L.hamtKeyString(h.key, k, "f")] = v;
    assert.deepEqual(got, h.entries);
    const [someKey, someVal] = Object.entries(h.entries)[7];
    assert.equal(await L.hamtGet(h.root, L.hamtKeyBytes(h.key, someKey), h.bitwidth, read), someVal);
    assert.equal(await L.hamtGet(h.root, L.hamtKeyBytes(h.key, h.key === "addr" ? "f099999" : "3"), h.bitwidth, read), undefined);
  }
});

test("FIL formatting", () => {
  assert.equal(L.fil("1500000000000000000"), "1.5 FIL");
  assert.equal(L.fil("0"), "0 FIL");
  assert.equal(L.fil("1325388"), "0.00000000000132 FIL");
  assert.equal(L.fil("-2000000000000000000000"), "-2,000 FIL");
});

test("base58 peer IDs", () => {
  // the identity-multihash peer ID of an ed25519 key starts with 12D3KooW
  const pid = Uint8Array.from([0x00, 0x24, 0x08, 0x01, 0x12, 0x20, ...new Array(32).fill(0xb9)]);
  assert.match(L.base58(pid), /^12D3KooW/);
  assert.equal(L.base58(Uint8Array.from([0, 0, 1])), "112");
});

test("multiaddrs read like go-multiaddr prints them", () => {
  for (const m of fx.multiaddrs) assert.equal(L.multiaddrString(fromHex(m.hex)), m.str);
  for (const junk of ["", "dead", "04c0a8", "3503ff", "06"]) assert.throws(() => L.multiaddrString(fromHex(junk)), junk);
  assert.equal(L.multiaddrOrHex(fromHex("dead")), "0xdead");
});
