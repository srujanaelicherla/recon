# ADR 0009 — PostgreSQL job queue

Date: 2026-12-17. Status: proposed.

## Decision

Jobs are rows. The worker claims with `FOR UPDATE SKIP LOCKED`, sets a lease, heartbeats, and retries with capped exponential backoff. The dead state is visible in import history. Handlers are idempotent because a crash after the financial commit and before the job row is marked succeeded will run the handler again.

## Why

Imports must survive a process restart and must not double-post. A table in the same database as the import batch can commit the "job exists" fact in the same transaction as the user's confirm. An external queue cannot do that without an outbox, which is a second moving part.

At beta volume (one worker, statements up to 50,000 rows) a Postgres queue is enough.

## Rejected

- Redis or SQS now. Justified only after a measured backlog or a second worker host that Postgres cannot serve. We do not have that measurement.
- In-process goroutines only. They vanish on deploy and on crash.
- `LISTEN/NOTIFY` as the durability mechanism. Useful as a wake-up hint later. Durability still has to be the row.

A transactional outbox for email and webhooks can use this same table when those features exist.
