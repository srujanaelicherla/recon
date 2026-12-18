# Recon

Recon is a financial record-keeping and reconciliation product for freelancers, small businesses, agencies, and accountants. It records invoices and imported bank transactions, suggests matches, and posts allocations the user confirms.

Recon does not hold customer funds, move money, or collect card numbers.

**Status: Phases 8–12 are implemented and waiting for approval.** Assignment holds tied payments for review, the synthetic benchmark is recorded in [BENCHMARKS.md](BENCHMARKS.md), and the assistant reads stored figures without calling a model. The design documents below are still the source of truth for money, duplicates, and matching.

## Start here

| Document | What it decides |
| --- | --- |
| [PRODUCT_REQUIREMENTS.md](PRODUCT_REQUIREMENTS.md) | Users, MVP scope, acceptance criteria |
| [ARCHITECTURE.md](ARCHITECTURE.md) | Modules, runtime, deployment shape |
| [DATABASE_DESIGN.md](DATABASE_DESIGN.md) | Tables, keys, isolation |
| [FINANCIAL_INVARIANTS.md](FINANCIAL_INVARIANTS.md) | Money, ledger, concurrency |
| [MATCHING_ENGINE.md](MATCHING_ENGINE.md) | How payments are matched to invoices |
| [API_REFERENCE.md](API_REFERENCE.md) | HTTP conventions and worked examples |
| [docs/openapi/openapi.yaml](docs/openapi/openapi.yaml) | OpenAPI 3.1 contract for the MVP |
| [SECURITY.md](SECURITY.md) | Threat model and residual risks |
| [DEPLOYMENT.md](DEPLOYMENT.md) | Proposed low-cost hosting, not provisioned |
| [IMPLEMENTATION_STATUS.md](IMPLEMENTATION_STATUS.md) | Phase log, gaps, interview notes |
| [docs/adr](docs/adr) | Architecture decision records |
| [docs/ENGINEERING_JOURNAL.md](docs/ENGINEERING_JOURNAL.md) | What was actually observed |

## Product in one paragraph

A business creates a workspace, adds customers and invoices, and imports a bank CSV through an explicit column mapping. Recon fingerprints rows so a repeated or overlapping statement cannot silently inflate totals. A deterministic matcher explains why a payment might belong to an invoice. The user confirms or rejects that suggestion. Confirmation posts an append-only allocation. The dashboard then separates invoiced amounts, cash received, outstanding receivables, and unallocated payments.

## Repository layout (planned)

```
apps/api          HTTP API
apps/web          React, TypeScript, Vite
apps/worker       Background jobs
apps/ai-service   Optional later document and assistant service
internal/*        Domain packages shared by api and worker
migrations        Versioned SQL
infrastructure    Docker Compose
docs              Design, ADRs, runbooks
```

Domain logic lives in `internal/` and does not import HTTP handlers or React components. One Go module covers `apps/api`, `apps/worker`, and `internal/`.

## Run locally

Requires Go 1.27, Node 20, and PostgreSQL. Docker Compose is the intended stack. On this machine the Docker daemon was not accepting connections (`unix:///Users/srujanaelicherla/.docker/run/docker.sock`), so the same binaries were also run against a local PostgreSQL 14 database named `recon`.

```bash
cp .env.example .env
cp apps/web/.env.example apps/web/.env
docker compose -f infrastructure/docker-compose.yml up --build
```

API: `http://localhost:8080`. Postgres from Compose is published on host port **5433**. In another terminal:

```bash
cd apps/web
npm install
npm run dev
```

Frontend: `http://localhost:5173`. Local auth is `AUTH_MODE=hmac`. That mode refuses to boot when `APP_ENV=production`.

Tests:

```bash
export PATH="/opt/homebrew/bin:$PATH"
TEST_DATABASE_ADMIN_URL='postgres://localhost:5432/postgres?sslmode=disable' make test
cd apps/web && npm run lint && npm run typecheck && npm test && npm run build
```

`TEST_DATABASE_ADMIN_URL` must be a superuser URL. The test creates and drops a database named `recon_phase1`.

Supabase is not configured. Leave `SUPABASE_JWKS_URL`, `VITE_SUPABASE_URL`, and `VITE_SUPABASE_ANON_KEY` empty until you create a project. Do not put the service-role key in any `VITE_` variable or in the API process.
