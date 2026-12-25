# Keeps Its Word

Cloudflare's D1 database keeps copies of your data around the world and promises that within one session you never see it go back in time. This project tests that promise from the outside.

Programs in several parts of the world write numbered records and read them back. Connections are broken on purpose. A separate checker, written in Go, then compares every answer with what the documentation promises.

**Status:** first check. No results to report yet.

## What will be checked

The promises come from Cloudflare's page on [read replication](https://developers.cloudflare.com/d1/best-practices/read-replication/):

1. Reads never go back in time.
2. You see your own writes.
3. Writes keep their order.
4. A write that follows a read lands after what was read.

Two situations get extra attention: retrying a write after the reply was lost, and restoring the database to an earlier time while sessions are open.

A second run throws the session information away on purpose. It should produce old answers, which shows that the checker can catch them.

## Credit

[Jepsen](https://jepsen.io) made this kind of testing well known, and [Conver](https://github.com/pviotti/conver) checked the same promises on other databases. This is a small outside test on the free plan, not a Jepsen report, and it isn't connected to Cloudflare.
