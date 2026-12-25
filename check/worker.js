import { DurableObject } from "cloudflare:workers";

const REGIONS = ["wnam", "enam", "weur", "eeur", "apac", "oc"];
const READS = 5;
const DAILY_RUNS = 20; // one run is 6 writes and about 40 small reads, far below the free plan's daily limits

// One Probe lives near each region. It writes one record, then reads back in the same session.
export class Probe extends DurableObject {
  async run(region) {
    const trace = await fetch("https://www.cloudflare.com/cdn-cgi/trace").then((r) => r.text()).catch(() => "");
    const session = this.env.DB.withSession("first-primary");
    const wrote = await session.prepare("INSERT INTO records (region) VALUES (?) RETURNING n").bind(region).all();
    const n = wrote.results[0].n;
    const rows = [row("write", wrote, n)];
    for (let i = 0; i < READS; i++) rows.push(await read(session, "read in session"));
    // A new session with no history may be answered by any copy, including an old one.
    rows.push(await read(this.env.DB.withSession("first-unconstrained"), "read without history"));
    return { region, city: /colo=(\w+)/.exec(trace)?.[1] ?? null, n, rows };
  }
}

async function read(session, what) {
  const start = Date.now();
  const got = await session.prepare("SELECT max(n) AS newest FROM records").all();
  return { ...row(what, got, got.results[0].newest), ms: Date.now() - start };
}

function row(what, result, value) {
  const { served_by_region: from = null, served_by_primary: primary = null } = result.meta;
  return { what, value, from, primary };
}

export default {
  async fetch(request, env) {
    if (request.method !== "POST" || !env.CHECK_KEY || request.headers.get("x-check-key") !== env.CHECK_KEY)
      return new Response("not found", { status: 404 });
    await env.DB.batch([
      env.DB.prepare("CREATE TABLE IF NOT EXISTS records (n INTEGER PRIMARY KEY AUTOINCREMENT, region TEXT NOT NULL)"),
      env.DB.prepare("CREATE TABLE IF NOT EXISTS runs (day TEXT PRIMARY KEY, count INTEGER NOT NULL)"),
    ]);
    const today = new Date().toISOString().slice(0, 10);
    const { count } = await env.DB.prepare(
      "INSERT INTO runs VALUES (?, 1) ON CONFLICT (day) DO UPDATE SET count = count + 1 RETURNING count",
    ).bind(today).first();
    if (count > DAILY_RUNS) return Response.json({ error: `daily cap of ${DAILY_RUNS} runs reached` }, { status: 429 });
    const answers = await Promise.all(REGIONS.map((region) =>
      env.PROBE.get(env.PROBE.idFromName(region), { locationHint: region }).run(region)
        .catch((error) => ({ region, error: String(error) }))));
    return Response.json({ run: count, answers });
  },
};
