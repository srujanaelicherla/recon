# Engineering journal

Observations from this workspace only. No product bugs yet, because no product code exists.

## 2026-12-17 — Workspace inspection

- Repository `/Users/srujanaelicherla/recon` contains `README.md`, `LICENSE`, and `.gitignore`, plus a Git history of one commit (`023f848`, "Initial commit") on `main`, tracking `origin` at `https://github.com/srujanaelicherla/recon.git`.
- License copyright name: Srujana Elicherla. MIT.
- Go was not on `PATH`. `go version` returned not found. No binary was present at `/usr/local/go/bin/go`, `/opt/homebrew/bin/go`, or `$HOME/go/bin/go`.
- Node `v20.19.5` and npm `10.8.2` were available through nvm. pnpm was not installed.
- Python `3.12.3` was available.
- Docker CLI `28.3.3` and Compose `v2.39.2` were installed. `docker info` failed: the daemon socket at `unix:///Users/srujanaelicherla/.docker/run/docker.sock` was not reachable.
- `psql` client was PostgreSQL 14.19 (Homebrew). The design targets server 16 in Docker, which does not require the client to be 16.
- Disk had ample free space (about 264 GiB).
- Portfolio repositories exist and were not modified. The one that matches a maintained personal site is `/Users/srujanaelicherla/srujanaelicherla-portfolio`: React 19, Vite 7, Tailwind 4, React Router 7, routes `/` and `/life`. The projects section lists Ember Study Rooms and Log Monitoring and Alerting. Navigation is About, Experience, Projects, Skills, Life, Contact. Visual treatment is a dark glass site, which is different from Recon's planned white and teal product UI. Other directories (`srujana-portfolio`, `Desktop/Portfolio`) were not treated as the site to update. Phase 12 has to confirm the canonical repo before any edit.

## Design choices recorded the same day

See `docs/adr`. The choices that will be most expensive to reverse are integer money, the duplicate-fingerprint rules, row-lock allocation, and keeping the browser off the financial tables.

## 2026-12-17 — Phase 1 foundation

- Go 1.27.5 is installed at `/opt/homebrew/bin/go`. `gofmt -l .` printed nothing. `go vet ./...` and `go test -race -count=1 -timeout 180s ./...` exited 0 against local PostgreSQL 14, using `TEST_DATABASE_ADMIN_URL=postgres://srujanaelicherla@localhost:5432/postgres?sslmode=disable`. Packages: `internal/api`, `internal/auth`, `internal/integration` (`TestPhase1` with both subtests), `internal/platform/config`, `internal/workspaces`.
- `psql` to the local socket needs to run outside the sandbox. Peer auth as `srujanaelicherla` works. The migrate command created `recon_app` and `recon_worker` and applied `001_foundation.sql` to a database named `recon`.
- Frontend: `npm run typecheck`, `npm run lint`, `npm test` (2 tests), and `npm run build` all exited 0 in `apps/web`. Vitest 3.2.7 is a devDependency. `npm audit` reports critical advisories in `tinypool` / `vitest` below 4.1.11. Those packages are not in the production bundle.
- Browser check against the running API: signup for `phase1.browser@example.com` returned 201, workspace create returned 201, settings PATCH returned 200, logout returned 200, and `/app` then redirected to `/login`. Defaults shown were owner, INR, Asia/Kolkata, financial year month 4, and automatic match posting off.
- `docker info --format '{{.ServerVersion}}'` failed: `Cannot connect to the Docker daemon at unix:///Users/srujanaelicherla/.docker/run/docker.sock`. `open -a Docker` did not bring the engine up during this session. Compose was not executed.
- No `.env` file was created. No Supabase project was created. No cloud resource was provisioned. Phase 0 documents were kept.

## 2026-12-17 — Phase 2 invoices

- `go test -race -count=1 -timeout 180s ./internal/...` exited 0 after `migrations/002_invoices.sql`. The invoice subtest checked 1.5 × ₹100.00 at 18% = 17_700 paise, financial-year numbers `INV-2026-0001` and `INV-2025-0001`, a 409 on a reused idempotency key, a 404 across workspaces, a 403 for a viewer, a credit that leaves the invoice partially paid, and three ledger entries that each sum to zero.
- The first invoice list query failed with `conn busy` because line queries ran while the invoice rows were still open on the same transaction. Closing the rows before loading lines fixed it.
- A due date of 2026-06-30 was already overdue on 2026-12-17, so the fixture due date for the unpaid case is 2099-06-30.
- Browser, on the existing Studio Books workspace: Northwind Studio, a draft whose stored total was ₹177.00, issue number `SB-2026-0001` (the prefix had been changed earlier), a public page, and a ₹50.00 credit that left ₹127.00 on the invoice, the customer, and the overview. The public request was logged as `/v1/public/invoices/:token`.
- `002_invoices.sql` is now in local database `recon`. The API on `:8080` was restarted so it serves the new routes. Docker is still down. Compose was not run.

## 2026-12-17 — Phases 3–5 cash, matching, allocations

- `go test -race -count=1 -timeout 240s ./internal/...` exited 0, including `TestCashImportMatchAndAllocate`. Two goroutines allocated the same outstanding; one succeeded, the replay returned the same allocation, and reversing it restored the cache. Every ledger entry in that test summed to zero. Importing the same CSV twice left cash-in unchanged. A repeated UTR was skipped; a same-day row with no reference stayed out of the total until import-as-new.
- `import_rows.errors` must be a JSON array. A nil Go slice marshals to `null` and failed the check, so empty errors are stored as `[]`.
- `import_as_new` has to skip the possible-duplicate recheck. Reclassifying the row put it back into needs-review and the cash total never moved.
- `recon_app` needs `UPDATE` on `idempotency_keys`. The finish step writes the stored response, and the first concurrent allocation returned permission denied.
- Postgres `jsonb` text adds spaces, so a replay is the same document without being byte-identical to `json.Marshal`.
- Browser, still on Studio Books: overview read the report (`₹127.00` outstanding, then cash in `₹127.00` after one HDFC credit). Uploading the same statement again showed “This file was already imported for this account.” Find matches produced a rank-850 suggestion for `SB-2026-0001`. Confirm posted the allocation. Outstanding and unallocated both became `₹0.00`. Cash in stayed `₹127.00`. The transaction list showed the credit as posted.
- `003_cash.sql` is applied to local database `recon`. The API and worker were restarted. Docker is still down. Nothing was committed.

## 2026-12-17 — Phases 6 and 7

- `go test -race -count=1 -timeout 240s ./internal/...` exited 0 after `migrations/004_deletion.sql`. `TestAcceptance` covered the twelve MVP checks: cross-workspace 404, the 17_700 paise invoice, a repeated file, a possible duplicate held out of cash, suggestion evidence, a tied review, one winning concurrent allocation, a rejected oversized credit, accountant export with a neutralized `=1+1`, viewer confirm 403, owner file deletion, and the demonstration overview.
- Deleting allocations and invoices in one transaction trips the deferred balance triggers if the invoice row is already gone when the trigger runs. The deletion function sets `session_replication_role` to `replica` for that transaction only, as the migration owner, and restores it on commit.
- The overview query defaults to the workspace currency when the query parameter is omitted, so the existing screen keeps working.
- Frontend typecheck, lint, 5 Vitest tests, and the production build exited 0.
- Security checklist: retention has no job, CI has no dependency scan, and no host or Supabase project is configured. Those three stay open.

## 2026-12-18 — Phases 8–12

- `go test -count=1 -timeout 30s -v ./internal/eval` exited 0. On six synthetic payments, match-v1 confirmed two equal-score payments for one invoice (precision 0.333, two false positives). Assignment sent both to review (precision 1.000, zero false positives, review share 0.667). Hash `d546bf847e6c5330c068d18c38088d168566838fc34457acd98c090380204eab`. Machine: Apple M3 Pro, Darwin arm64, Go 1.27.5. Elapsed times were 7.917µs to 57.75µs. Those numbers are in `BENCHMARKS.md` and are not a real-world claim.
- `TestAcceptance` inserted 10,000 issued invoices, analyzed the table, and explained the outstanding sum. PostgreSQL 14.19 chose a sequential scan, cost 483.10, 10,004 rows. `invoices_open_idx` was not used. No expression index was added.
- The same acceptance run checked PDF rejection, an assistant refusal, an API key that can read and cannot allocate, a reminder left at `stored`, rejection of `http://10.0.0.1/hook`, and a loopback webhook that stayed `stored` until `DeliverStoredWebhooks` was called. `go test -race -count=1 -timeout 180s -v ./internal/integration -run 'TestAcceptance|TestPhase1|TestCash'` exited 0.
- Frontend typecheck, lint, 5 Vitest tests, and the production build exited 0. The bundle hash changed to `index-C_CdS73b.js`.
- The portfolio file `src/components/Projects.tsx` gained a Recon card with the GitHub URL and no live link. The portfolio dev server was not started.
- `005_later.sql` was applied to local database `recon` at 2026-12-18 09:55. The previous API was stopped and replaced. The new process is listening on `:8080` with `auth_mode=hmac`.
- Browser, on Demonstration books: the overview question returned “Outstanding receivables are 17700 INR minor units” and the same figure for unallocated payments. Business settings created an API key named Browser check; the token was shown once and the list kept the prefix `recon_c2cb42`. INV-2025-0001 stored a reminder and the page said no email was sent. The deletion form was not submitted. Studio Books was not changed.
