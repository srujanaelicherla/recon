# ADR 0010 — Derived overdue status and per-currency totals

Date: 2026-12-17. Status: proposed.

## Decision

Invoice status stored in the database is `draft`, `issued`, or `cancelled`. Paid, partially paid, and overdue are queries:

- Outstanding is `total_minor - allocated_minor - credited_minor`.
- Overdue is outstanding greater than zero and `due_date` before the current date in the workspace time zone.
- Dashboard totals always include a currency predicate. A request without a currency is rejected.

## Why

A nightly job that flips invoices to `overdue` is wrong for the hours around midnight and wrong the moment a payment is allocated. A stored `paid` flag drifts from the ledger. Computing both from the invariant columns keeps one definition.

Adding INR outstanding to USD outstanding produces a number with no unit. Refusing the sum is the honest report.

## Rejected

- A status column maintained by the application on every allocation. It will be forgotten on one path (credit note, reversal, or import).
- A workspace setting called "display currency" that converts silently. There is no rate source in the MVP, and a stale rate would mis-state receivables.
