# Recon

Recon keeps the books for a freelancer or a small business. You issue invoices, import a bank file, and confirm which payment belongs to which invoice. The dashboard then shows what was billed, what came in, what is still outstanding, and what has not been matched.

Recon records money. It does not hold funds, move money, or collect card numbers.

## What you can do

1. Create a workspace and add customers.
2. Issue an invoice. Amounts are stored as integer minor units (paise for INR).
3. Import a bank CSV or XLSX and map the columns yourself.
4. Review match suggestions. A strict match can be confirmed. A tie or a conflict waits for you.
5. Confirm an allocation. That post is append-only.
6. Export a reconciliation report, or ask a question that is answered from the stored figures.

A repeated or overlapping statement is detected and is not counted twice. The assistant reads those stored figures. It does not call a model, and it cannot post, confirm, or delete anything.

## Status

Phases 1–7 are on `main`: accounts, workspaces, invoices, imports, matching, allocations, and reports.

Phases 8–12 are implemented in this working tree and are not committed yet. They add tie handling, a synthetic benchmark, the read-only assistant, stored reminders, and API keys with webhooks. The benchmark is six constructed payments, recorded in [BENCHMARKS.md](BENCHMARKS.md). It is not a measure of real bank statements.

No host is deployed. [DEPLOYMENT.md](DEPLOYMENT.md) is the hosting proposal. Production refuses the local sign-in mode.

## Run it

You need Go 1.27, Node 20, and PostgreSQL. Docker Compose is the usual way to start.

```bash
cp .env.example .env
cp apps/web/.env.example apps/web/.env
docker compose -f infrastructure/docker-compose.yml up --build
```

The API listens on [http://localhost:8080](http://localhost:8080). Compose publishes Postgres on port **5433**.

```bash
cd apps/web
npm install
npm run dev
```

The app is at [http://localhost:5173](http://localhost:5173). Sign-in uses `AUTH_MODE=hmac`, which is for development, tests, and CI. The API will not boot with that mode when `APP_ENV=production`.

Without Docker, create a local database named `recon` and point the URLs in `.env.example` at port 5432. Apply migrations with `go run ./apps/api/cmd/migrate`, then start `go run ./apps/api/cmd/api` and `go run ./apps/worker/cmd/worker`.

### Tests

```bash
make test
make web
```

`make test` needs a superuser URL in `TEST_DATABASE_ADMIN_URL`. It creates and drops a database named `recon_phase1`. The default is `postgres://localhost:5432/postgres?sslmode=disable`.

## Sign-in

Local development signs people in with the API itself. Password reset and Google sign-in need a Supabase project, which is not configured.

Leave `SUPABASE_JWKS_URL`, `VITE_SUPABASE_URL`, and `VITE_SUPABASE_ANON_KEY` empty until that project exists. Do not put a Supabase service-role key in a `VITE_` variable or in the API process.

## Repository

```
apps/api          HTTP API
apps/web          React, TypeScript, Vite
apps/worker       Background jobs
internal/         Domain packages shared by the API and the worker
migrations/       Versioned SQL
infrastructure/   Docker Compose
docs/             Decisions, journal, OpenAPI
```

Domain code lives in `internal/` and does not import HTTP handlers or React. One Go module covers `apps/api`, `apps/worker`, and `internal/`.

## Read next

**Product and money**

| | |
| --- | --- |
| [PRODUCT_REQUIREMENTS.md](PRODUCT_REQUIREMENTS.md) | Who it is for, and what the first version includes |
| [FINANCIAL_INVARIANTS.md](FINANCIAL_INVARIANTS.md) | Integer money, the ledger, and concurrency |
| [MATCHING_ENGINE.md](MATCHING_ENGINE.md) | How a payment is suggested for an invoice |
| [DATABASE_DESIGN.md](DATABASE_DESIGN.md) | Tables, keys, and tenant isolation |

**Build and operate**

| | |
| --- | --- |
| [ARCHITECTURE.md](ARCHITECTURE.md) | Modules and how the processes fit together |
| [API_REFERENCE.md](API_REFERENCE.md) | HTTP conventions and examples |
| [docs/openapi/openapi.yaml](docs/openapi/openapi.yaml) | OpenAPI contract |
| [SECURITY.md](SECURITY.md) | Threat model and what is still open |
| [DEPLOYMENT.md](DEPLOYMENT.md) | Proposed hosting. Nothing is provisioned |
| [IMPLEMENTATION_STATUS.md](IMPLEMENTATION_STATUS.md) | Phase log and known gaps |
| [docs/adr](docs/adr) | Architecture decisions |
| [docs/ENGINEERING_JOURNAL.md](docs/ENGINEERING_JOURNAL.md) | What was actually run and observed |
