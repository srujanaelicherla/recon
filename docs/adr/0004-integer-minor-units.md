# ADR 0004 — Integer minor units

Date: 2026-12-17. Status: proposed.

## Decision

Authoritative amounts are `bigint` minor units. INR exponent is 2. Quantities are micros. Tax rates are basis points. Rounding is half away from zero, specified in [FINANCIAL_INVARIANTS.md](../../FINANCIAL_INVARIANTS.md). The server recomputes invoice totals.

## Why

Binary floating point cannot represent 0.10 exactly. A reconciliation product that drifts by one paise will fail its own duplicate and allocation tests. Integers make the invariant "allocated cannot exceed the payment" a comparison of integers.

## Rejected

- `float64` or JavaScript `number` as the stored amount. JavaScript can display a formatted string; it must not be the authority.
- `numeric` in Postgres without a Go type discipline. `numeric` is acceptable as a transport, and it is easy to convert through `float64` by mistake. Minor units make the mistake obvious in review.
- Banker's rounding. Half-even is defensible and is harder to explain on an invoice. Half away from zero matches the commercial expectation. The function is fixed now so tests have one answer.

Currency exponents live in code as a table (`INR: 2`) so a later 0-exponent or 3-exponent currency does not require a schema migration. The MVP still only enables INR in the UI.
