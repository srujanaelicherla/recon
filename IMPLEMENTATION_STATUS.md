# Implementation status

Last updated: 2026-12-18. Phases 8–12 are implemented. Stop here. Do not start billing, foreign exchange, or more bank formats.

## Phases 8–12 — assignment, benchmarks, assistant, reminders, keys

### What works

- After suggestions are built, payments that are each ready for the same invoice go through a size-capped assignment. A unique higher score stays ready. Equal scores, and any conflict larger than 12, stay in review. Nothing is posted. The stored algorithm name remains `match-v1`.
- `BENCHMARKS.md` records the synthetic run: command, dataset hash, machine, and the four methods. The perfect assignment score is for those six rows only.
- `POST /v1/workspaces/{id}/assistant` answers with outstanding and unallocated minor units, or refuses a question that asks it to confirm, post, delete, or send email. No model is called. See `AI_EVALUATION.md`.
- A file whose name ends in `.pdf`, or whose bytes look like a PDF, returns 422 `pdf_not_imported`.
- Import confirm, allocation, and export write a span name, duration, and workspace id. Narrations and tokens are not in those fields.
- `POST .../invoices/{id}/reminders` inserts an outbox row with status `stored`. No SMTP client is configured.
- An owner creates an API key. The token is returned once and stored as a SHA-256 hash. Later list responses omit it. A `recon_` bearer token can read the overview and receives 403 `api_key_readonly` on allocation.
- A webhook URL on a private address is rejected. `http://10.0.0.1/hook` was 422. Delivery runs only when `DeliverStoredWebhooks` is called. The API does not call it during allocation; the row stays `stored`.
- The portfolio project list at `/Users/srujanaelicherla/srujanaelicherla-portfolio` has a Recon card linking to `https://github.com/srujanaelicherla/recon`. It has no live URL and no accuracy number.
- The outstanding sum over 10,004 issued invoices was a sequential scan at cost 483.10 after `ANALYZE`. No expression index was added.

### Files created

- `internal/matching/assign.go`, `internal/matching/assign_test.go`
- `internal/eval/harness.go`, `internal/eval/harness_test.go`
- `internal/assistant/answer.go`, `internal/assistant/answer_test.go`
- `internal/observability/span.go`
- `internal/apikeys/service.go`, `internal/notify/service.go`
- `internal/api/later.go`
- `migrations/005_later.sql`
- `BENCHMARKS.md`, `AI_EVALUATION.md`

### Files modified

- `internal/matching/service.go`, `internal/api/server.go`, `internal/api/cash.go`, `internal/api/billing.go`, `internal/api/reports.go`, `internal/auth/context.go`
- `apps/api/cmd/api/main.go`
- `internal/integration/acceptance_test.go`, `internal/integration/phase1_test.go` (`schema_migrations` expects 5)
- `apps/web/src/pages/WorkspaceApp.tsx`, `apps/web/src/pages/Invoices.tsx`
- `README.md`, `IMPLEMENTATION_STATUS.md`, `docs/ENGINEERING_JOURNAL.md`, `docs/openapi/openapi.yaml`, `SECURITY.md`
- `srujanaelicherla-portfolio/src/components/Projects.tsx` (outside this repository)

### Decisions

- Ties are not broken by invoice id or insertion order. Both payments wait for a person.
- The assignment result is stored in suggestion evidence. The `algorithm` check constraint still allows only `match-v1`.
- The 10,000-invoice plan did not use `invoices_open_idx`. The cost was low enough that an expression index was not added.
- Reminders and webhooks default to `stored`. Loopback is allowed so a test server can receive a delivery. Other private and link-local addresses are rejected.
- An API key resolves to the user who created it and is then forced read-only, including for an owner.

### Tests actually run

```bash
export PATH="/opt/homebrew/bin:$PATH"
TEST_DATABASE_ADMIN_URL='postgres://srujanaelicherla@localhost:5432/postgres?sslmode=disable' \
  go test -race -count=1 -timeout 180s -v ./internal/integration -run 'TestAcceptance|TestPhase1|TestCash'
go test -count=1 -timeout 30s -v ./internal/eval
```

Both exited 0 on 2026-12-18. `TestAcceptance` logged the sequential-scan plan above. The eval log is copied into `BENCHMARKS.md`.

Frontend, from `apps/web`, exit 0: `npm run typecheck`, `npm run lint`, `npm test` (5 passed), `npm run build`.

### How to run it

Apply `005_later.sql` with the same migrate command as phases 6 and 7, then restart the API. No new paid service, no SMTP host, and no model key.

### Outstanding

- The retention job is not configured.
- CI does not run a dependency scanner.
- No production host is deployed, so the privacy note cannot yet name a processor.
- A reminder stays in the outbox. Nothing sends it.
- Webhook delivery is not started by the worker. A caller has to invoke `DeliverStoredWebhooks`.
- Deletion of financial rows does not remove API keys, webhooks, or outbox rows.

### Suggested commit message

```text
Hold tied matches for review and keep later features from posting.

Score a fixed synthetic set, answer from stored figures, and store reminders and hashed read-only API keys without sending them.
```

Phases 1–7 are already on `main`. Phases 8–12 are not committed.

### What to understand from these phases

- Assignment refuses a tie because two equal payments cannot both be the one payment for an invoice, and picking one would be an arbitrary post.
- A synthetic F1 of 1.000 is the score of six constructed rows after the tie was sent to review. It is not production accuracy.
- An API key cannot post because the request is marked read-only before the allocation handler runs, even though the key belongs to an owner.
- A reminder stays in the outbox because the default path inserts `status = stored` and does not open an SMTP connection.



## Phases 6 and 7 — MVP screens, export, demo books, deletion

Acceptance criteria 1–12 were executed. Export, a labeled demonstration workspace, onboarding that can skip to the overview, and owner deletion of financial rows are in place. Assignment search, benchmarks, an assistant, reminders, API keys, and the portfolio update are not.

### What works

- The overview accepts `from` and `to` as `YYYY-MM-DD` and defaults to the workspace currency. It returns invoiced, outstanding, overdue, cash in, unallocated, cash out, a reconciliation rate in basis points, five aging buckets, and `data_origin`. A different currency is 422.
- `POST /v1/workspaces/{id}/reports/exports` with `{"format":"csv"}` or `xlsx` returns a reconciliation file to any member, including a viewer. Cells whose text starts with `=`, `+`, `-`, or `@` are prefixed with a quote.
- `POST /v1/workspaces/demo` creates a separate workspace named Demonstration books. It contains one issued invoice of 17_700 paise (1.5 × ₹100.00 at 18%) and one matching credit. The API and the shell both say `data_origin: demo` / “Demonstration data”.
- An owner deletes an uploaded file with `DELETE .../imports/{id}/file`. The bytes are cleared and the transactions remain. An accountant receives 403.
- `POST .../data-deletion` asks for the account password, then removes that workspace’s financial rows and keeps the workspace, members, and settings. A wrong password is 401. A non-owner is 403.
- The landing page describes the current product. Creating a workspace can be followed by the overview without an invoice. “Open demonstration books” is on that screen.
- Statements longer than 5,000 rows, and an `.xlsx` that is not a workbook, are rejected.

### Acceptance criteria, as executed

`go test -race -count=1 -timeout 240s ./internal/...` exited 0. `TestAcceptance` checks each item below. `TestPhase1`, `TestCashImportMatchAndAllocate`, `TestExamples`, and `TestSafeCellNeutralizesFormulas` also ran in that command.

1. Another user’s token receives 404 for this workspace’s overview.
2. 1.5 × ₹100.00 at 18% issues at 17_700 paise.
3. The same CSV a second time is 409 and cash-in stays 150_000 paise.
4. A same-day ₹500.00 row with no reference is held as a possible duplicate. Cash-in becomes 151_000, not 201_000.
5. A credit whose narration contains the invoice number and whose amount equals outstanding produces one `ready_to_confirm` suggestion. Evidence includes reference, amount, currency, and customer.
6. Two ₹8,000.00 invoices and a narration `NEFT CREDIT` produce a review suggestion with two candidates and `preselected: false`.
7. Replaying an allocation key returns the same allocation. Two concurrent allocations of the remaining outstanding produce one success.
8. A ₹400.00 allocation leaves ₹600.00 outstanding. A ₹700.00 credit note is rejected.
9. An accountant’s CSV export contains the invoice number and the neutralized formula. A viewer’s confirm is 403. The owner’s file delete nulls `file_body` and leaves the transactions.
10. The March 2026 demo overview is 17_700 for invoiced, outstanding, cash in, and unallocated, with cash out 0 and reconciliation rate 0. April 2026 is 0.
11. The demo workspace payload has `data_origin: demo` and `is_demo: true`. The shell shows “Demonstration data”.
12. The commands in this section were run. Nothing in the table above is a claimed result from a test that was not executed.

### Files created

- `migrations/004_deletion.sql`
- `internal/reports/export.go`, `internal/reports/export_test.go`, `internal/reports/service.go`
- `internal/demo/seed.go`
- `internal/workspaces/purge.go`
- `internal/api/reports.go`
- `internal/integration/acceptance_test.go`

### Files modified

- `internal/allocate/service.go`, `internal/matching/engine.go`, `internal/imports/parse.go`, `internal/auth/service.go`, `internal/billing/invoices.go`, `internal/billing/customers.go`
- `internal/api/server.go`, `internal/api/cash.go`, `apps/api/cmd/api/main.go`
- `internal/integration/phase1_test.go` (`schema_migrations` expects 4)
- `apps/web/src/api.ts`, `apps/web/src/pages/WorkspaceApp.tsx`, `apps/web/src/pages/Imports.tsx`, `apps/web/src/pages/Landing.tsx`, `apps/web/src/pages/PublicInvoice.tsx`
- `README.md`, `IMPLEMENTATION_STATUS.md`, `docs/ENGINEERING_JOURNAL.md`, `docs/openapi/openapi.yaml`, `SECURITY.md`

### Decisions

- Omitting `currency` uses the workspace currency. The documented 422 for a missing currency would break the existing overview screen.
- Demonstration books are created at `POST /v1/workspaces/demo`, which does not need an existing workspace. The path in the route table that nests demo under a workspace id is not served.
- Deletion runs in a `SECURITY DEFINER` function that suspends constraint triggers for that transaction only. The API role still does not have `DELETE` on the financial tables.
- File retention is a stored setting. No job clears expired files yet.
- Phases 8–12 stay unstarted. There is no measured matching accuracy to publish.

### Tests actually run

```bash
export PATH="/opt/homebrew/bin:$PATH"
gofmt -w internal apps
TEST_DATABASE_ADMIN_URL='postgres://srujanaelicherla@localhost:5432/postgres?sslmode=disable' \
  go test -race -count=1 -timeout 240s ./internal/...
```

Exit 0. `internal/integration` ok in 4.785s, including `TestPhase1`, `TestCashImportMatchAndAllocate`, and `TestAcceptance`. `internal/reports` ok in 4.427s.

Frontend, from `apps/web`, exit 0: `npm run typecheck`, `npm run lint`, `npm test` (5 passed), `npm run build`.

### How to run it

```bash
export PATH="/opt/homebrew/bin:$PATH"
DATABASE_MIGRATE_URL='postgres://srujanaelicherla@localhost:5432/recon?sslmode=disable' \
  RECON_APP_PASSWORD='recon-dev-app-password' \
  RECON_WORKER_PASSWORD='recon-dev-worker-password' \
  go run ./apps/api/cmd/migrate
```

Restart the API and worker after `004_deletion.sql`. No new external service. Supabase is still unconfigured. Docker is still down.

### Outstanding

- The retention job is not configured.
- CI does not run a dependency scanner.
- No production host is deployed, so the privacy note cannot yet name a processor.
- The raw public invoice token from Phase 2 is still stored in the idempotency response.
- `auto_confirm_strict` still defaults to off.

### Suggested commit message

```text
Export reconciliation reports and add demonstration books.

Show aging and cash on the overview, reject a repeated statement, and let an owner delete financial rows after confirming the password.
```

Nothing in Phases 1–7 has been committed.

### What to understand from these phases

- The reconciliation rate is allocated credits divided by imported credits, in basis points. It is a ratio of stored rows, not a model score.
- A demonstration workspace is a different workspace. Its rows never enter another workspace’s totals, and the label travels on the payload.
- Export prefixes formula-looking cells because a spreadsheet would otherwise execute them.
- Deleting the uploaded file removes the bytes. Deleting workspace data removes the financial rows and leaves the workspace.
- A viewer can export and cannot confirm.

## Phases 3–5 — Imports, matching, and allocations

CSV and XLSX imports, match-v1 suggestions, and locked allocations are implemented. Export, a demo workspace, and the rest of the Phase 6 acceptance pass are not.

### What works

- A bookkeeping role creates a bank account and uploads a statement of at most 5 MB. The bytes stay in `import_batches.file_body`. Mapping parses CSV or the first sheet of an XLSX into integer paise. Dates accept `YYYY-MM-DD`, `DD/MM/YYYY`, `MM/DD/YYYY`, and `DD-MM-YYYY`. Amounts reject more than two decimal places. The web screen uses Date, Narration, Debit, Credit, Reference, and `DD/MM/YYYY`.
- Confirm enqueues `import_batch`. The worker, connected as `recon_worker`, sets `app.user_id` to the confirming member and posts cash. A credit is debit `bank_clearing` and credit `unapplied_cash`. A debit is debit `outflow` and credit `bank_clearing`. The ledger key is `import-row:{row_id}`.
- The same file hash for the same account is `409 duplicate_file` and inserts no transactions. The same bank reference and the same amount is skipped as a definitive duplicate. The same reference with a different amount stays in review and cannot be imported as new. The same posted date, amount, direction, and normalized narration with no reference is only a possible duplicate and stays out of totals until skip or import-as-new.
- `POST /v1/workspaces/{id}/reconciliation/suggestions/generate` scores open credits. Scores are ranks from 0 to 1000. Strict `ready_to_confirm` requires one exact invoice token, an amount equal to outstanding, no customer conflict, a payment date not more than two days before issue, and no tie. Partials, splits, overpayments, ties, and reversals stay `review`. `auto_confirm_strict` remains off, so a strict suggestion still waits for a person unless that setting is turned on.
- Confirm posts the allocation: debit `unapplied_cash`, credit `accounts_receivable`. The handler claims the idempotency key, locks payment rows in id order, then invoice rows in id order, and refreshes caches from the sum of open allocations. A deferred trigger rejects the commit if a cache disagrees. Reversal appends the opposite journal and marks both allocation rows so neither counts. A bank reversal marks the credit `reversed` and the debit `reversal` and does not post a second cash journal.
- Overview reports invoiced, outstanding, cash in (posted or reversed credits), unallocated (posted credits only), and cash out. The nav links Transactions, Imports, Reconcile, and Reports to those screens.

### Files created

- `migrations/003_cash.sql`
- `internal/imports/parse.go`, `internal/imports/service.go`
- `internal/matching/engine.go`, `internal/matching/engine_test.go`, `internal/matching/service.go`
- `internal/allocate/service.go`
- `internal/api/cash.go`
- `internal/integration/cash_test.go`
- `apps/web/src/pages/Imports.tsx`, `apps/web/src/pages/Reconcile.tsx`, `apps/web/src/pages/Transactions.tsx`

### Files modified

- `internal/api/server.go`, `internal/jobs/store.go`, `apps/api/cmd/api/main.go`, `apps/worker/cmd/worker/main.go`
- `internal/integration/phase1_test.go` (wires the new services; `schema_migrations` expects 3)
- `apps/web/src/api.ts`, `apps/web/src/pages/WorkspaceApp.tsx`
- `go.mod`, `go.sum` (`github.com/xuri/excelize/v2` v2.9.1)
- `README.md`, `IMPLEMENTATION_STATUS.md`, `docs/ENGINEERING_JOURNAL.md`, `docs/openapi/openapi.yaml`, `FINANCIAL_INVARIANTS.md` (status line only)

### Decisions and trade-offs

- Cash is posted when the worker imports a row. Allocation is posted when a person confirms. A suggestion is not a reservation.
- One database transaction covers a batch. The import ledger key still blocks a second post if a retry arrives after a partial commit.
- Suggestion generation runs in the API. The worker only claims `import_batch` and `ping`.
- The account currency is the workspace currency. Example 9 is covered by the pure matcher, not by a mixed-currency database row.
- Confirming a match does not write a customer alias. The alias table and scorer exist. There is no alias API.
- The web mapping is the fixed Indian-bank CSV shape. The API accepts the full mapping document.

### Tests actually run

From the repo root, exit 0:

```bash
export PATH="/opt/homebrew/bin:$PATH"
gofmt -w internal apps
TEST_DATABASE_ADMIN_URL='postgres://srujanaelicherla@localhost:5432/postgres?sslmode=disable' \
  go test -race -count=1 -timeout 240s ./internal/...
```

| Package | Result |
| --- | --- |
| `internal/api` | ok, 1.585s |
| `internal/auth` | ok, 2.080s |
| `internal/integration` | ok, 4.025s (`TestPhase1` and `TestCashImportMatchAndAllocate`, with `-race`) |
| `internal/matching` | ok, 2.301s |
| `internal/money` | ok, 3.756s |
| `internal/platform/config` | ok, 3.303s |
| `internal/workspaces` | ok, 4.280s |

`TestExamples` covers matching examples 1–5, 8, and 9, and checks that `UPI 12` is not an invoice token. `TestCashImportMatchAndAllocate` covers examples 6 and 7: the second identical file returns 409 and cash stays 1_700_000 paise; UTR `998877` is skipped; the empty-reference row stays in review until import-as-new raises cash to 1_800_000. Two goroutines then allocate one invoice; exactly one returns 200; the replay of that key returns the same allocation id; reverse restores `allocated_minor` to 0 and leaves two allocation rows. The test database is created and dropped as `recon_phase1`.

Frontend, from `apps/web`, all exit 0:

- `npm run typecheck`
- `npm run lint`
- `npm test` — Vitest 3.2.7, 5 passed
- `npm run build` — Vite 7.3.8, 96 modules

Browser, signed in as `phase1.browser@example.com` on Studio Books:

- Overview read the report: outstanding ₹127.00, invoiced ₹177.00, cash in ₹0.00.
- Added bank account HDFC, uploaded one ₹127.00 credit narrated with `SB-2026-0001`, and confirmed. Status became `completed` and the row was `imported`.
- Uploading those same bytes again showed “This file was already imported for this account. Cash totals were not changed.”
- Overview then showed cash in ₹127.00 and unallocated ₹127.00. Outstanding stayed ₹127.00.
- Find matches returned one suggestion, action ready to confirm, rank 850, proposed ₹127.00 to `SB-2026-0001`. Confirm posted it.
- Overview then showed outstanding ₹0.00, cash in ₹127.00, unallocated ₹0.00. Transactions listed the credit as posted on 2026-12-17.
- At 390px the sidebar stacks above the transaction list, which is the existing shell layout.

### How to run it

```bash
export PATH="/opt/homebrew/bin:$PATH"
DATABASE_MIGRATE_URL='postgres://srujanaelicherla@localhost:5432/recon?sslmode=disable' \
  RECON_APP_PASSWORD='recon-dev-app-password' \
  RECON_WORKER_PASSWORD='recon-dev-worker-password' \
  go run ./apps/api/cmd/migrate
```

`003_cash.sql` is applied to local database `recon`. API on `:8080` with `AUTH_MODE=hmac`, audience `recon-local`, CORS `http://localhost:5173`. Worker uses `WORKER_DATABASE_URL` for `recon_worker`. Web dev server: `npm run dev` in `apps/web`.

No new external service. Supabase is still unconfigured. Docker is still not accepting connections, so Compose was not run.

### Outstanding risks

- The raw public invoice token is still stored in the idempotency response from Phase 2.
- Statement bytes in `file_body` are readable by members who can record books. Deleting the file nulls the bytes and keeps the posted rows.
- The worker must set `app.user_id` to a real member. A missing membership means the row-level policies hide the batch.
- `auto_confirm_strict` defaults to off. Turning it on posts a strict match without a click.
- A batch is one transaction. A crash before commit rolls the chunk back; the ledger key is what prevents a double post after a commit.
- Replay responses are `jsonb`, so spacing can differ from the first `json.Marshal` body. Clients should compare the document, not the bytes.

### Suggested commit message

Phase 2, still uncommitted:

```text
Add customers, invoice drafts, and receivable journals.

Price lines in integer paise, issue a financial-year number with the receivable, and keep a public invoice link behind a hashed token.
```

Phases 3–5, also uncommitted. Use a second commit if the history should stay separable:

```text
Post imported cash and confirmed allocations.

Reject a repeated statement file, rank match suggestions without reserving cash, and lock payments before invoices so one concurrent allocation wins.
```

Nothing in Phases 1–5 has been committed.

### What to understand from these phases

- A file hash is a definitive duplicate. Amount plus date is not, because two real UPI credits can share both.
- The lock order is the idempotency row, then payments by id, then invoices by id. The opposite order deadlocks when two allocations overlap.
- A suggestion is a proposal. Cash stays unallocated until confirm, and confirm re-reads the remaining amounts under the locks.
- The strict rule is one invoice token, an equal outstanding, no customer conflict, and no tie. A partial or an overpayment always needs a person.
- A reversal appends journals and marks the original. It does not edit the posted lines or post the bank debit a second time.

## Phase 2 — Customers and invoices

Customers, draft invoices, issue, credit notes, and a public invoice link were implemented in this phase. Imports, matching, and allocations are recorded in the section above.

### What works

- Customers belong to one workspace. Outstanding is the SQL sum of issued-invoice outstanding in that customer's currency. Archived customers are hidden from the list.
- A draft has no number. The server prices every line in integer arithmetic: line extension is `round(quantity_micros * unit_amount_minor / 1_000_000)`, line tax is `round(extension * tax_rate_bps / 10_000)`, and the invoice total is the sum of the lines. A client-supplied total is ignored. A line total must be at least 1 minor unit.
- The worked fixture is 1.5 hours (1_500_000 micros) at ₹100.00 (10_000 paise) with GST 18% (1_800 basis points): extension 15_000, tax 2_700, total 17_700. Half a unit rounds away from zero. One paise at 5_000 basis points becomes 1 paise of tax.
- Issuing assigns `{prefix}-{fy}-{seq}` in the same transaction as the receivable journal: debit `accounts_receivable`, credit `invoiced`. The financial year starts in April, so 2026-06-01 is `INV-2026-0001` and 2026-01-15 is `INV-2025-0001`. A rollback does not burn the number.
- Derived state is computed, not stored: draft, unpaid, partially paid, paid, overdue, cancelled. Overdue uses the workspace calendar date. `allocated_minor` stays 0 because payments are not in this phase.
- A credit note posts the reverse receivable journal and increases `credited_minor` only when the credit fits inside the remaining total. Cancelling an issued invoice that already has a credit or allocation is rejected. Cancelling a clean issued invoice reverses the journal. Cancelling a draft posts nothing.
- Issue, cancel, credit, and public-link creation require an `Idempotency-Key`. The same key and same request return the stored response. The same key with a different body is 409. The raw public token is kept only in that stored response so a retry returns the same link. Lookup uses the SHA-256 of the token. Request logs replace the token path with `/v1/public/invoices/:token`.
- Owner, administrator, and accountant can record books. A viewer is 403. A workspace the caller cannot see is 404.
- The React app can create a customer, save a one-line draft, issue it, open the public link, and issue a credit note. The preview uses the same rounding as the server. The page shows the totals the server stored. Transactions, Imports, Reconcile, and Reports stay disabled.

### Files created

- `migrations/002_invoices.sql`
- `internal/money/money.go`, `internal/money/money_test.go`
- `internal/billing/customers.go`, `internal/billing/invoices.go`
- `internal/api/billing.go`
- `apps/web/src/money.ts`, `apps/web/src/money.test.ts`
- `apps/web/src/pages/Customers.tsx`, `apps/web/src/pages/Invoices.tsx`, `apps/web/src/pages/PublicInvoice.tsx`

### Files modified

- `internal/api/server.go`, `internal/platform/httpx/httpx.go`, `apps/api/cmd/api/main.go`
- `internal/workspaces/access.go` (`CanRecordBooks`)
- `internal/integration/phase1_test.go` (invoice subtest; migration count is now 2)
- `apps/web/src/api.ts`, `apps/web/src/App.tsx`, `apps/web/src/pages/WorkspaceApp.tsx`
- `README.md`, `IMPLEMENTATION_STATUS.md`, `docs/ENGINEERING_JOURNAL.md`, `docs/openapi/openapi.yaml`

### Decisions and trade-offs

- The receivable journal is posted on issue, cancel, and credit now, because issuing an invoice creates the receivable. Allocations, imports, and reversals of payments wait for later phases.
- A draft number is NULL. PostgreSQL allows multiple nulls under the unique number constraint, so unpublished drafts do not consume `INV-…` numbers.
- One tax rate per line. CGST and SGST are not split into component rows.
- Invoice currency must match the workspace base currency. A USD workspace can invoice in USD. There is no exchange rate.
- The public link is a capability URL. The hash is what the unauthenticated lookup uses. Creating a new link replaces the previous one.
- The invoice editor saves one line and does not expose draft edits, cancel, or duplicate, even though those API routes exist.

### Tests actually run

From the repo root, exit 0:

```bash
export PATH="/opt/homebrew/bin:$PATH"
gofmt -w internal apps
TEST_DATABASE_ADMIN_URL='postgres://srujanaelicherla@localhost:5432/postgres?sslmode=disable' \
  go test -race -count=1 -timeout 180s ./internal/...
```

| Package | Result |
| --- | --- |
| `internal/api` | ok, 1.631s |
| `internal/auth` | ok, 2.148s |
| `internal/integration` | ok, 4.639s (`TestPhase1`, including the invoice subtest) |
| `internal/money` | ok, 3.304s |
| `internal/platform/config` | ok, 2.846s |
| `internal/workspaces` | ok, 2.410s |

The invoice subtest checks the 17_700 paise fixture, `INV-2026-0001` for 1 June 2026, `INV-2025-0001` and overdue for 15 January 2026, idempotent replay, a reused key returning 409, a cross-workspace read returning 404, a viewer create returning 403, a ₹27.00 credit leaving ₹150.00 outstanding and `partially_paid`, an oversized credit returning 422, cancel-after-credit returning 409, three balanced ledger entries, a public token, and a revoked token returning 404. The test database is created and dropped as `recon_phase1`. `schema_migrations` is expected to contain two rows.

Frontend, from `apps/web`, all exit 0:

- `npm run typecheck`
- `npm run lint`
- `npm test` — Vitest 3.2.7, 5 passed (`money.test.ts` 3, `app.test.tsx` 2)
- `npm run build` — Vite 7.3.8, 93 modules, built in 777ms

Browser, signed in as `phase1.browser@example.com` on workspace Studio Books (invoice prefix already set to `SB`):

- Overview started at "No invoices yet" and kept Transactions, Imports, Reconcile, and Reports disabled.
- Created customer Northwind Studio. Outstanding was ₹0.00.
- Saved a draft for 1.5 × ₹100.00 at 18%. The preview and the stored invoice were both ₹177.00, with subtotal ₹150.00 and tax ₹27.00.
- Issue produced `SB-2026-0001`, state Unpaid, due 2027-01-01, outstanding ₹177.00.
- The public page at `/i/{token}` showed Studio Books, Northwind Studio, that number, and no other workspace data. The API log recorded the path as `/v1/public/invoices/:token`.
- A ₹50.00 credit for "Goodwill adjustment" left ₹127.00 outstanding, state Partially paid. The customer row and the overview both showed ₹127.00.
- At a 390px-wide viewport the navigation stacks above the customer form.

`002_invoices.sql` is applied to local database `recon`. The API was restarted on `:8080` with `auth_mode=hmac`. Vite stayed on `http://localhost:5173`.

### Not verified

- Docker is still not accepting connections at `unix:///Users/srujanaelicherla/.docker/run/docker.sock`. Compose was not run. The SQL ran on PostgreSQL 14.19.
- GitHub Actions has not run.
- The invoice screen does not yet exercise cancel, duplicate, multi-line drafts, or a viewer session in the browser. Those paths are covered by the Go test, except duplicate and multi-line, which are implemented and not separately asserted in the browser.
- Supabase is still unconfigured.

### Outstanding risks

- Phase 1 risks still apply: the development HMAC secret, RLS as a backstop rather than a stolen-password defense, in-process rate limits, and no password-reset email in HMAC mode.
- The raw public token is stored inside `idempotency_keys.response` so a retry can return the same link. A member who can read that table can read the token. The public lookup uses only the hash.
- `allocated_minor` is always 0. Outstanding falls only when a credit note is issued. The overview says payments are not recorded.
- Editing a customer without sending `archived: true` clears `archived_at`. The current form does not archive.
- Credit notes cannot be cancelled in this phase.
- One GST rate is stored per line. A later CGST/SGST split would be a new table, not a reinterpretation of `tax_rate_bps`.

### Suggested commit message

```text
Add customers, invoice drafts, and receivable journals.

Price lines in integer paise, issue a financial-year number with the receivable, and keep a public invoice link behind a hashed token.
```

Nothing in Phase 2 has been committed.

### What to understand from this phase

- 1.5 × ₹100.00 is 15_000 paise before tax because the quantity is stored in micros and the division rounds half away from zero. 18% of that is 2_700, not a float of 0.18.
- The financial year label uses the workspace start month. January 2026 is still FY 2025 when the year starts in April.
- A draft number is null so unpublished invoices do not consume the issued sequence. The counter increments in the same transaction as the number assignment.
- Issuing posts the receivable immediately. A credit note reduces that receivable. A payment allocation is a later journal, and it is not implemented.
- 404 means the invoice is not in a workspace you can see. 403 means you can see the workspace and your role cannot record books.
- The idempotency key stores the response. Replaying it is safe. Reusing it for a different body is a conflict. The public token in that stored response is why a retry does not mint a second link.

## Phase 1 — Foundation

The API, worker, Postgres foundation, and React shell exist. Financial tables (invoices, transactions, imports, ledger) do not.

### What works

- Monorepo: one Go module, `apps/api`, `apps/worker`, `apps/web`, `migrations`, `infrastructure/docker-compose.yml`.
- Versioned migration `migrations/001_foundation.sql`: users, sessions, workspaces, memberships, roles, business settings, audit events, jobs. Row-level security is forced on tenant tables and keyed by `app.user_id` from the verified token.
- HMAC auth for development, test, and CI. `APP_ENV=production` refuses `AUTH_MODE=hmac` and refuses `sslmode=disable`. Supabase mode verifies JWKS (RS256 or ES256), issuer, audience, and expiry. No Supabase project is configured.
- Register, login, refresh, logout, password change, workspace create/list/select, settings update, owner/administrator/accountant/viewer checks. A workspace id from the client is loaded only if the token's user is a member. Missing membership is 404. A role failure inside a visible workspace is 403.
- Postgres job queue: insert, `FOR UPDATE SKIP LOCKED` claim, lease, retry, dead-letter, expired-lease recovery, graceful shutdown. The production worker handles `ping` only.
- React shell: landing, signup, login, onboarding, sidebar, workspace switcher, settings, account, loading/error/empty states. Future nav items are disabled and labelled Soon. The overview does not show invented totals.

### Files created

- `go.mod`, `go.sum`, `Dockerfile`, `Makefile`, `.dockerignore`, `.env.example`
- `.github/workflows/ci.yml`
- `infrastructure/docker-compose.yml`
- `migrations/001_foundation.sql`
- `apps/api/cmd/api/main.go`, `apps/api/cmd/migrate/main.go`, `apps/worker/cmd/worker/main.go`
- `internal/api`, `internal/auth`, `internal/db`, `internal/jobs`, `internal/workspaces`, `internal/platform`, `internal/integration`
- `apps/web` (Vite, React 19, TypeScript, Tailwind 4, Vitest). `node_modules` and `dist` are gitignored.

### Files modified

- `.gitignore` (`.vite/`, `*.tsbuildinfo`)
- `README.md` (status and local run)
- `docs/openapi/openapi.yaml` (one note that Phase 1 implements only the foundation subset)
- `docs/ENGINEERING_JOURNAL.md`
- `IMPLEMENTATION_STATUS.md`

Phase 0 design documents were not rewritten.

### Decisions and trade-offs

- The API connects as `recon_app` (`NOSUPERUSER NOBYPASSRLS`). The worker connects as `recon_worker`. Migrations connect as a superuser and create those roles when both passwords are set.
- Tenant checks use `set_config('app.user_id', ..., true)` inside a transaction. Listing a user's workspaces cannot use a single workspace id in that setting, because the user may belong to several. Policies read the user id.
- Refresh-token lookup is a `SECURITY DEFINER` function because the caller does not know the user id until the hash matches. Passwords are hidden from `recon_app` by column grants.
- HMAC sessions are 15-minute access tokens plus hashed, rotated refresh tokens. This exists so local development and CI do not require a Supabase project. Production boot refuses it.
- Job attempts increment on claim. A handler that is still running at shutdown is finished on a short detached context so the row is not left running until the lease expires.
- Currency is any three-letter code, default INR. Time zone default is `Asia/Kolkata`. There is no foreign exchange. `auto_confirm_strict` defaults to false and does nothing until reconciliation exists.
- Compose publishes Postgres on host port 5433 so it does not collide with a local server on 5432. Redis was not added.

### Tests actually run

Command, from the repo root, exit 0:

```bash
export PATH="/opt/homebrew/bin:$PATH"
gofmt -l .
go vet ./...
TEST_DATABASE_ADMIN_URL='postgres://srujanaelicherla@localhost:5432/postgres?sslmode=disable' \
  go test -race -count=1 -timeout 180s ./...
```

`gofmt -l .` printed nothing. `go vet` exited 0. `go test` results:

| Package | Result |
| --- | --- |
| `internal/api` | ok, 2.120s (`TestHealthAndUnready`) |
| `internal/auth` | ok, 1.596s (expired HMAC, wrong audience, bad signature, `none` algorithm, ES256 JWKS) |
| `internal/integration` | ok, 3.223s (`TestPhase1`: auth, workspace isolation, roles; worker retry and lease recovery) |
| `internal/platform/config` | ok, 3.075s |
| `internal/workspaces` | ok, 3.568s (`TestRoleMatrix`) |

The race detector was on. The integration test creates and drops `recon_phase1`, applies the migration twice, and expects one `schema_migrations` row.

Frontend, from `apps/web`, all exit 0:

- `npm run typecheck`
- `npm run lint`
- `npm test` — Vitest 3.2.7, `src/app.test.tsx`, 2 passed (landing has no fake figures; `/app` without a session shows Sign in)
- `npm run build` — Vite 7.3.8, built in 781ms

Browser, against the API on `:8080` and Vite on `:5173`:

- `POST /v1/auth/register` 201, then the onboarding form showed INR and `Asia/Kolkata`
- `POST /v1/workspaces` 201 for "Studio Books"
- Overview showed `owner · INR · Asia/Kolkata` and "No invoices or payments yet"
- `PATCH /v1/workspaces/...` 200, and the page showed "Saved."
- `POST /v1/auth/logout` 200, then `/app` redirected to `/login`
- Phone-width layout stacks the sidebar above the account form

`GET /health` and `GET /ready` returned `{"status":"ok"}` with `X-Content-Type-Options: nosniff` and a request id.

Migrations were applied to local database `recon`: `schema_migrations` contains `001_foundation.sql`. The API log line was `api listening` with `auth_mode=hmac`. The worker log line was `worker started`.

### Not verified

- `docker info --format '{{.ServerVersion}}'` failed: `Cannot connect to the Docker daemon at unix:///Users/srujanaelicherla/.docker/run/docker.sock`. `open -a Docker` did not start the engine during this session. Compose was not run. The image build and the Postgres 16 service are unproven here. The SQL was executed on PostgreSQL 14.19, which supports the RLS and `SKIP LOCKED` used in this migration.
- GitHub Actions has not run. The workflow file is valid YAML.
- Supabase signup, Google sign-in, and password-reset email were not exercised. There are no credentials to use.
- `npm audit` reports critical issues in Vitest's `tinypool` dependency for Vitest versions through 4.1.10. The production bundle does not include Vitest. Upgrading the test runner was left alone so the passing frontend suite stayed on the versions that were installed.

### Outstanding risks

- The HMAC secret in `.env.example` and Compose is a well-known development value. Production refuses that mode. An empty `APP_ENV` is rejected. An operator who sets `APP_ENV=development` on a public host would still be running the development signer.
- Anyone who can connect as `recon_app` can `SET app.user_id` and pass RLS. RLS stops a missing `WHERE` clause. It does not stop a stolen database password.
- A workspace creator can still read that workspace through the `created_by` branch of the select policy. Removing a member is not implemented.
- Adding a member by email reveals whether that email is registered.
- The auth rate limit is in-process, 20 attempts per minute, keyed by `RemoteAddr`. It does not use `X-Forwarded-For` and does not span multiple API processes.
- An idempotent ping retry writes another audit row.
- HMAC mode has no password-reset email. The login page says so.
- Service-role keys must never be placed in `VITE_` variables. The frontend throws if `VITE_SUPABASE_SERVICE_ROLE_KEY` is set. The API does not read a service-role key.

### Local startup

```bash
cp .env.example .env
cp apps/web/.env.example apps/web/.env
docker compose -f infrastructure/docker-compose.yml up --build
cd apps/web && npm install && npm run dev
```

Without Docker, against a local superuser database:

```bash
export PATH="/opt/homebrew/bin:$PATH"
createdb recon   # once
DATABASE_MIGRATE_URL='postgres://localhost:5432/recon?sslmode=disable' \
  RECON_APP_PASSWORD='recon-dev-app-password' \
  RECON_WORKER_PASSWORD='recon-dev-worker-password' \
  go run ./apps/api/cmd/migrate
```

Then start `go run ./apps/api/cmd/api` and `go run ./apps/worker/cmd/worker` with the variables in `.env.example`, changing port 5433 to 5432 if you are using the local server. This session left those three processes running: API `:8080`, worker, Vite `http://localhost:5173`, database `recon` on port 5432.

### Required external configuration

None for local HMAC mode. For Supabase later, you create the project yourself and set:

- API: `AUTH_MODE=supabase`, `SUPABASE_JWKS_URL` (https in production), `JWT_ISSUER`, `JWT_AUDIENCE=authenticated`
- Frontend: `VITE_SUPABASE_URL`, `VITE_SUPABASE_ANON_KEY`

No credentials were invented.

### Suggested commit message

```text
Add the Recon foundation: auth, workspaces, and a Postgres job worker.

Keep financial tables out of this phase and refuse development HMAC auth in production.
```

Nothing in Phase 1 has been committed.

### What to understand from this phase

- RLS is keyed by the user id inside the verified token. A workspace id in the URL is not authority.
- A user can belong to many workspaces, so the session setting is a user id, not one workspace id.
- HMAC cannot boot in production because a shared development secret would otherwise sign real access tokens.
- Refresh lookup is `SECURITY DEFINER` because the database role cannot see every session row before it knows who the token belongs to.
- `SKIP LOCKED` lets two workers claim different jobs. The lease makes a crashed worker's job claimable again. Attempts increment on claim, so a crash still counts. Handlers must tolerate running twice; the ping route requires an idempotency key.
- 404 means "this id is not in your tenant." 403 means "you can see it, and your role cannot do this."
- A match suggestion is not a reservation. That rule is still design-only. Integer paise is still a design rule. Neither is implemented in this phase.

## Phase 0 — Product and architecture

The notes below are the design phase, kept as written. Application code now exists; see Phase 1.

### Completed in this phase

- Inspected the workspace and the local toolchain.
- Wrote the product requirements and the MVP acceptance criteria.
- Wrote the architecture, database design, API contract, financial invariants, matching specification, threat model, and deployment proposal.
- Recorded the decision records under `docs/adr/`.
- Identified the portfolio site and left it unchanged.

### Files created

- `README.md` (replaced the one-line stub)
- `PRODUCT_REQUIREMENTS.md`
- `ARCHITECTURE.md`
- `DATABASE_DESIGN.md`
- `FINANCIAL_INVARIANTS.md`
- `MATCHING_ENGINE.md`
- `API_REFERENCE.md`
- `SECURITY.md`
- `DEPLOYMENT.md`
- `IMPLEMENTATION_STATUS.md`
- `docs/ENGINEERING_JOURNAL.md`
- `docs/openapi/openapi.yaml`
- `docs/adr/0001` through `docs/adr/0010`
- `.gitignore` (extended)

### Architectural decisions

1. One Go module, two processes, PostgreSQL as the only financial store.
2. Supabase Auth for real signup; the Go API is the only financial data path; RLS is a backstop.
3. Amounts are integer minor units with half-away-from-zero rounding.
4. Definitive duplicates use file hashes and bank references. Amount-plus-date matches are possible duplicates, not silent merges.
5. Allocations lock payment rows, then invoice rows, and append journals that must sum to zero.
6. The matcher is deterministic. Auto-posting of strict matches defaults to off.
7. Overdue and paid are queries. Totals never mix currencies.
8. Jobs are Postgres rows. Redis is out.
9. The first host is a static frontend plus one always-on API/worker machine plus Supabase, and nothing is provisioned yet.

### Rejected alternatives

| Alternative | Why it was set aside |
| --- | --- |
| Microservices, Kafka, Kubernetes | The correctness problem is one database transaction |
| Browser access to financial tables | Two authorization styles, and a service-role key must not ship to the client |
| Unique constraint on amount and date | Collapses two legitimate UPI payments |
| Float money | Paise drift |
| Stored overdue status | Wrong around midnight and after a payment |
| Score threshold that auto-posts | Confirms an arbitrary invoice when two amounts tie |
| Model-confirmed matches | Not replayable, and narrations are untrusted |
| Redis queue | No measurement that Postgres `SKIP LOCKED` is insufficient |
| Subset-sum across open invoices | Unbounded and the wrong default for a human-facing match |

### Tests

No tests were executed. There is no program to test. A document review is not a passing test run.

`docs/openapi/openapi.yaml` was parsed with Ruby's standard library (`YAML.load_file`) on this machine. The parse succeeded. PyYAML is not installed for Python 3.12. The parse proves the file is syntactically valid YAML. It does not prove the API behaves.

### Remaining issues

These were the open items at the end of the design phase. The toolchain and local database notes are updated in the environment table at the bottom of this file. Supabase, the portfolio edit, and the unmeasured documents are still open.

- Go 1.27.5 is now installed at `/opt/homebrew/bin/go`. It was absent when Phase 0 was written.
- The Docker daemon is still not accepting connections, so Compose has not been verified. See Phase 1.
- No Supabase project exists. Real email signup, reset, and Google sign-in wait on that project and on your approval to create it.
- Portfolio canonical repo is believed to be `srujanaelicherla-portfolio` and was not modified. Confirm before Phase 12.
- Section 30 documents that need measured results (`TESTING.md`, `BENCHMARKS.md`, `AI_EVALUATION.md`, runbooks, postmortems) are intentionally absent so they cannot be mistaken for finished work.
- The security checklist in `SECURITY.md` is entirely open.
- Hosting prices were not re-fetched from vendor sites.

### Local verification

```bash
# from the repository root
find . -type f -not -path './.git/*' | sort
ruby -ryaml -e 'YAML.load_file("docs/openapi/openapi.yaml"); puts "openapi yaml ok"'
```

### Suggested commit message

```text
Document Recon phase 0 architecture and financial rules.

Capture the MVP scope, ledger invariants, import idempotency, and matching policy before any application code.
```

This message is a suggestion. Nothing has been committed.

### What to understand in an interview

You should be able to walk a ₹15,000 UPI credit with narration `INV-1042` through tokenize → one candidate → strict rule → locked allocation → two balanced journal entries, and explain why the cash account and the invoiced account are different numbers afterward.

You should be able to explain why a second identical UPI of ₹1,000 with no UTR is held for review, while a second copy of UTR `998877` is skipped.

You should be able to explain the lock order (payments by id, then invoices by id), why the idempotency key makes a retry safe, and why a suggestion is not a reservation.

You should be able to say what is not built: no payments, no AI, no measured accuracy, no production deployment.

### Roadmap after approval

| Phase | Builds | Done when |
| --- | --- | --- |
| 1 Foundation | Go module, Compose Postgres, JWT middleware, workspaces, tenant test | A user token cannot read another workspace, proved by a test that was run |
| 2 Invoices | Customers, drafts, issue, totals, public link, credit note | Rounding fixture matches hand calculation |
| 3 Imports | CSV/XLSX, mapping, preview, duplicates, worker | Importing the sample twice does not change cash-in |
| 4 Matching | `match-v1` suggestions, confirm and reject | The nine examples in `MATCHING_ENGINE.md` have tests |
| 5 Ledger | Locks, idempotency, reversals | Concurrent allocation test passes under the race detector |
| 6 MVP UI | Overview, reconcile, export, demo workspace, browser test | Acceptance criteria 1–12 have an executed check each |
| 7 Launch prep | Landing, onboarding, deletion, security checklist | Checklist updated with what is actually true |
| 8–12 | Assignment solver, benchmarks, AI, reminders, API keys, portfolio | Only after the MVP is real, and only with measured numbers |

Each phase stops for approval. The detailed behavior for phases 1–6 is already constrained by the documents above so later work does not reopen money representation or duplicate detection casually.

## Environment observed on 2026-12-17

| Tool | Result |
| --- | --- |
| Git | `main` tracking `origin/main`. Phase 0 docs were already committed. Phases 1–7 are uncommitted. |
| Go | 1.27.5 at `/opt/homebrew/bin/go` |
| Node | v20.19.5, npm available, pnpm absent |
| Python | 3.12.3 |
| Docker | CLI 28.3.3, Compose v2.39.2. Daemon socket `unix:///Users/srujanaelicherla/.docker/run/docker.sock` was not accepting connections after `open -a Docker`. |
| PostgreSQL | 14.19 local server, used for tests and the browser check. Compose targets 16 and was not started. |
| Portfolio | Present at `~/srujanaelicherla-portfolio`, not modified |
