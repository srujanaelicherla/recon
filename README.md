# Recon

Recon is a financial record-keeping and reconciliation product for freelancers, small businesses, agencies, and accountants. It records invoices and imported bank transactions, suggests matches, and posts allocations the user confirms.

Recon does not hold customer funds, move money, or collect card numbers.

**Status: Phase 0 (design).** No application code is implemented yet. Phase 1 starts only after this design is approved.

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

Domain logic will live in `internal/` and will not import HTTP handlers or React components. One Go module will cover `apps/api`, `apps/worker`, and `internal/`.
