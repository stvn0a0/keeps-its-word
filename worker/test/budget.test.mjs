// Runs the real Worker on this machine, with an empty local database. Nothing here reaches Cloudflare's D1.
import assert from "node:assert/strict";
import { after, before, beforeEach, test } from "node:test";
import { createTestHarness } from "wrangler";

const LIMIT = 15_000;
const server = createTestHarness({ workers: [{ configPath: new URL("../wrangler.jsonc", import.meta.url), secrets: { KEEPS_KEY: "test" } }] });

before(() => server.listen());
beforeEach(() => server.reset());
after(() => server.close());

async function call(action, body = {}) {
  const reply = await server.fetch(`/${action}`, { method: "POST", headers: { "x-keeps-key": "test" }, body: JSON.stringify(body) });
  return { status: reply.status, ...(await reply.json()) };
}

const steps = (...kinds) => kinds.map((kind) => ({ region: "wnam", kind }));
const writes = (count) => steps(...Array(count).fill("write"));
const session = (run, name, list, runWrites) => call("session", { run, session: name, steps: list, bookmarks: true, runWrites });

/** What counts as used today. */
const used = async () => (await call("saved", { run: "none" })).today;

/** Uses up rows as if earlier runs had. */
async function spend(cost) {
  const { BUDGET } = await server.getWorker().getEnv();
  await BUDGET.get(BUDGET.idFromName("budget")).reserve(cost, false);
}

test("the real cost is what counts in the end", async () => {
  await call("setup");
  const { today: start } = await call("saved", { run: "none" });
  const { events, today } = await session("r", "a", steps("write", "read", "write", "read", "write", "read"), 3);
  assert.deepEqual(events.map((e) => e.status), Array(6).fill("ok"));
  // A local write costs 3 written rows and 2 read ones. A read costs a row for every record the run has so far.
  assert.deepEqual(today, { read: start.read + 3 * 2 + 1 + 2 + 3, written: start.written + 3 * 3 });
});

test("sessions that start together can't pass the limit together", async () => {
  await call("setup");
  await spend({ read: 0, written: LIMIT - 100 - (await used()).written });
  const all = await Promise.all(Array.from({ length: 10 }, (_, i) => session("r", `s${i}`, writes(10), 100)));
  const done = all.filter((one) => one.status === 200);
  assert.ok(done.length > 0, "nothing ran, though there was room");
  assert.ok(all.every((one) => one.status === 200 || one.status === 429));
  assert.ok((await used()).written <= LIMIT, `${(await used()).written} written rows`);
  const { saved } = await call("saved", { run: "r" });
  assert.equal(saved.length, done.length * 10, "a refused session must not write");
});

test("reads have a limit too", async () => {
  await call("setup");
  await spend({ read: 499_900, written: 0 });
  assert.equal((await session("r", "a", steps("read", "read"), 100)).status, 429);
});

test("a run can fetch its records after the day is used up", async () => {
  await call("setup");
  await session("r", "a", writes(2), 2);
  await spend({ read: 500_000, written: LIMIT });
  assert.equal((await session("r", "b", writes(1), 3)).status, 429);
  assert.equal((await call("setup")).status, 429);
  const { status, saved } = await call("saved", { run: "r" });
  assert.equal(status, 200);
  assert.deepEqual(saved.map((row) => row.seq), [1, 2]);
});

// Without a table every statement fails, and nobody can tell what a failed statement has used.
test("work that fails counts as if it had used everything it could", async () => {
  const { events, today } = await session("r", "a", steps("write", "read"), 7);
  assert.deepEqual(events.map((e) => e.status), ["unknown", "failed"]);
  assert.deepEqual(today, { read: 2 + 7, written: 4 });

  assert.equal((await call("lag", { run: "r", region: "wnam", times: 5 })).status, 500);
  assert.equal((await call("crash", { run: "r", session: "a", region: "wnam", afterMs: 0, keyed: false })).status, 500);
  assert.equal((await call("saved", { run: "r" })).status, 500);
  await call("setup"); // so that the next call can answer
  assert.ok((await used()).written >= 4 + 5 * 4 + 8);
  assert.ok((await used()).read >= 9 + 5 * 200 + 4 + LIMIT);
});

test("a job that doesn't say how many writes its run has is refused", async () => {
  await call("setup");
  assert.equal((await session("r", "a", steps("read"), undefined)).status, 400);
});
