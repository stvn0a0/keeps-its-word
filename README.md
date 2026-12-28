# Keeps Its Word

Cloudflare's D1 database keeps copies of your data in six parts of the world. It promises that within one session you never see the data go back in time, whichever copy answers. This project tests that promise from the outside.

Clients near all six regions write numbered records and read them back at the same time. A checker written in Go then compares every answer with the one true order of the writes.

**Main result:** no rule was broken in 2,722 reads, over 15 runs on two days. In runs at the same moment, 26 of 240 reads were out of date without the bookmark that tells the next copy how new it has to be, and 0 of 240 with it.

**The hard part is trusting a zero.** It can also mean that the checker is blind or the test too gentle. So the checker has to find errors planted in the same histories, and the runs without bookmarks have to show old answers.

**Built here:** the Go program that plans the runs, the Worker with the clients, and the checker. **Off the shelf:** Cloudflare's D1, Workers and Durable Objects, and Go's standard library.

[Case study with charts](https://stvn0a0.dev/work/keeps-its-word/) · [Check it yourself, without a Cloudflare account](#try-it)

## Results

December 24 and 25, 2026, on the free plan. The main copy was in western North America. The rules for the consistency runs were [written down](docs/rules.md) before each set, including what I expected and got wrong.

**The promise held.** In 15 runs, no rule was broken in 2,722 reads, 2,505 of them answered by a copy other than the main one. The table leaves out 723 of these reads: their sessions stayed in one region and had no run without bookmarks to compare with.

**Without the session's bookmark, old answers come in bursts.** A bookmark is a short text that tells the next copy how new it has to be. Most of the time the copies keep up so well that it makes no difference. Then a copy falls behind, and without a bookmark nothing tells you:

| Reads out of date | With bookmark | Without |
|---|---|---|
| Sessions moving between regions | 0 of 739 | 3 of 739 |
| Write near the main copy, read far away | 0 of 540 | 4 of 540 |
| The same with 256 KB records | 0 of 720 | 137 of 720 |
| Of those, both kinds at the same moment | **0 of 240** | **26 of 240** |

In two runs, one right after the other, the copy in Asia-Pacific was stuck. All 44 reads there came back without a single record of their run, while the other copies gave 1 old answer in 196 reads. In two later runs, all five far copies gave old answers. Nothing in the answers said so. When I ran the first of them again with bookmarks a few minutes later, that copy was still catching up: reads there waited up to 1.5 seconds or were answered by the main copy, and none was old.

Most of these runs took turns, so a burst could have missed the ones with bookmarks. The last row settles that: two pairs ran at the same moment, over the same steps. Every old answer came from a copy that was behind. The main copy answered 251 of these 480 reads itself. Of the reads that another copy answered, 26 of 108 were old without a bookmark and 0 of 121 with one.

**A lost reply is a real danger.** I killed clients right after they sent a write, then sent the write again, as many programs do:

| Client killed after | First try had been saved anyway | Saved twice, plain retry | Saved twice, retry with a key |
|---|---|---|---|
| 0 ms | 19 of 48 | 7 of 24 | 0 of 24 |
| 25, 100 or 400 ms | 144 of 144 | 72 of 72 | 0 of 72 |

Cloudflare's docs [warn about this](https://developers.cloudflare.com/d1/best-practices/retry-queries/) and recommend the key.

**Restoring a backup gives idle sessions no warning.** I took the database back in time while sessions were open but quiet, twice. When they went on, they got no error. Their confirmed records were gone, and the database gave the same record numbers to new records. So a number that a customer already has in an email can end up pointing to somebody else's record. Cloudflare [documents an error](https://developers.cloudflare.com/d1/reference/time-travel/) for queries that are running during a restore, but not what an idle session should see. This is an observation, not a broken promise.

## How it works

1. **A plan.** The Go program decides every step of every session from a seed: which region, and read or write.
2. **Clients around the world.** A Cloudflare Worker starts one client near each region (a Durable Object). When a session moves, it hands its bookmark to the next client.
3. **One true order.** All writes go through the main copy, which numbers them. At the end, those numbers are the order everyone should have seen.
4. **The checker** compares each session with that order: the four promises in [Cloudflare's documentation](https://developers.cloudflare.com/d1/best-practices/read-replication/), plus three rules they rest on.
5. **Checking the checker.** For every history with bookmarks, it breaks each rule on purpose 100 times and has to catch all of them, or the check fails.

The lesson version, from the basics: [One true order](docs/notes/01-one-true-order.md).

## Try it

The histories of the 27 consistency runs that finished are in [results](results), so the checker works without a Cloudflare account. It needs Go 1.27 or newer and no other packages. The repository is about 2 MB. On my PC, the first time took about 10 seconds in Ubuntu 24.04 (WSL) and about a minute in Windows 11.

```
git clone https://github.com/stvn0a0/keeps-its-word.git
cd keeps-its-word
go test ./...
go run ./cmd/keeps check results/travel-1.jsonl
go run ./cmd/keeps check -control results/race-control-large-3.jsonl
```

The first check finds no broken rule and catches every planted error:

```
results/travel-1.jsonl
  236 reads (236 from copies, 0 out of date), 124 confirmed writes, 0 without a reply, 0 failed reads, 124 records saved
  reads never go back in time            broken   0 times   planted errors caught: 100 of 100
  ... and the same for the other six rules
```

The second is the run without bookmarks that had the most old answers, 65 of 120 reads. It is meant to print broken promises. In `worker`, `npm ci` and `npm test` run the real Worker with an empty local database, also without an account.

To run your own, you need a Cloudflare account and Node 24, the version CI uses. Create a D1 database in western North America (`--location wnam`) with read replication on, put its id in `worker/wrangler.jsonc` and set a `KEEPS_KEY` secret. In the `worker` folder, run `npm ci` and `npm run deploy`. Then start a run from the main folder with the Worker's address and the same key (in PowerShell, set both with `$env:` first):

```
KEEPS_URL=https://your-worker-address KEEPS_KEY=your-key go run ./cmd/keeps run -scenario travel
```

The Worker refuses work that could take the day past 15,000 written rows, because the free plan's limits are shared by everything in the account. Work that is still running counts with the most it can use.

## What this doesn't show

- These runs can't cut the network between Cloudflare's own machines. They show what one careful outside user sees on two days.
- The Worker has changed since these runs: it now sets rows aside before it starts any work. No runs with the new version are saved here.
- I don't know why copies fall behind. Large records and a quiet spell beforehand are my guesses, not findings.
- The controls broke only two of the rules: reads going back in time, and missing your own writes. With one main copy numbering all writes, a copy that is merely behind can't break the order of writes.
- Two runs with large records and bookmarks were cut off by a 45-second limit of mine while a copy was stuck, and left no history. I repeated them with more time. The first try at running both kinds at the same moment was stopped by the daily limit on written rows and left no history either. I repeated it the next day. The program now keeps what it has when a run fails.
- With small records, the copy nearest the writer was never behind at the first look (120 tries), so I could not measure its delay.
- Region hints are best effort. The clients meant for eastern Europe ran in Milan.
- Killing a client is my stand-in for a lost connection.

## Credit

[Jepsen](https://jepsen.io) made this kind of testing well known, and [Conver](https://github.com/pviotti/conver) checked the same promises on other databases. This is a small outside test. It isn't a Jepsen report and has no connection to Cloudflare.
