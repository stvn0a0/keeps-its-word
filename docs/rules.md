# The rules, written before the first real run

December 24, 2026.

**Runs.** Three with sessions that stay in one region (`steady`), three with sessions that move between regions and take their bookmark along (`travel`), seeds 1 to 3. Three sessions per region, 20 steps each, all at the same time. That is 360 steps per run.

**The promise holds in these runs if**

1. no rule is broken in any of the six runs,
2. at least 500 reads were answered by a copy other than the main one, and
3. the checker catches every error planted in the same histories.

**One broken rule is a finding.** It gets rerun with the same seed, and reported with its history whether or not it happens again.

**The control** moves between regions and throws the bookmark away, seeds 1 to 3. It should see old answers. If it never does, the test was too gentle to prove anything, and that is the result.

**Not claimed.** These runs can't cut the network between Cloudflare's own machines. They show what one careful outside user would see on ordinary days, not that the promise can never break.

## Added after the first nine runs

The first control saw old answers in only one of its three runs (3 of 739 reads), so it was gentle. The lag measurement shows why: a copy near the writer had the new record by the first look, 120 times out of 120.

**`race`** makes it harder. Every session writes next to the main copy and then reads far away at once, so the far copy has the least time to catch up. **`race-control`** takes the same steps without bookmarks. Seeds 1 to 3 each, 18 sessions of 20 steps, the same pass rule. I expect the control to see old answers in at least 5% of its reads. If it doesn't, this test is too gentle as well.

**Result of that expectation: missed.** The race control saw old answers in about 1% of its reads, not 5%.

## Added after the race

**`race -pad 256`** puts 256 KB in every record, so the copies have more to move. Seeds 1 and 2, with and without bookmarks, two sessions per region, 20 steps each, the same pass rule. The same 5% is expected of the control.

**What happened, noted afterwards.** The control saw old answers in 45 of 240 reads, so the 5% was met, but 44 of them came from the copy in Asia-Pacific, which showed none of the new records for at least a minute. The other copies kept up: 1 old answer in 196 reads. So large records may not be the cause. Two runs with bookmarks (seeds 1 and 2) were cut off at 45 seconds during those minutes and are lost. They were repeated four minutes later, when the copy had nearly recovered. The large race also has too few reads (240) to meet rule 2 by itself.

## Added after a review

Two more pairs of `race -pad 256`, seeds 3 and 4, each control right before its run with bookmarks, with five minutes of time. The question: does the copy fall behind again when the table isn't new? I don't know what to expect.

**What happened, noted afterwards.** Seed 3, the first run after 15 quiet minutes: all five far copies fell behind, 65 of 120 reads out of date. The run with bookmarks started seconds later: 0 of 120. Seed 4: 1 of 120 and 0 of 120. So old answers come in bursts, and may follow a quiet spell.

## Last addition of the evening

A run with bookmarks and its control so far ran one after the other, so a burst could hit only one of them. Seeds 5 and 6 run both **at the same time**, each after ten quiet minutes. If the control sees a burst and the sessions with bookmarks don't, the bookmark is the reason.

**What happened, noted afterwards.** Not measured yet. The day's limit on written rows stopped both runs, and the program lost what the sessions had seen because it could not fetch the true order. It now saves that first.

**Measured on December 25.** Both pairs ran as planned, the first after about 20 quiet hours, the second after ten quiet minutes.

| | Out of date without bookmarks | With bookmarks, same moment |
|---|---|---|
| Seed 5 | 22 of 120, in all five far regions | 0 of 120 |
| Seed 6 | 4 of 120, in Asia-Pacific and eastern Europe | 0 of 120 |

By the rule above, the bookmark is the reason. Every old answer came from a copy, none from the main one. After the quiet spells the main copy answered many of the far reads itself, with and without bookmarks: 174 of 240 for seed 5, 77 of 240 for seed 6.
