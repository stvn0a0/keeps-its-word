# Lesson 1: one true order

## The story

You post a photo, then refresh the page. The photo is missing. You refresh again and it's there. Nothing was lost. The first refresh asked a copy of the database that hadn't heard about your photo yet.

Companies keep copies because distance costs time. In a cable, light needs about 60 ms from Los Angeles to Sydney, one way, so a nearby copy answers much faster than a far one. The price is that a copy is always a little behind.

**Pause:** if every copy is a little behind, how can a database promise that you'll always see your own photo?

## The trick: a bookmark

Every write goes through one main copy, which gives it the next number: 1, 2, 3 and so on. Copies receive the writes in that order. So a copy is never wrong, only behind: it shows the first 90 writes while the main copy already has 97.

When you write number 97, you get a bookmark that says "97". With your next read you hand it over. A copy that has only reached 90 must wait, or let the main copy answer. That's the whole trick. When the copy is already up to date, it costs nothing. When it's stuck, you see the price: in one run, reads in Asia took up to 1.5 seconds instead of 15 ms, or were answered from America. But none was old.

## How to catch a liar

Suppose the promise is broken once in a while. How would you notice? Write everything down:

- each session's steps, in order, with the answers it got
- the numbers the main copy gave out

Then compare. If you wrote number 97 and a later read shows only up to 90, you've caught it. All four promises become comparisons like that:

| Promise | What the checker compares |
|---|---|
| Reads never go back in time | this read's newest number is at least the last read's |
| You see your own writes | this read's newest number is at least your last write's |
| Writes keep their order | your second write's number is larger than your first's |
| A write lands after what was read | your write's number is larger than the newest you had read |

**Pause:** the checker reports zero problems. Did the database pass, or is the checker blind?

## Two ways to trust a zero

1. **Plant errors.** Take a real history, break one rule in it, and check again. Ours caught all of them, 100 tries per rule and history.
2. **Run a control.** Do the same steps without the bookmark. If old answers never appear, the test was too gentle to prove anything.

The second one nearly got me, twice.

**First:** my control saw 3 old answers in 739 reads, and a harder one 4 in 540. The copies are usually so fast that the test was too gentle.

**Then** I put 256 KB in every record, and the control saw 45 old answers in 240 reads. I wrote "large records make the copies fall behind" and was pleased. A second look by region showed that 44 of the 45 came from one copy, in Asia. It was stuck for at least a minute and showed none of the new records, while the other four kept up. My number was right and my explanation wasn't.

So old answers come in bursts. That changes how to test: a run with bookmarks and a run without should happen at the same moment, or the burst may hit only one of them.

**So I ran both at once,** twice, over the same steps. Without the bookmark, 26 of 240 reads were old. With it, 0 of 240. Same moment, same copies, one difference. That is the strongest evidence in the project.

## Points to remember

- **One main copy numbers all writes.** Copies follow in the same order, so they're behind but never mixed up.
- **A bookmark is a minimum:** "answer me with at least this much."
- **This is called sequential consistency.** It's about what one session sees, not about everyone seeing the same thing at the same moment.
- **A zero needs a control.** Show that the test could have failed.
- **Split a surprising number before explaining it.** By region, by run, by time.
- **Compare at the same moment.** Otherwise something else may have changed in between.
- **No reply doesn't mean not saved.** Send a write again only with a key that makes the second one harmless.
- **If asked "what surprised you?"** Two things: a restore gives idle sessions no warning and reuses record numbers, and one stuck copy produced almost all of my first "old answers".
