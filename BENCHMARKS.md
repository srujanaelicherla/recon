# Synthetic matching benchmark

These figures describe one fixed set of six synthetic payments. They are not a measurement of real bank statements, and they are not a production accuracy claim.

Command:

```bash
go test -count=1 -timeout 30s -v ./internal/eval
```

Run on 2026-12-18. Dataset hash `d546bf847e6c5330c068d18c38088d168566838fc34457acd98c090380204eab`. Machine: Apple M3 Pro, Darwin arm64, Go 1.27.5.

| Method | Precision | Recall | F1 | False-positive confirmations | Share sent to review | Elapsed |
| --- | --- | --- | --- | --- | --- | --- |
| reference-only | 0.333 | 1.000 | 0.500 | 2 | 0.500 | 37.875µs |
| amount-date | 0.333 | 1.000 | 0.500 | 2 | 0.500 | 7.917µs |
| match-v1 | 0.333 | 1.000 | 0.500 | 2 | 0.333 | 57.75µs |
| match-v1+assignment | 1.000 | 1.000 | 1.000 | 0 | 0.667 | 46.458µs |

The set has one payment that should be confirmed and five that should not. Two of those five are equal-score payments for the same invoice. `match-v1` marks both ready. Assignment sends both to review, which is why its false-positive count on this set is 0 and its review share is higher. Precision is preferred to recall. A perfect score on six constructed rows does not predict the next statement.

## Outstanding query at 10,000 invoices

`TestAcceptance` inserted 10,000 issued invoices, ran `ANALYZE invoices`, and explained:

```sql
SELECT COALESCE(sum(total_minor - allocated_minor - credited_minor), 0)
FROM invoices
WHERE workspace_id = $1 AND currency = 'INR' AND status = 'issued'
```

Plan, PostgreSQL 14.19:

```text
Aggregate  (cost=483.10..483.11 rows=1 width=32)
  ->  Seq Scan on invoices  (cost=0.00..408.07 rows=10004 width=24)
        Filter: ((workspace_id = '…'::uuid) AND (currency = 'INR'::text) AND (status = 'issued'::text))
```

`invoices_open_idx` on `(workspace_id, status, due_date)` was not chosen. The predicate also filters currency and sums an expression, and the planner’s cost for 10,004 rows stayed under 500. No expression index was added.
