# Architecture

Status: Phase 0 proposal. No services are running.

Recon is a modular monolith. One Go module owns financial behavior. A React application talks only to the Go API. PostgreSQL is the only source of truth. Background work is a PostgreSQL job queue consumed by a worker process that uses the same domain packages as the API.

```mermaid
flowchart LR
  subgraph browser [Browser]
    Web[React SPA]
  end
  subgraph authn [Identity]
    SupaAuth[Supabase Auth]
  end
  subgraph compute [One always-on host]
    API[Go API]
    Worker[Go worker]
  end
  DB[(PostgreSQL)]
  Storage[Private file storage]
  Mail[Mail capture in development]

  Web -->|sign in| SupaAuth
  Web -->|Bearer JWT, financial API| API
  API --> DB
  API --> Storage
  Worker --> DB
  Worker --> Storage
  Worker --> Mail
```

The browser never queries financial tables and never receives a database service-role credential. Supabase Auth issues the JWT. The API verifies it.

## Processes

| Process | Responsibility |
| --- | --- |
| `apps/web` | Screens, forms, and charts. No business totals computed only in the browser. |
| `apps/api` | Authn verification, authorization, validation, synchronous financial transactions |
| `apps/worker` | Imports, large exports, later reminders and webhooks |
| `apps/ai-service` | Later. Optional. The API stays up if this process is absent. |

API and worker are one codebase and two binaries so a crash in a long import does not take down sign-in, and so the worker can be restarted without serving HTTP.

## Module boundaries

Planned Go module path: `github.com/srujanaelicherla/recon`.

| Package | Owns | May call |
| --- | --- | --- |
| `internal/platform` | Money, IDs, clock, errors, pagination | Nothing domain-specific |
| `internal/auth` | JWT verification, actor on the request | `platform` |
| `internal/workspaces` | Workspace, membership, roles, settings | `platform`, `audit` |
| `internal/customers` | Customers and aliases | `platform`, `workspaces` |
| `internal/invoices` | Invoice lifecycle, numbering, totals, public links | `platform`, `customers`, `ledger` |
| `internal/transactions` | Normalized payments and source accounts | `platform`, `ledger` |
| `internal/imports` | Parsing, mapping, duplicate classification, batch state | `platform`, `transactions` |
| `internal/matching` | Candidate generation, scoring, explanations | Read interfaces for invoices, transactions, aliases |
| `internal/reconciliation` | Confirm, reject, manual allocate, reverse | `matching`, `ledger`, `invoices`, `transactions` |
| `internal/ledger` | Append-only entries and invariant checks | `platform` |
| `internal/reports` | Overview and exports | Read models only |
| `internal/jobs` | Enqueue, lease, retry, dead letter | `platform` |
| `internal/audit` | Append-only audit events | `platform` |
| `internal/observability` | Logs, traces, metrics | `platform` |
| `internal/notifications` | Later reminders | `jobs`, `invoices` |

Rules:

- `ledger` does not import `reconciliation` or `matching`.
- `matching` does not import HTTP, and it does not post allocations.
- Handlers in `apps/api` translate HTTP to a single application call. They do not calculate tax or outstanding balances.
- Workers call the same application services as handlers, with the same idempotency keys.

```mermaid
flowchart TD
  HTTP[API handlers] --> RECON[reconciliation]
  JOBS[worker handlers] --> IMPORTS[imports]
  JOBS --> RECON
  RECON --> MATCH[matching]
  RECON --> LEDGER[ledger]
  IMPORTS --> TX[transactions]
  TX --> LEDGER
  INV[invoices] --> LEDGER
  MATCH --> INV
  MATCH --> TX
```

## Request path

1. Middleware assigns a request id and a deadline.
2. Auth middleware verifies the JWT (`AUTH_MODE=supabase` uses JWKS; `AUTH_MODE=hmac` is local and CI only and is refused when `APP_ENV=production`).
3. Workspace middleware loads membership. Missing membership yields 404 for that workspace's resources.
4. Role middleware rejects mutations the role cannot perform (403).
5. The handler starts a database transaction, sets `app.workspace_id` for row-level security, and calls the domain service.
6. The service commits or rolls back. The response body for a financial write is the committed row, not a guess.

Critical writes require `Idempotency-Key`: issue invoice, confirm import, confirm or create allocation, reverse allocation. The key is unique per workspace. The same key and same request hash return the original result. The same key and a different hash return 409.

## Import pipeline

```mermaid
sequenceDiagram
  participant User
  participant API
  participant Store as File storage
  participant DB
  participant Worker

  User->>API: Upload CSV or XLSX
  API->>API: Size, type, zip-bomb limits
  API->>Store: Save object
  API->>DB: Batch in status uploaded, content hash
  User->>API: Submit mapping and date format
  API->>DB: Preview rows, duplicates, errors
  User->>API: Confirm import
  API->>DB: Enqueue job, status confirmed
  Worker->>DB: Lease job
  Worker->>DB: Insert transactions and cash entries idempotently
  Worker->>DB: Batch completed, counts
```

Original files are private. Downloads use short-lived signed URLs. Default retention of the original object is 30 days, configurable per workspace, and the owner can delete it immediately. Normalized transactions remain after the file is deleted, until workspace data deletion.

Details of fingerprints and retries are in [docs/adr/0005-import-idempotency.md](docs/adr/0005-import-idempotency.md).

## Allocation path

```mermaid
sequenceDiagram
  participant User
  participant API
  participant DB

  User->>API: Confirm suggestion, Idempotency-Key
  API->>DB: Insert idempotency row or return prior response
  API->>DB: Lock payment rows, then invoice rows, in id order
  API->>DB: Recheck outstanding and unallocated amounts
  API->>DB: Insert allocations and balancing ledger lines
  API->>DB: Mark suggestion confirmed
  API-->>User: Committed allocation
```

Suggestions do not reserve money. Two people can open the same suggestion. The database transaction is what decides. The loser receives a conflict error and the suggestion is rebuilt from the new outstanding balance.

Lock order and the subledger are specified in [FINANCIAL_INVARIANTS.md](FINANCIAL_INVARIANTS.md).

## Matching

The matcher is a pure function over a payment plus a bounded candidate set. It returns a score, evidence, conflicts, alternatives, and a recommended action. It never writes.

The MVP ranks candidates per payment. It auto-confirms nothing unless the workspace policy is on and the strict rule in [MATCHING_ENGINE.md](MATCHING_ENGINE.md) passes. The default policy is off. Strict matches are labeled ready for bulk confirm.

A later phase may add a global assignment step on the conflict subgraph. The MVP does not need it, because anything that is not a unique strict match waits for a person.

## Ledger

Issuing an invoice, importing a bank credit or debit, allocating, crediting, and reversing each append a journal entry whose lines sum to zero in one currency. Corrections append compensating entries.

Reports read ledger totals and invoice or transaction caches. A deferred constraint checks that each cache equals the sum of the rows that feed it.

## Jobs

`jobs` rows are the queue. The worker claims with `FOR UPDATE SKIP LOCKED`, sets a lease, and heartbeats during long imports. Handlers are idempotent because a crash after the financial commit and before the job is marked succeeded will cause a second run.

Retries use exponential backoff, capped attempts, then status `dead`. Failed imports stay visible in import history. Restarting the worker must not create a second transaction for a row that already has a cash ledger entry (idempotency key = import row id).

Redis is not part of the MVP. See [docs/adr/0009-postgres-job-queue.md](docs/adr/0009-postgres-job-queue.md).

## Authorization model

Defense in depth, on purpose:

1. The browser cannot select financial tables.
2. Every repository method takes `workspace_id` from the membership check, never from an unchecked body field alone.
3. The application role used by the API is not a superuser and cannot bypass row-level security.
4. Each request transaction runs `SELECT set_config('app.workspace_id', $1, true)` and policies require that setting.
5. Tests cover cross-workspace access at the HTTP layer and with the application role connected directly.

Service-role and migration credentials stay on the operator machine and in the migration job. They are not in the frontend bundle and not in the API's runtime secret set.

## Observability

Structured logs include request id, workspace id, actor id, and operation name. They omit narration text, file contents, tokens, and full tax identifiers.

Metrics (labels are route, status, job kind — never a customer or account id):

- HTTP count and latency histogram
- Import duration, failures, definitive duplicates, possible duplicates
- Match duration and suggestion counts
- Job backlog and dead letters
- Database connectivity

`GET /health` means the process is up. `GET /ready` means the database ping succeeded.

OpenTelemetry traces will wrap import confirm, allocation, and export. Wiring is Phase 10; the domain services will accept a tracer interface from Phase 1 so handlers do not grow a second logging style later.

## Frontend

Vite, React, TypeScript, Tailwind. Accessible components (labels, focus, keyboard, contrast). Visual direction: white and neutral surfaces, a deep teal accent, tabular numbers for money, generous spacing. Charts render API series, including the empty series.

Routes in the MVP:

- Public: landing, how it works, privacy, sign in, sign up, demo entry
- App: overview, transactions, imports, invoices, invoice editor, customers, reconcile, activity, reports, settings, team

Later routes (assistant, API keys, reminder history, audit log UI) are listed in the roadmap and are not stub buttons in the MVP. A screen ships when its actions work.

## Why this shape

The decision records under [docs/adr](docs/adr) record the alternatives that were set aside: microservices, Redis, floating-point money, browser access to Postgres, stored "overdue" status, and letting a model confirm matches.

## What Phase 1 is allowed to build

Only the skeleton that makes this architecture executable: Go module, API and worker processes, React shell, Docker Compose Postgres, migrations for identity and workspace tables, JWT middleware, membership checks, health checks, and a tenant-isolation test. Invoices, imports, and matching stay in later phases.
