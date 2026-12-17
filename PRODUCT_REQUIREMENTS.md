# Product requirements

Status: Phase 0 proposal. Nothing in this document is implemented.

## Problem

Freelancers and small businesses in India are paid through UPI, NEFT, IMPS, bank transfer, and payment gateways. Invoices live in spreadsheets, PDFs, or accounting tools. Bank exports live somewhere else. Matching them by hand is slow, and a duplicated statement or a partial payment is easy to mis-count.

Recon answers operational questions:

| Question | Product answer |
| --- | --- |
| Which invoices have been paid? | Issued invoices whose outstanding balance is zero |
| Which customers still owe money? | Open invoices grouped by customer, per currency |
| Which payments are unmatched? | Imported credits with unallocated amount remaining |
| Was a transaction imported twice? | File hash and reference fingerprint, with a separate "possible duplicate" state |
| Was this a partial payment? | Allocation smaller than the invoice total, invoice stays open |
| Did the customer pay more than required? | Allocation stops at the outstanding balance; the remainder stays unallocated |
| Are the records consistent? | Ledger entries balance, and allocation totals stay inside payment and invoice limits |
| What is cash flow? | Sum of imported credits and debits in a date range, per currency |
| What should I send my accountant? | Reconciliation, invoice register, and allocation exports |

Cash received is not profit. Invoiced totals are not cash.

## Users

Primary: freelancers, consultants, small business owners, agencies, early-stage startups, accountants.

They may not know accounting jargon. The interface uses "outstanding", "unmatched payment", and "confirm match", and explains those words in context.

The first release targets Indian businesses: INR, Indian civil dates, and narrations that mention UPI, NEFT, and IMPS. The schema stores an ISO currency and a currency exponent so later currencies do not require a rewrite. The MVP user interface offers INR only.

## Jobs to be done

1. Create an account and a business workspace.
2. Record who a customer is, including the name that appears on a bank narration.
3. Issue an invoice with line items, tax, and a due date, and share a link the customer can open.
4. Import a CSV or XLSX export, correct bad rows, and refuse a second copy of the same file.
5. Review why a payment was suggested for an invoice, then confirm, split, or reject it.
6. See outstanding invoices and export a reconciliation report.
7. Delete an uploaded file and, later, the workspace's data.

## Roles

| Role | Can do |
| --- | --- |
| Owner | Everything, including deleting the workspace |
| Administrator | Financial work and team management, except ownership transfer |
| Accountant | Customers, invoices, imports, reconciliation, reports |
| Viewer | Read financial screens and download reports |

A person who is not a member of a workspace receives the same response as a missing record (HTTP 404) when they ask for that workspace's invoices, payments, imports, or exports.

## Workspace settings

- Business name and logo
- Business type (freelancer, agency, startup, other)
- Base currency (MVP: INR)
- Financial year start month (default April)
- Time zone (used for "today", overdue, and report boundaries)
- Optional GSTIN and optional GST rates on invoice lines
- Invoice prefix and payment instructions
- Notification preferences (stored now, sending is a later phase)
- Auto-confirm policy for strict matches (default off)

GST fields are optional labels and arithmetic. Recon does not file returns and does not claim to be a statutory accounting or tax system. Invoice footers will say so.

## Onboarding

1. Create an account.
2. Create a workspace.
3. Choose a business type.
4. Confirm currency, time zone, financial year, and invoice prefix.
5. Create an invoice or skip.
6. Import a statement or skip.
7. Review suggestions if any exist.
8. Land on the overview.

Every step after the workspace exists can be skipped. A separate action creates a **demo workspace** filled with synthetic records and a visible "Demonstration data" label on every screen and API payload (`data_origin: demo`). Demo records never mix into a real workspace's totals.

## MVP

A real user can:

1. Sign up and sign in.
2. Create a business workspace.
3. Create a customer and an invoice, or import invoices from CSV.
4. Upload a bank CSV or XLSX, map columns explicitly, and preview rows.
5. Correct or reject invalid rows before confirm.
6. See a repeated file or a repeated bank reference skipped as a definitive duplicate.
7. See possible duplicates held back for a decision.
8. Receive suggested payment-to-invoice matches with evidence.
9. Confirm, reject, or manually allocate, including a partial amount and a split across invoices named in the narration.
10. See outstanding invoices and unallocated payments.
11. Export a reconciliation report (CSV and XLSX).
12. Delete an uploaded source file, and request deletion of the workspace's financial records.

### Inside the MVP, but kept small

- Email and password authentication.
- Google sign-in and password reset when a Supabase project is configured.
- Team invites and the four roles.
- One public, revocable invoice link per invoice. The link shows that invoice only.
- Manual transaction entry.
- Credit note as a single amount against one invoice.
- Append-only allocations and a balancing subledger.
- Idempotency keys on confirm-import, issue-invoice, and allocate.
- Demo workspace with synthetic data.
- Audit events for financial mutations.

### Explicitly later

These are real requirements, and they are not part of the first deployable slice:

- AI assistant and PDF bank-statement extraction
- Payment reminder emails and a transactional outbox
- Developer API keys and outbound webhooks
- Global one-to-one assignment (Hungarian / min-cost) beyond the MVP uniqueness rule
- Evaluation harness numbers, load-test numbers, and portfolio integration
- Billing, in-app card payments, and FX conversion
- Dark mode, if it slips the schedule
- Claiming support for every Indian bank format

The core product must be useful with no AI API key and no email provider.

## Invoice lifecycle

Stored states: `draft`, `issued`, `cancelled`.

Derived, not stored:

- **Unpaid:** issued, nothing allocated, no credits, due date still ahead
- **Partially paid:** issued, allocated amount greater than zero and less than the amount still collectible
- **Paid:** issued, outstanding is zero
- **Overdue:** issued, outstanding greater than zero, due date before "today" in the workspace time zone

A credit note reduces what is collectible. Cancelling an invoice is allowed only while nothing has been allocated. After a payment is applied, the user reverses the allocation first or issues a credit note.

## Import experience

1. Upload
2. Validate type and size
3. Detect a known mapping template if the header row matches one the user saved
4. Require an explicit column mapping, date format, and debit/credit convention
5. Parse and normalize
6. Validate amounts and dates
7. Classify definitive duplicates, possible duplicates, and rejected rows
8. Preview
9. Let the user edit or drop bad rows
10. Confirm
11. Process in the background
12. Show imported, skipped, rejected, and review-required counts

Ambiguous dates and ambiguous amount signs stop in the mapping step until the user chooses a format. A template may pre-fill that choice. The user still confirms it the first time that template is applied to a new source account.

## Reconciliation experience

The queue is unmatched credits. Opening one shows the payment, the suggested invoices, the signals that helped, the signals that conflict, and the other candidates. The user can confirm the suggestion, reject it, or enter amounts themselves.

If two invoices are equally plausible, the screen states that and does not pre-select one.

Bulk confirm applies only to suggestions that meet the strict rule in [MATCHING_ENGINE.md](MATCHING_ENGINE.md).

Undo writes a reversal. It does not delete the original allocation.

## Dashboard

All figures come from the database, per currency, for a selected date range:

- Invoiced (issued invoice totals)
- Cash in (imported credits)
- Cash out (imported debits)
- Outstanding receivables
- Overdue outstanding
- Unallocated payments
- Share of imported credits that are fully allocated (reconciliation rate)
- Monthly inflows and outflows
- Receivables aging buckets: current, 1–30, 31–60, 61–90, 90+ days past due
- Recent activity
- Import job status

Empty workspaces get an empty state that points at the invoice and import actions, not sample numbers.

## Non-goals

- Holding funds or initiating bank transfers
- Collecting or storing card credentials
- Statutory GST filing, audit opinions, or tax advice
- A full general ledger for a chartered accountant's statutory books
- Silent merging of two real payments that happen to share an amount and a date
- Inventing a currency conversion so INR and USD can be added together

## MVP acceptance criteria

These are the conditions for calling the first release done. They are not test results.

1. A new user can sign up, create a workspace, and cannot read any other workspace's customers, invoices, transactions, imports, or reports.
2. An issued invoice total equals the sum of its rounded line totals, in minor units, for a fixture set that includes a half-unit tax case.
3. Importing a fixture CSV twice does not change cash-in or the transaction count. The second attempt is recorded as a definitive file duplicate.
4. Two legitimate same-day, same-amount rows without a bank reference are not both dropped. The second file's copies are held as possible duplicates until the user chooses.
5. A narration containing an invoice number and the same amount as that invoice's outstanding balance produces one suggestion whose evidence lists reference, amount, currency, and customer.
6. Two open invoices with the same outstanding amount and a narration with neither a reference nor a name produce a review suggestion that names both invoices and confirms neither.
7. Confirming an allocation twice with the same idempotency key creates one allocation. Two different keys that would over-allocate the same payment: one succeeds, the other is rejected, including when the requests run concurrently.
8. A partial allocation reduces outstanding by that amount only. A later credit plus allocations cannot exceed the invoice total.
9. An accountant can export the reconciliation report. A viewer cannot confirm a match. An owner can delete the uploaded file, after which the original object is gone and the normalized transactions remain until workspace deletion.
10. The overview numbers for a seeded workspace match a hand-computed fixture.
11. The demo workspace is labeled as demonstration data in the API and the interface.
12. No automated test is reported as passing unless it was executed in that phase.

## Success for the beta

A freelancer can finish items 1–12 in the MVP list on their own records in one sitting, and an accountant can export the result without asking for a database dump. Accuracy claims wait until the evaluation harness in a later phase has actually been run, and even then they apply to synthetic data until real records are evaluated with permission.
