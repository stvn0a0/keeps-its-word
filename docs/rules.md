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
