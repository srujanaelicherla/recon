# ADR 0003 — Modular monolith

Date: 2026-12-17. Status: proposed.

## Decision

One Go module. Two deployable processes (API and worker) plus a separate web app. Domain packages under `internal/` with the dependency direction in [ARCHITECTURE.md](../../ARCHITECTURE.md).

## Why

The hard problems are transactional boundaries and tenant isolation, not network partitioning between InvoiceService and PaymentService. A monolith keeps an allocation in one database transaction. Separate packages keep the matcher from posting and the ledger from importing HTTP.

## Rejected

- Microservices per domain. Several network hops inside one financial transaction, distributed locks, and operational cost a beta cannot justify.
- A single process that also parses PDFs and calls a model. A stuck parser should not block sign-in. The worker is the relief valve. The model, later, is a third process because its dependencies and trust boundary differ.
- Flat packages with handlers calling SQL directly. That tends to duplicate the lock order.
