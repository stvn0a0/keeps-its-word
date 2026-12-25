# Lesson 1: one true order

## The story

You post a photo, then refresh the page. The photo is missing. You refresh again and it's there. Nothing was lost. The first refresh asked a copy of the database that hadn't heard about your photo yet.

Companies keep copies because distance costs time. In a cable, light needs about 60 ms from Los Angeles to Sydney, one way, so a nearby copy answers much faster than a far one. The price is that a copy is always a little behind.

**Pause:** if every copy is a little behind, how can a database promise that you'll always see your own photo?

## The trick: a bookmark

Every write goes through one main copy, which gives it the next number: 1, 2, 3 and so on. Copies receive the writes in that order. So a copy is never wrong, only behind: it shows the first 90 writes while the main copy already has 97.

When you write number 97, you get a bookmark that says "97". With your next read you hand it over. A copy that has only reached 90 must wait, or pass your question to the main copy. That's the whole trick, and it costs nothing when the copy is already up to date.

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

The second one nearly got us. Our first control saw 3 old answers in 739 reads, and a harder one 4 in 540, because the copies are so fast. Only with 256 KB records did the copies fall behind: 45 of 240. The same steps with the bookmark: 0 of 240. That pair of numbers is the strongest evidence in the project.

## Points to remember

- **One main copy numbers all writes.** Copies follow in the same order, so they're behind but never mixed up.
- **A bookmark is a minimum:** "answer me with at least this much."
- **This is called sequential consistency.** It's about what one session sees, not about everyone seeing the same thing at the same moment.
- **A zero needs a control.** Show that the test could have failed.
- **No reply doesn't mean not saved.** Send a write again only with a key that makes the second one harmless.
- **If asked "what surprised you?"** Two things: a restore gives open sessions no warning and reuses record numbers, and my first control was too gentle.
