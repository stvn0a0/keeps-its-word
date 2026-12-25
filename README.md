# Keeps Its Word

Cloudflare's D1 database keeps copies of your data in six parts of the world. It promises that within one session you never see the data go back in time, whichever copy answers. This project tests that promise from the outside.

Clients near all six regions write numbered records and read them back at the same time. A checker written in Go then compares every answer with the one true order of the writes.

## Results

December 24, 2026, on the free plan. The main copy was in western North America. The rules were [written down](docs/rules.md) before each set of runs.

**The promise held.** In 11 runs, no rule was broken in 2,242 reads, 2,144 of them answered by a copy other than the main one.

**It isn't luck: without the session's bookmark, old answers appear.** A bookmark is a short text that tells the next copy how new it has to be. The same steps without it:

| | With bookmark | Without |
|---|---|---|
| Sessions moving between regions | 0 of 739 reads out of date | 3 of 739 |
| Write near the main copy, read far away | 0 of 540 | 4 of 540 |
| The same with 256 KB records | 0 of 240 | **45 of 240** |

**The copies are fast.** A copy near the writer had the new record at the first look, 120 times out of 120. A typical first look came 10 to 37 ms after the write was confirmed, depending on the region.

**A lost reply is the real danger.** I killed clients right after they sent a write, then sent the write again, as many programs do:

| Client killed after | First try had been saved anyway | Saved twice, plain retry | Saved twice, retry with a key |
|---|---|---|---|
| 0 ms | 19 of 48 | 7 of 24 | 0 of 24 |
| 25, 100 or 400 ms | 144 of 144 | 72 of 72 | 0 of 72 |

Cloudflare's docs [warn about this](https://developers.cloudflare.com/d1/best-practices/retry-queries/) and recommend the key.

**Restoring a backup is silent.** I took the database back in time while sessions were open, twice. The sessions got no error. Their confirmed records were gone, and the database gave the same record numbers to new records. So a number that a customer already has in an email can end up pointing to somebody else's record. The documentation doesn't say what open sessions should see, so this is an observation, not a broken promise.

## How it works

1. **A plan.** The Go program decides every step of every session from a seed: which region, and read or write.
2. **Clients around the world.** A Cloudflare Worker starts one client near each region (a Durable Object). When a session moves, it hands its bookmark to the next client.
3. **One true order.** All writes go through the main copy, which numbers them. At the end, those numbers are the order everyone should have seen.
4. **The checker** compares each session with that order: the four promises in [Cloudflare's documentation](https://developers.cloudflare.com/d1/best-practices/read-replication/), plus three rules they rest on.
5. **Checking the checker.** For every history, it breaks each rule on purpose 100 times and has to catch all of them. It does.

The lesson version, from the basics: [One true order](docs/notes/01-one-true-order.md).

## Try it

The histories of all runs are in [results](results), so the checker works without a Cloudflare account. It needs Go 1.27 or newer.

```
go test ./...
go run ./cmd/keeps check results/travel-1.jsonl
go run ./cmd/keeps check -control results/race-control-large-1.jsonl
```

To run your own, create a D1 database with read replication on, put its id in `worker/wrangler.jsonc`, set a `KEEPS_KEY` secret and deploy the `worker` folder. The Worker stops itself at 15,000 written rows a day, because the free plan's limits are shared by everything in the account.

## What this doesn't show

- These runs can't cut the network between Cloudflare's own machines. They show what one careful outside user sees on one evening.
- Region hints are best effort. Clients meant for eastern Europe ran in Stockholm or Milan.
- Old answers without a bookmark came in clusters, so the percentages would differ on another day.
- One run with large records and bookmarks was cut off by my own 45-second limit and left no history. I ran it again with more time.
- Killing a client is my stand-in for a lost connection.

## Credit

[Jepsen](https://jepsen.io) made this kind of testing well known, and [Conver](https://github.com/pviotti/conver) checked the same promises on other databases. This is a small outside test. It isn't a Jepsen report and has no connection to Cloudflare.
