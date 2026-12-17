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
