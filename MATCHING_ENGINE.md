# Matching engine

Status: Phase 0 proposal. Algorithm version name: `match-v1`. No implementation and no measured accuracy exist yet.

The matcher suggests how an imported **credit** (money in) might be applied to open invoices. A person or a strict policy confirms it. The matcher does not post the ledger.

Scores are heuristic ranks from 0 to 1000. They are not probabilities. The product must not call a score a likelihood, a confidence percentage, or a calibrated probability.

## What a suggestion contains

- Score
- Recommended action: `ready_to_confirm`, `review`, or `no_match`
- Proposed allocation amounts
- Signals that support the suggestion
- Signals that conflict
- Alternative candidates, up to five
- Algorithm version

## Hard filters

A pair is not a candidate when:

- Currencies differ
- The invoice is not `issued` or its outstanding balance is zero
- The payment has no unallocated amount
- The payment is a debit and is not being considered as a bank reversal

Currency mismatch is reported on the payment as "no compatible invoice", not as a low-scoring suggestion.

## Signals

| Signal | Points |
| --- | --- |
| Extracted token equals an open invoice number | 400 |
| Customer name similarity, scaled | 0–150 |
| Confirmed alias hits the narration | 120, used when it beats the name score |
| Unallocated amount equals outstanding | 250 |
| Unallocated amount is positive and lower than outstanding | 80 |
| Amount is higher than outstanding and the reference matched | 40 |
| Posted date is on or after the issue date and within 120 days after the due date | 50 |
| A previously confirmed alias came from this counterparty text | included in the alias signal |

Penalties:

| Condition | Points |
| --- | --- |
| Narration strongly matches a different customer's name or alias | −200 |
| Posted more than 5 days before the invoice issue date | −40 |

A reference that belongs to a different invoice is not a penalty on the wrong invoice. That invoice simply does not receive the 400 points. If the token matches one open invoice, only that invoice receives the reference signal.

Customer similarity uses a bounded scorer (PostgreSQL `pg_trgm` for candidate retrieval, and a deterministic token-set comparison for the points). The exact library call is an implementation detail. The behavior to test is: "ACME CONSULTING" scores as a strong match to customer "Acme Consulting", and as a conflict against an unrelated customer when that other name is clearly present.

## Candidate generation

Comparing every payment to every invoice is rejected. For each unmatched credit:

1. Normalize the narration: uppercase, collapse whitespace.
2. Extract reference tokens. Tokens must match the workspace's invoice number pattern or a explicit form such as `INV-1042`. A bare small integer is not a reference. This avoids treating "UPI 12" as invoice 12.
3. Load invoices whose number is one of those tokens (index lookup).
4. Load up to 10 open invoices in the same currency whose outstanding amount equals the unallocated amount.
5. Load up to 10 customers whose name or confirmed alias is similar to the narration (`similarity > 0.45`), then their open invoices, up to 10.
6. Union these sets and cap at 25 candidates.
7. Score, drop anything below 200 unless it has an exact reference, sort, and keep the top 5 as alternatives.

Complexity per payment is a handful of index lookups plus at most 25 scores, so a batch of P payments is O(P × (log N + K)) with K ≤ 25, plus the cost of the trigram probe. It is not O(P × N) pair scoring and it is not a subset-sum over the receivables book.

Invoice numbers and outstanding amounts need btree indexes. Customer names and aliases need a trigram index. Both are specified in [DATABASE_DESIGN.md](DATABASE_DESIGN.md).

## Strict rule

A suggestion is `ready_to_confirm` only when all of the following hold:

1. Exactly one candidate has an exact invoice-number token.
2. No other open invoice has that number.
3. The unallocated amount equals that invoice's outstanding amount (full settlement of what is still owed).
4. The customer signal is a match or neutral. A conflicting customer blocks the strict rule.
5. The payment date is not more than two days before the issue date.
6. Currencies match.

`ready_to_confirm` means the user may bulk-confirm it. It does not post by itself.

Automatic posting runs only when the workspace setting `auto_confirm_strict` is true **and** the strict rule passes. **The default is false.** Partials, splits, overpayments, ties, and alias-only matches always require a person, even if the setting is turned on.

Why the default is off: a wrong automatic match is a financial record the user may not notice. The first sessions should show the evidence and let the user press confirm. The setting exists for later, once the strict rule has tests.

## Ties

If the top two candidates have equal scores, or both match the amount and neither has a reference or a customer signal, the action is `review`. The response lists both. The interface must not pre-select one.

The MVP does not run a global assignment solver. If two payments both look like the same invoice, both suggestions can appear. Confirmation locks the invoice and posts only what the outstanding balance allows. The second confirmation fails or is recomputed. Suggestions are not reservations.

Phase 8 may add min-cost assignment on the subgraph of competing one-to-one full matches. That step has to be size-capped because the Hungarian method is cubic. It is out of the MVP because the strict rule already refuses to choose when uniqueness fails.

## Partials, splits, overpayments

**Partial.** One strong invoice (exact reference or confirmed alias) and the payment is smaller than outstanding. Proposed amount is the entire unallocated payment. Action is `review`.

**Split.** The narration contains 2 to 5 invoice numbers, each open, same currency.

- If the sum of those outstanding balances equals the payment, propose that vector.
- If the sum is lower, propose paying each in full and leaving the remainder unallocated.
- If the sum is higher, do not search subsets. The action is `review` and the user types the amounts.

The search space is at most 2^5 checks over the extracted references, and only the equality checks above. There is no subset-sum over the open invoice list.

**Overpayment.** Exact reference and the payment is larger than outstanding. Propose allocating the outstanding amount and leaving the rest unallocated. Action is `review`.

**Manual.** The user may allocate any remaining amounts that satisfy [FINANCIAL_INVARIANTS.md](FINANCIAL_INVARIANTS.md), even when the matcher suggested something else. Manual entry still passes through the locked allocation transaction.

## Reversals

Invoice matching runs on credits. A debit whose reference equals a prior credit on the same source account, or whose narration contains a reversal marker and whose amount equals that credit, becomes a reversal suggestion. Confirming it reverses allocations on that credit before posting the compensating cash entry. It is not matched to a sales invoice.

## Examples

All amounts below are INR. Minor units are paise. Demonstration data only.

### 1. Exact match

Payment on 18 Mar 2026, credit ₹15,000.00 (`1500000`), narration `UPI/ACME CONSULTING/INV-1042/UTR99881`.

Invoice `INV-1042`, customer Acme Consulting, issued 1 Mar 2026, due 15 Mar 2026, total and outstanding `1500000`.

| Signal | Result |
| --- | --- |
| Reference | Exact `INV-1042` (400) |
| Amount | Equals outstanding (250) |
| Customer | Strong match to Acme Consulting (about 150) |
| Date | After issue, near due (50) |
| Currency | INR, compatible |

One candidate, strict rule passes, action `ready_to_confirm`. With the default policy the user still confirms. Bulk confirm may include it.

### 2. Ambiguous amount

Payment ₹8,000.00, narration `NEFT CREDIT`, no name and no invoice token.

Open invoices: INV-20 to Helios Studio for ₹8,000, and INV-21 to Northwind Labs for ₹8,000.

Both receive the amount signal only. Scores tie. Action `review`. The explanation says the amount is shared by two invoices and the narration identifies neither. Neither invoice is pre-selected.

### 3. Partial

INV-88 outstanding ₹50,000. Payment ₹20,000, narration `ACME PART PAYMENT INV-88`.

Reference matches, amount is below outstanding, currency matches. Proposed allocation: ₹20,000 to INV-88. Outstanding would become ₹30,000. Action `review` because it is not a full settlement.

### 4. One payment, two invoices

Payment ₹25,000, narration `INV-10 INV-11`.

INV-10 outstanding ₹10,000. INV-11 outstanding ₹15,000. Sum equals the payment. Proposed split: ₹10,000 and ₹15,000. Action `review`. This used the extracted references, not a search across other invoices.

If those two outstanding balances summed to ₹30,000, the matcher would not try other combinations to force a fit.

### 5. Overpayment

INV-7 outstanding ₹10,000. Payment ₹12,000 with reference INV-7.

Propose allocating ₹10,000 and leaving ₹2,000 unallocated on the payment. The invoice does not go negative. Action `review`.

### 6. Same file twice

The second upload has the same workspace, source account, and SHA-256. It is a definitive file duplicate. No transaction rows are inserted. Cash-in does not change. Import history shows the attempt.

### 7. Overlapping statements

January's file and a 25 Jan–28 Feb file both contain UTR `998877` for ₹1,000 on the same source account. The second row is a definitive reference duplicate and is skipped.

A same-day ₹1,000 UPI with an empty reference is only a **possible** duplicate. It is withheld from totals until the user chooses "import as new" or "skip". Two real payments of the same amount are a normal case and must not be collapsed by a unique constraint on amount plus date.

### 8. Reversal

Credit ₹5,000 with UTR `X`, then a debit ₹5,000 narrated `REV UTR X`. The debit is a reversal suggestion against that credit, not an invoice match.

### 9. Wrong currency

An INR payment is not suggested for a USD invoice of the same numeric amount.

## Policy summary

| Situation | Action | Posts automatically |
| --- | --- | --- |
| Unique exact reference, amount equals outstanding, no customer conflict | `ready_to_confirm` | Only if `auto_confirm_strict` is on |
| Partial, split, or overpayment with a clear reference | `review` | No |
| Equal scores or shared amount without a name | `review` | No |
| No candidate clears the floor | `no_match` | No |

## Evaluation plan (later, not yet run)

Synthetic books will include exact matches, misspelled names, missing references, duplicate narrations, partials, combined payments, overpayments, identical amounts, delayed payments, unrelated transactions, wrong currency, and reversals, each with ground-truth allocations.

The comparison set is:

1. Exact reference only
2. Amount plus date window
3. `match-v1` weighted signals
4. Global assignment, once it exists

Measures: precision, recall, F1, false-positive confirmations, share sent to review, runtime, and invariant violations. Precision outranks recall. A synthetic score is not a real-world accuracy claim.

No figures are published until that harness has been executed and the command, dataset hash, and machine are recorded in `BENCHMARKS.md`.
