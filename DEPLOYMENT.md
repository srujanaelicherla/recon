# Deployment

Status: proposed. Nothing has been provisioned. No paid plan should be started without explicit approval. Prices below are not quotes; they have to be rechecked on the vendor sites during the launch phase because they change.

## Local development

Docker Compose will run:

- PostgreSQL 16
- The API
- The worker
- The web dev server (or the host runs Vite)
- Mailpit for captured email, so later reminder work cannot email a real customer by accident

`AUTH_MODE=hmac` signs development and CI tokens with a local secret. The same middleware verifies them. `APP_ENV=production` must refuse to start in that mode.

A Supabase project is required for real email-and-password signup, password reset, and Google sign-in. Creating that project is an account action and waits for approval. Until it exists, local sign-in is the development issuer, clearly labeled, and the acceptance tests use that issuer.

The Docker daemon on this machine was not running during the Phase 0 inspection (17 Dec 2026). Go was not on `PATH`. Both are Phase 1 prerequisites, not reasons to pick a different database.

## Beta hosting

| Piece | Proposed host | Why |
| --- | --- | --- |
| React app | Vercel or an equivalent static host | The SPA has no long-running work |
| Postgres, Auth, private files | Supabase free tier, after approval | Meets the stack choice and avoids running an auth service ourselves |
| API and worker | One small always-on container or VM | The worker has to stay up. Serverless request hosting will not run imports reliably |

The API and the worker run as two processes on that one machine, from the same image, with different commands. One machine is enough for a beta and keeps the in-process rate limiter meaningful.

Do not put the worker on the static host. Do not put the service-role key in Vercel.

### Free-tier limits to design around

Supabase's free project can pause after a period of inactivity, and it has a small database and storage allowance. A paused database means the product is down. For a personal beta that is an acceptable documented risk. It is not acceptable once a stranger depends on it. Moving to a paid database is a separate decision.

Original statement files count against storage. The 30-day retention default exists partly for that reason.

### Secrets

| Secret | Where |
| --- | --- |
| Supabase URL and anon key | Frontend environment |
| Supabase JWKS URL, JWT audience, issuer | API environment |
| Database URL for the API role | API and worker environment |
| Migration URL for the owner role | Migration job only |
| Service role key | Not used by the API or the web app in this design |
| `HMAC_SECRET` | Local and CI only |

`.env.example` will list the names and no values. `.env` stays gitignored.

## Environments

| Name | Database | Auth mode |
| --- | --- | --- |
| Development | Compose Postgres | HMAC, or Supabase if configured |
| CI | Ephemeral Postgres | HMAC |
| Beta | Supabase | Supabase JWKS only |

Schema changes are versioned SQL migrations applied in order. A migration that cannot roll forward safely gets a new reversing migration rather than an edited applied file. Destructive changes (dropping a money column) are two-step: add the new shape, backfill, switch reads, then drop in a later migration after a backup.

## What was rejected for the first hosting setup

- Kubernetes
- A separate Redis host
- More than one API replica
- Running background jobs as short serverless functions
- Starting a paid computer before the MVP works locally
