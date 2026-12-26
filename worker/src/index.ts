import { DurableObject } from "cloudflare:workers";

// The free plan allows 5 million rows read and 100,000 written a day, shared by every site in the account.
// This test stops itself long before that.
const DAILY = { read: 500_000, written: 15_000 };

const SCHEMA = [
  `CREATE TABLE IF NOT EXISTS entries (
     n INTEGER PRIMARY KEY AUTOINCREMENT, run TEXT NOT NULL, session TEXT NOT NULL, seq INTEGER NOT NULL,
     try INTEGER NOT NULL DEFAULT 1, key TEXT, pad BLOB)`,
  "CREATE UNIQUE INDEX IF NOT EXISTS entries_key ON entries (key) WHERE key IS NOT NULL",
  "CREATE INDEX IF NOT EXISTS entries_run ON entries (run, n)",
];

/** One step of a session, and where it should run. */
interface Step { region: DurableObjectLocationHint; kind: "write" | "read" }

/** What the client saw. The Go side reads the same names (internal/history). */
interface Event {
  session: string; step: number; kind: "write" | "read"; status: "ok" | "unknown" | "failed";
  seq?: number; n?: number; count?: number; newest?: number;
  region: string; city?: string; from?: string; main?: boolean; ms?: number; error?: string;
}

interface Job {
  run: string; session: string; steps: Step[];
  /** false throws the bookmark away after every step: the control. */
  bookmarks: boolean;
  /** Extra bytes in every record, to give the copies more to move. */
  padBytes?: number;
  /** Carries on a session that an earlier job started. */
  from?: Place;
}

interface Place { firstStep: number; seq: number; bookmark: string | null }
interface Cost { read: number; written: number }

/** A client that lives near one region and talks to the database from there. */
export class Client extends DurableObject<Env> {
  #city: Promise<string | undefined> | undefined;

  city() {
    return (this.#city ??= fetch("https://www.cloudflare.com/cdn-cgi/trace")
      .then(async (r) => /colo=(\w+)/.exec(await r.text())?.[1])
      .catch(() => undefined));
  }

  /** Takes some steps of a session, starting from the bookmark the previous client handed over. */
  async take(job: Job, at: Place) {
    const city = await this.city();
    const cost: Cost = { read: 0, written: 0 };
    const events: Event[] = [];
    let { bookmark, seq } = at;
    let db = this.env.DB.withSession(bookmark ?? "first-unconstrained");
    for (const [i, { kind, region }] of job.steps.entries()) {
      if (!job.bookmarks) db = this.env.DB.withSession("first-unconstrained");
      const event: Event = { session: job.session, step: at.firstStep + i, kind, status: "ok", region, city };
      if (kind === "write") event.seq = ++seq;
      const start = Date.now();
      try {
        const answer = kind === "write"
          ? await db.prepare("INSERT INTO entries (run, session, seq, pad) VALUES (?, ?, ?, zeroblob(?)) RETURNING n").bind(job.run, job.session, seq, job.padBytes ?? 0).run<{ n: number }>()
          : await db.prepare("SELECT count(*) AS count, coalesce(max(n), 0) AS newest FROM entries WHERE run = ?").bind(job.run).run<{ count: number; newest: number }>();
        Object.assign(event, answer.results[0], whoAnswered(answer.meta));
        spend(cost, answer.meta);
      } catch (error) {
        // An error on a write doesn't say whether it was saved.
        event.status = kind === "write" ? "unknown" : "failed";
        event.error = String(error);
      }
      event.ms = Date.now() - start;
      events.push(event);
    }
    bookmark = db.getBookmark();
    return { events, seq, bookmark, cost };
  }

  /** Sends one write and is killed before the reply can be used. */
  async writeAndDie(run: string, session: string, key: string | null, afterMs: number): Promise<void> {
    save(this.env.DB, run, session, 1, key).catch(() => {});
    await scheduler.wait(afterMs);
    this.ctx.abort("killed on purpose");
  }

  /** Sends the same write again, as a client would when no reply came. */
  async retry(run: string, session: string, key: string | null, region: string): Promise<Event> {
    const start = Date.now();
    const { n, meta } = await save(this.env.DB, run, session, 2, key);
    return { session, step: 2, kind: "write", status: "ok", seq: 1, n, region, city: await this.city(), ...whoAnswered(meta), ms: Date.now() - start };
  }

  /** Measures how long a copy near this client takes to show a confirmed write. */
  async lag(run: string, session: string, times: number) {
    const city = await this.city();
    const cost: Cost = { read: 0, written: 0 };
    const waits: { city?: string; from?: string; main?: boolean; ms: number; stale: number }[] = [];
    const late: { city?: string; ms: number }[] = []; // writes that no look showed, the slowest of all
    for (let i = 0; i < times; i++) {
      const wrote = await this.env.DB.prepare("INSERT INTO entries (run, session, seq) VALUES (?, ?, ?) RETURNING n").bind(run, session, i + 1).run<{ n: number }>();
      spend(cost, wrote.meta);
      const n = wrote.results[0]!.n;
      const confirmed = Date.now();
      for (let stale = 0; stale < 200; stale++) {
        const got = await this.env.DB.withSession("first-unconstrained").prepare("SELECT 1 FROM entries WHERE n = ?").bind(n).run();
        spend(cost, got.meta);
        if (got.results.length) {
          waits.push({ city, ...whoAnswered(got.meta), ms: Date.now() - confirmed, stale });
          break;
        }
      }
      if (waits.length + late.length === i) late.push({ city, ms: Date.now() - confirmed });
    }
    return { waits, late, cost };
  }
}

/** Saves one record. With a key, sending it twice still saves it once. */
async function save(db: D1Database, run: string, session: string, attempt: 1 | 2, key: string | null) {
  const insert = "INSERT INTO entries (run, session, seq, try, key) VALUES (?, ?, 1, ?, ?)";
  if (key === null) {
    const { results, meta } = await db.prepare(`${insert} RETURNING n`).bind(run, session, attempt, null).run<{ n: number }>();
    return { n: results[0]!.n, meta };
  }
  const [, found] = await db.batch<{ n: number }>([
    db.prepare(`${insert} ON CONFLICT (key) WHERE key IS NOT NULL DO NOTHING`).bind(run, session, attempt, key),
    db.prepare("SELECT n FROM entries WHERE key = ?").bind(key),
  ]);
  return { n: found!.results[0]!.n, meta: found!.meta };
}

function whoAnswered(meta: D1Meta) {
  return { from: meta.served_by_region, main: meta.served_by_primary ?? true };
}

function spend(cost: Cost, meta: D1Meta) {
  cost.read += meta.rows_read;
  cost.written += meta.rows_written;
}

/** Counts the rows used today, in one place. */
export class Budget extends DurableObject<Env> {
  add({ read, written }: Cost) {
    const day = new Date().toISOString().slice(0, 10);
    const used = this.ctx.storage.kv.get<Cost>(day) ?? { read: 0, written: 0 };
    used.read += read;
    used.written += written;
    this.ctx.storage.kv.put(day, used);
    return { ...used, spent: used.read >= DAILY.read || used.written >= DAILY.written };
  }
}

const near = (env: Env, name: string, region: DurableObjectLocationHint) =>
  env.CLIENT.get(env.CLIENT.idFromName(name), { locationHint: region });

const actions: Record<string, (env: Env, body: any) => Promise<{ cost: Cost } & Record<string, unknown>>> = {
  async setup(env) {
    await env.DB.batch(SCHEMA.map((sql) => env.DB.prepare(sql)));
    return { cost: { read: 0, written: 0 } };
  },

  /** Runs one session. Every change of region hands the bookmark to a client somewhere else. */
  async session(env, job: Job) {
    const events: Event[] = [];
    const cost: Cost = { read: 0, written: 0 };
    let place: Place = job.from ?? { firstStep: 1, seq: 0, bookmark: null };
    const before = place.firstStep;
    for (let i = 0; i < job.steps.length;) {
      const { region } = job.steps[i]!;
      let end = i;
      while (job.steps[end]?.region === region) end++;
      const part = { ...job, steps: job.steps.slice(i, end) };
      const got = await near(env, region, region).take(part, place);
      events.push(...got.events);
      cost.read += got.cost.read;
      cost.written += got.cost.written;
      place = { firstStep: before + end, seq: got.seq, bookmark: job.bookmarks ? got.bookmark : null };
      i = end;
    }
    return { events, next: place, cost };
  },

  /** A write whose client dies before the reply, then the same write again from a healthy client. */
  async crash(env, { run, session, region, afterMs, keyed }: { run: string; session: string; region: DurableObjectLocationHint; afterMs: number; keyed: boolean }) {
    const key = keyed ? `${run}/${session}` : null;
    const first: Event = { session, step: 1, kind: "write", status: "unknown", seq: 1, region };
    try {
      await near(env, `${run}/${session}`, region).writeAndDie(run, session, key, afterMs);
    } catch (error) {
      first.error = String(error);
    }
    // The first write may still be on its way. Give it time to land, so the count at the end is final.
    await scheduler.wait(1000);
    const second = await near(env, region, region).retry(run, session, key, region);
    return { events: [first, second], cost: { read: 4, written: 8 } };
  },

  async lag(env, { run, region, times }: { run: string; region: DurableObjectLocationHint; times: number }) {
    const { waits, late, cost } = await near(env, region, region).lag(run, `lag-${region}`, times);
    return { waits, late, cost };
  },

  /** The true order, from the main copy. */
  async saved(env, { run }: { run: string }) {
    const { results, meta } = await env.DB.withSession("first-primary")
      .prepare("SELECT n, session, seq, try FROM entries WHERE run = ? ORDER BY n").bind(run).run();
    return { saved: results, cost: { read: meta.rows_read, written: 0 } };
  },
};

export default {
  async fetch(request, env) {
    const action = actions[new URL(request.url).pathname.slice(1)];
    if (request.method !== "POST" || !action || !env.KEEPS_KEY || request.headers.get("x-keeps-key") !== env.KEEPS_KEY)
      return new Response("not found", { status: 404 });
    const budget = env.BUDGET.get(env.BUDGET.idFromName("budget"));
    // A run that has already started may still fetch its result.
    if (action !== actions.saved && (await budget.add({ read: 0, written: 0 })).spent)
      return Response.json({ error: "today's budget is used up" }, { status: 429 });
    try {
      const { cost, ...answer } = await action(env, await request.json());
      return Response.json({ ...answer, today: await budget.add(cost) });
    } catch (error) {
      return Response.json({ error: String(error) }, { status: 500 });
    }
  },
} satisfies ExportedHandler<Env>;
