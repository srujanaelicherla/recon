# Financial invariants

Status: these rules are the contract. Issue, credit, import, and allocation journals now follow them. Current behavior is in `IMPLEMENTATION_STATUS.md`.

Recon keeps an operational subledger for invoices, payments, allocations, credit notes, and reversals. It is not a statutory general ledger.

## Money

- Persisted amounts are `bigint` minor units. INR uses exponent 2, so ₹15,000.00 is `1500000` paise.
- Currency is an ISO 4217 code stored beside every amount. A sum without a `GROUP BY currency` is a defect.
- The MVP accepts INR in the product UI. Other currencies may be stored later. Allocation requires the payment currency and the invoice currency to be equal.
- There is no exchange-rate table in the MVP, so nothing converts currencies.
- Quantities are `bigint` micros (1.5 hours = `1500000`). They are not floats.
- Tax rates are basis points (`1800` = 18%). GST components (CGST, SGST, IGST) are optional rows that must sum to the line tax.
- Intermediate products use an overflow check (`bits.Mul64` or equivalent) and reject the request on overflow.
- Rounding is half away from zero, in integer arithmetic, on positive amounts. Credit notes store positive magnitudes on their own documents so the rounding function stays in the positive domain.

```text
DivRoundHalfAwayFromZero(numerator, denominator):
  q = numerator / denominator
  r = numerator % denominator
  if r * 2 >= denominator then q = q + 1
  return q
```

Worked tax case, to be turned into a unit test in Phase 2:

- Quantity 1.5 (`1500000` micros) × ₹100.00 (`10000` paise) = ₹150.00 (`15000` paise) exactly.
- GST 18% (`1800` bps): `DivRoundHalfAwayFromZero(15000 * 1800, 10000)` = `2700` paise.
- Half-unit case: taxable `1` paise at `5000` bps → numerator remainder `5000`, `2 * 5000 >= 10000`, result `1` paise.

Line total = rounded extension + rounded tax − line discount. Invoice subtotal, discount, tax, and total are stored and must equal the sum of the lines. A discount is an explicit minor-unit amount or a single basis-point discount applied once to the subtotal with the same rounding function. Percentages are not applied with floating point.

Invoice numbers come from `invoice_counters`, one row per workspace and financial year, locked with `SELECT FOR UPDATE`. A cancelled draft may be discarded. An issued number is never reused. Gaps are acceptable if a process crashes after incrementing the counter and before commit: the counter increment lives in the same transaction as the insert, so a rollback does not burn a number. That means numbering is gapless only when the transaction commits. A failed transaction retries cleanly.

## Document balances

For an issued invoice, in one currency:

```text
0 <= allocated_minor
0 <= credited_minor
allocated_minor + credited_minor <= total_minor
outstanding_minor = total_minor - allocated_minor - credited_minor
```

For a payment (a transaction with direction `credit`):

```text
0 <= allocated_minor <= amount_minor
unallocated_minor = amount_minor - allocated_minor
```

Debits (money out) are not allocated to sales invoices in the MVP, except when a debit is confirmed as the reversal of a prior credit.

A credit note is a positive amount linked to one invoice. Issuing it increases `credited_minor` inside the same transaction. It is rejected if it would push `allocated_minor + credited_minor` above `total_minor`.

Overpayment does not increase `allocated_minor` past `outstanding_minor`. The extra paise remain `unallocated_minor` on the payment. The user can allocate that remainder to another invoice later. The MVP does not invent a separate "customer wallet" balance.

## Journal

Each financial event appends one `ledger_entries` row and two or more `ledger_lines`. A deferred constraint rejects the commit unless the lines for that entry sum to zero. All lines of an entry share one currency.

Accounts:

| Account | Meaning |
| --- | --- |
| `accounts_receivable` | What issued invoices say customers owe |
| `invoiced` | The credit side of issuing an invoice. Reports may call this "invoiced". They must not call it profit. |
| `bank_clearing` | Recorded statement activity. Debited when cash comes in, credited when cash goes out. Not a bank's official balance. |
| `unapplied_cash` | Imported credits not yet allocated |
| `outflow` | The debit side of an imported bank debit (money out). Reports may call the sum "cash out". They must not call it an expense category breakdown. |

Events:

| Event | Lines |
| --- | --- |
| Issue invoice for T | DR accounts receivable T, CR invoiced T |
| Import credit for P | DR bank clearing P, CR unapplied cash P |
| Import debit for P | DR outflow P, CR bank clearing P |
| Allocate A from payment to invoice | DR unapplied cash A, CR accounts receivable A |
| Issue credit note C | DR invoiced C, CR accounts receivable C |
| Reverse an allocation | The opposite of that allocation, new entry, `reversal_of` set |
| Reverse a payment that was a bank reversal | Compensating cash entry, and reversals of its allocations first |

Lines that belong to an invoice or a payment carry that id so a statement of one document can be rebuilt without parsing descriptions.

`ledger_lines.amount_minor` is signed: debit positive, credit negative. A balanced entry sums to zero. This is the only sign convention.

Caches on `invoices.allocated_minor` and `transactions.allocated_minor` exist for reads. A deferred constraint trigger sets each cache from `SUM` of allocations that are not reversed and fails the transaction if the application wrote a different number.

## Worked example

Invoice INV-1042 for ₹15,000.00 (`1500000` paise), then a matching UPI credit, then confirmation.

1. Issue
   - DR accounts receivable `1500000` (invoice INV-1042)
   - CR invoiced `1500000`
2. Import the credit
   - DR bank clearing `1500000` (transaction T)
   - CR unapplied cash `1500000`
3. Confirm allocation
   - DR unapplied cash `1500000`
   - CR accounts receivable `1500000`

After commit: invoice outstanding is 0, payment unallocated is 0, each entry sums to 0. Bank clearing still holds `1500000` because the cash remains recorded. Invoiced still holds a `1500000` credit because the invoice was issued. Those two facts are different and the dashboard shows them as different numbers.

Partial payment of ₹2,000 against a ₹5,000 invoice posts an allocation of `200000` paise only. Outstanding becomes `300000` paise.

## Idempotency

| Operation | Idempotency key |
| --- | --- |
| Cash entry for an imported row | `import-row:{row_id}` |
| Issue invoice | Client `Idempotency-Key` |
| Allocation | Client `Idempotency-Key`, or `suggestion:{id}` for bulk confirm |
| Reversal | Client `Idempotency-Key` |

The unique constraint is `(workspace_id, idempotency_key)` on `ledger_entries` and on `allocations`. A retry inserts nothing new and returns the original response.

## Concurrency

Allocation and reversal run in one database transaction at `READ COMMITTED` with explicit locks:

1. Insert the idempotency record. On conflict, return the stored response if the request hash matches.
2. Lock the payment rows `FOR UPDATE` in ascending id order.
3. Lock the invoice rows `FOR UPDATE` in ascending id order.
4. Re-read outstanding and unallocated amounts.
5. Reject the whole transaction if any proposed slice is below 1 minor unit, currencies differ, the payment is reversed, the invoice is not `issued`, or a slice exceeds the remaining amount.
6. Insert allocations, ledger lines, and audit event.
7. Commit.

Locking payments before invoices, each list sorted by id, is the deadlock rule. Every code path that locks both uses this order. A test in Phase 5 must run two allocations that share an invoice from two goroutines and assert one success and one rejection, with zero invariant violations.

The application does not use a cache lock or a frontend check as the control. Advisory locks are unnecessary if row locks are held.

## Cancellations and history

- Issued invoices are not deleted.
- Confirmed allocations are not deleted. Reversal appends a new allocation link and a compensating journal, and marks the original reversed.
- Import rows that became transactions are not deleted when the source file is deleted.
- Workspace deletion, once implemented, is an explicit audited operation, not a cascade fired by a UI refresh.

## Invariants the tests must pin

1. No entry commits with a non-zero line sum.
2. No allocation commits above remaining payment or remaining invoice balance.
3. No allocation commits across currencies.
4. Repeating an idempotency key does not change balances.
5. Concurrent allocations of one payment cannot make `allocated_minor` exceed `amount_minor`.
6. A reversal restores outstanding and unallocated amounts and leaves the original rows in place.
7. Two currencies never appear in one overview total.
8. Imported credits equal the sum of bank-clearing debits for those transactions.
