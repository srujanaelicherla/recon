# Implementation status

Last updated: 2026-12-17. Phase 1 foundation is implemented. Phase 2 has not started. Stop here until Phase 1 is approved.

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
| Git | `main` tracking `origin/main`. Phase 0 docs were already committed. Phase 1 is uncommitted. |
| Go | 1.27.5 at `/opt/homebrew/bin/go` |
| Node | v20.19.5, npm available, pnpm absent |
| Python | 3.12.3 |
| Docker | CLI 28.3.3, Compose v2.39.2. Daemon socket `unix:///Users/srujanaelicherla/.docker/run/docker.sock` was not accepting connections after `open -a Docker`. |
| PostgreSQL | 14.19 local server, used for tests and the browser check. Compose targets 16 and was not started. |
| Portfolio | Present at `~/srujanaelicherla-portfolio`, not modified |
