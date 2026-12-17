# ADR 0008 — Supabase Auth, Go API as the data path

Date: 2026-12-17. Status: proposed.

## Decision

Supabase Auth handles email and password, password reset, and Google OAuth when a project is configured. The React app uses the anon key only for those auth calls. Every financial read and write goes to the Go API with the access token.

The API verifies JWKS signatures, issuer, audience, and expiry. It loads `workspace_members` to authorize. It connects as a database role that cannot bypass row-level security, and it sets `app.workspace_id` per transaction.

Local development and CI may use `AUTH_MODE=hmac`. The process must refuse that mode when `APP_ENV=production`.

The service-role key is not part of the API or the web configuration.

## Why

Building password storage, reset email, and OAuth is a second product. Supabase already does those things and issues a JWT the API can verify without trusting the browser. Keeping queries in Go means there is one lock-order implementation and one idempotency implementation.

RLS is the backstop for a missed predicate, not the place where invoice totals are computed.

## Rejected

- Go-only passwords in the MVP, Supabase added at launch. Two auth systems to migrate, and a high chance the migration slips.
- Browser queries with RLS as the only API. Financial invariants would live in scattered policies and client code.
- Sharing the service-role key with the API "for convenience". That key bypasses RLS, so a single missing filter becomes a cross-tenant read.
