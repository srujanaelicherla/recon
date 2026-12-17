# ADR 0006 — Financial consistency

Date: 2026-12-17. Status: proposed.

## Decision

Each financial mutation is one PostgreSQL transaction that:

1. Claims the idempotency key.
2. Locks payments in id order, then invoices in id order, with `FOR UPDATE`.
3. Re-reads remaining amounts.
4. Inserts append-only allocations and journal lines.
5. Lets a deferred constraint check that the entry sums to zero and that caches match the summed allocations.

Isolation level is `READ COMMITTED`. The locks are what serialize competing allocations. Corrections are new rows with `reversal_of` set.

The sign convention for `ledger_lines.amount_minor` is debit positive, credit negative.

## Why

A double-click, a retry, and two accountants confirming the same payment are normal. The unique idempotency key makes the retry harmless. The row lock makes the race visible to the second transaction. Append-only history is what makes an undo explainable.

## Rejected

- Last-write-wins on `allocated_minor` from the client. Lost updates.
- `SERIALIZABLE` for every request. Correct, and it turns ordinary reads into retry storms. We can adopt it later for the allocation transaction if the lock tests ever show a hole.
- Soft deletes of allocations. They look like history and are easy to forget in a `SUM`.
- Distributed locks in Redis. The rows that matter are already in Postgres.
