# Implementation status

Last updated: 2026-12-17. Phase in progress: none. Phase 0 is waiting for approval.

## Phase 0 — Product and architecture

Design documents are written. No application code, migration, or test suite exists. Phase 1 has not started.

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

- Go is not installed.
- The Docker daemon was not running, so Compose could not be verified.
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
| Git | 2.50.1, `main` tracking `origin/main`, one commit |
| Go | Not installed |
| Node | v20.19.5, npm 10.8.2, pnpm absent |
| Python | 3.12.3 |
| Docker | CLI 28.3.3, daemon not running |
| psql | 14.19 client |
| Portfolio | Present at `~/srujanaelicherla-portfolio`, not modified |
