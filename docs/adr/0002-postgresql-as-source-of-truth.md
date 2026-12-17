# ADR 0002 — PostgreSQL is the source of truth

Date: 2026-12-17. Status: proposed.

## Decision

Balances, invoices, imports, jobs, and idempotency keys live in PostgreSQL. The browser and the worker treat the database transaction as the commit point. Caches of `allocated_minor` are hints that a deferred constraint must agree with the summed rows.

## Why

The correctness rules are set-based and concurrent: unique bank references, balanced journal lines, allocation caps, and `SKIP LOCKED` job leases. PostgreSQL can enforce those in one transaction. An application-only check cannot.

Supabase is the hosted PostgreSQL and auth provider we expect to use. Local and CI use plain PostgreSQL so tests do not depend on a cloud project.

## Rejected

- SQLite. Simpler local setup, and a weak fit for row-level security, concurrent workers, and the hosted path.
- The Supabase client in the browser as the data API. It would put authorization in a second style of policy and would expose a broader query surface.
- Dual writes to a search index or Redis as part of the commit. They add failure modes before there is a measured need.
