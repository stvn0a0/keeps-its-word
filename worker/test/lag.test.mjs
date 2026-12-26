// Measures against a made-up database, so that a copy can stay behind for as long as a test needs.
import assert from "node:assert/strict";
import { registerHooks } from "node:module";
import { test } from "node:test";

// Outside Cloudflare there is no such module. The client only needs the class it extends.
registerHooks({
  resolve: (name, context, next) => name === "cloudflare:workers"
    ? { url: "data:text/javascript,export class DurableObject { constructor(ctx, env) { this.ctx = ctx; this.env = env; } }", shortCircuit: true }
    : next(name, context),
});
globalThis.fetch = async () => new Response("colo=KIX\n");
const { Client } = await import("../src/index.ts");

/** A database whose copy shows write number i after looks[i] looks that were too old. */
function database(looks) {
  let written = 0, looked = 0;
  const meta = { rows_read: 1, rows_written: 0, served_by_region: "APAC", served_by_primary: false };
  const answer = (results) => ({ bind: () => ({ run: async () => ({ results, meta }) }) });
  return {
    prepare: () => (written++, looked = 0, answer([{ n: written }])),
    withSession: () => ({ prepare: () => answer(looked++ < looks[written - 1] ? [] : [{ 1: 1 }]) }),
  };
}

const lag = (looks) => new Client({}, { DB: database(looks) }).lag("run", "lag-apac", looks.length);

test("a write that never shows up is kept apart, with the time spent on it", async () => {
  const { waits, late, cost } = await lag([0, Infinity, 3, 199, 200]);
  assert.deepEqual(waits.map((w) => w.stale), [0, 3, 199]);
  assert.deepEqual(late.map((w) => w.city), ["KIX", "KIX"]);
  assert.ok(late.every((w) => w.ms >= 0));
  assert.equal(cost.read, 5 + 1 + 200 + 4 + 200 + 200, "every look costs a row");
});

test("nothing shows up at all", async () => {
  const { waits, late } = await lag([Infinity, Infinity]);
  assert.equal(waits.length, 0);
  assert.equal(late.length, 2);
});
