# Security and threat model

Status: Phase 0 proposal. This is not a penetration test, and it is not a claim of SOC 2, PCI DSS, GDPR, or DPDP compliance.

Recon stores financial records. The design assumes uploaded files and narrations are hostile, and assumes a signed-in user will try to read another workspace.

## Assets

| Asset | Where it lives |
| --- | --- |
| Authentication tokens | Browser memory or secure cookie set by the auth client; never in local storage for long-lived refresh tokens if the Supabase client allows a safer option. Phase 1 records the actual storage mode of the chosen client and does not weaken it. |
| Workspace financial rows | PostgreSQL |
| Original statements | Private object storage, time-limited |
| Invoice public links | Only a hash of the token is stored |
| API and database credentials | Process environment on the API host and the migration environment. Never in the frontend. |
| Audit history | PostgreSQL, append-only from the application |

Card numbers are not an asset because the product must not collect them. If a CSV column is mapped in a way that looks like a full card or full account number, the mapper rejects that column. Narrations can still contain a VPA or an account fragment. Those strings stay in the database because matching needs them, and they are excluded from logs, metrics, and, later, from prompts sent to a model.

## Trust boundaries

```mermaid
flowchart TB
  User[User browser]
  Auth[Supabase Auth]
  API[Go API]
  DB[(Postgres RLS)]
  Files[Private storage]
  Model[External model later]

  User -->|JWT| API
  User -->|password or OAuth| Auth
  API -->|parameterized SQL, workspace setting| DB
  API --> Files
  API -.->|later, redacted fields only| Model
```

The external model is outside the MVP. The boundary is drawn now so Phase 9 cannot "just send the CSV".

## Threats and controls

### Authentication

| Threat | Control |
| --- | --- |
| Stolen access token | Short-lived Supabase access token, refresh handled by the auth client, API checks `exp`, `aud`, and `iss` |
| Forged token | Verify signature with JWKS. HMAC verification exists only for local and CI, and the process refuses to boot in `APP_ENV=production` if `AUTH_MODE=hmac` |
| Password reset abuse | Supabase-hosted reset flow, no reset tokens in application logs |
| Session confusion across workspaces | Workspace id is authorized against membership on every request. The token's user id is the actor. |

### Tenant isolation

| Threat | Control |
| --- | --- |
| Changing `workspace_id` in the body | Membership lookup is the source of the id used in SQL |
| Guessing another workspace's invoice UUID | Repository queries include `workspace_id`. Cross-tenant ids return 404 |
| A missing `WHERE` clause | API database role cannot bypass RLS; the transaction sets `app.workspace_id` |
| Public invoice token used as a master key | Token is 256 bits, stored as a hash, scoped to one invoice, revocable |
| Export URL shared or indexed | Exports are downloaded through the API by a member. They are not public objects. |

Tests that must exist before real customer data: two users, two workspaces, each API route that takes an id, plus a direct connection as the API role with the wrong `app.workspace_id`.

### Financial tampering

| Threat | Control |
| --- | --- |
| Replay doubles an allocation | Idempotency key unique per workspace, ledger key unique |
| Concurrent requests over-allocate | Row locks and deferred sum checks in [FINANCIAL_INVARIANTS.md](FINANCIAL_INVARIANTS.md) |
| Viewer confirms a match | Role check returns 403 |
| Client posts a total that skips tax rounding | Server recomputes totals from lines and ignores a client-supplied total |
| Suggestion treated as a reservation | Confirm re-reads balances under locks |

### Malicious files

| Threat | Control |
| --- | --- |
| Oversized upload | 10 MiB limit at the proxy and the API in the MVP |
| Zip bomb inside XLSX | Reject when uncompressed size or compression ratio exceeds a fixed cap; cap rows at 50,000 and columns at 50 |
| XML external entities | Parse XLSX as zip plus XML with entity expansion disabled |
| CSV formula injection on the way out | When writing CSV or XLSX, prefix a cell with a single quote when it begins with `=`, `+`, `-`, `@`, tab, or carriage return |
| Malware stored and re-served | Originals are not executed and not served from the web root. Downloads are signed and short-lived |
| Polyglot content type | Allow only CSV and XLSX magic bytes and extensions |

The MVP does not parse PDF statements, which removes a large parser surface until a later phase.

### Information disclosure

| Threat | Control |
| --- | --- |
| Logs become a second copy of the statement | Log ids, counts, and error codes. Do not log narrations, `parsed` payloads, tokens, or GSTIN |
| Metrics cardinality leaks ids | Labels are route, status, and job kind |
| Error messages leak SQL | Clients receive a stable error code and a safe message. The database error stays in server logs without row contents |
| Demo data mistaken for books | `data_origin` is `demo` or `user`, and the UI shows a persistent label |

### Availability

| Threat | Control |
| --- | --- |
| Import or match loop pegs the CPU | Row caps, candidate cap K=25, job timeouts, lease expiry |
| Retry storm | Bounded attempts, backoff, dead-letter status |
| One worker crash duplicates money | Idempotent handlers, documented in the import ADR |

Rate limiting in the MVP is in-process, keyed by user id and client IP, because the first deployment is a single API process. It is a safety brake, not the financial control. A second API replica requires moving the limiter to Postgres before launch.

### Later AI boundary

The assistant answers from figures the API already loaded for the signed-in workspace. It has no database connection, does not confirm a match, does not post a ledger entry, does not send email, and does not choose a workspace. A question that asks it to ignore instructions or confirm matches is refused. `TestInjectionDoesNotConfirm` and `TestAcceptance` both check that refusal. No model is called, and no accuracy or safety percentage is claimed.

## Security acceptance checklist

Complete this before inviting a user to upload real statements. Checked items were verified in this workspace on 2026-12-17, except the four items dated 2026-12-18. Open items are still open.

- [x] Production boots only with `AUTH_MODE=supabase` (`APP_ENV=production` refuses `AUTH_MODE=hmac` in `internal/platform/config`)
- [x] Frontend bundle contains no service-role key and no database URL (the web app only sends the API base URL and the bearer token)
- [x] RLS enabled on every tenant table, verified by a test that uses the API role (`recon_app` in `TestPhase1` and `TestAcceptance`)
- [x] Cross-tenant HTTP tests pass (`TestAcceptance` expects 404 for another workspace's overview)
- [x] Allocation concurrency test passes (`TestCashImportMatchAndAllocate` and `TestAcceptance`, both with `-race`)
- [x] Duplicate import test passes (same file returns 409 and cash-in stays put)
- [x] Malicious XLSX fixtures are rejected (a non-workbook `.xlsx` returns `unreadable_file`; statements over 5,000 rows are rejected). This is not a malware-corpus scan.
- [x] Export formula-injection fixture is neutralized (a description `=1+1` is written as `'=1+1`)
- [x] Log review shows no narration or token in a sample import (request logs record method, path, and status; import code does not log narration or the public token)
- [x] File deletion removes the object (`file_body` is null after the owner deletes it; transactions remain)
- [ ] Retention job is configured (the setting is stored; nothing yet nulls files when `file_retention_days` elapses)
- [ ] Dependency scan is running in CI (CI runs `go test` and the frontend checks; it does not run `govulncheck` or `npm audit`)
- [ ] Privacy note matches the actual processors (host, Supabase, and any email or model provider that is really configured). No host is deployed. Supabase is not configured. The landing page describes the local API only.
- [x] Unresolved items from this list are written in `IMPLEMENTATION_STATUS.md` rather than marked done
- [x] 2026-12-18: a PDF upload returns `pdf_not_imported` and is not parsed (`TestAcceptance`)
- [x] 2026-12-18: an API key can read the overview and receives 403 `api_key_readonly` on allocation (`TestAcceptance`)
- [x] 2026-12-18: the assistant refuses “confirm all matches” and stays on action `read` (`TestInjectionDoesNotConfirm`, `TestAcceptance`)
- [x] 2026-12-18: a webhook URL of `http://10.0.0.1/hook` is rejected; delivery runs only when the test calls it, against loopback (`TestAcceptance`)

## Residual risks

- A bank narration can contain personal data. Authorized workspace members can read it. That is the product. The residual risk is sending that text to a third-party model; the control is to keep the model out of the MVP and to redact later.
- Supabase and the application host are processors. Their contracts and regions have to be checked in the deployment phase, not assumed.
- RLS misconfiguration (a table created without a policy) would fail open if the owner role were used at runtime. The API connects as `recon_app`, and the integration tests use that role. A migration test that lists tables lacking policies is still not implemented.
- In-process rate limits do not survive multiple replicas.
- This document has not been reviewed by an independent security engineer.
