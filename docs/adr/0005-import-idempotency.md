# ADR 0005 — Import idempotency

Date: 2026-12-17. Status: proposed.

## Decision

Three different situations get three different mechanisms.

| Situation | Mechanism | Effect on totals |
| --- | --- | --- |
| The same bytes are uploaded again for the same source account | Unique `(workspace_id, source_account_id, content_sha256)` among active batches | No new transactions |
| A row carries a bank reference already stored for that source account, with the same amount and direction | Unique `(workspace_id, source_account_id, reference)` | Row skipped |
| Same reference, different amount | Insert does not overwrite; row becomes `needs_review` | No change until a person decides |
| No reference, but date, amount, direction, and narration match an existing row | Classified `possible`, no unique constraint | Held out of totals until the user skips or imports as new |
| Worker crashes mid-batch | `last_committed_row` plus ledger idempotency key `import-row:{row_id}` | Resume does not double-post |

A file hash does not solve overlapping months, because the files differ. A unique constraint on amount plus date would solve overlaps by destroying legitimate repeated UPI payments. That constraint is rejected.

## Processing

Confirming an import enqueues one job whose idempotency key is the batch id. The worker leases it, commits rows in chunks, and advances `last_committed_row` in the same transaction as the inserts for that chunk. Each cash journal uses the import row id as its idempotency key.

## Rejected

- Always dedupe on amount, date, and narration. Incorrectly merges two real payments.
- Always insert, even when the UTR matches. Incorrectly doubles cash when a customer exports overlapping months.
- In-memory dedupe during a single parse. Does nothing for a second upload next week, and does nothing after a crash.
