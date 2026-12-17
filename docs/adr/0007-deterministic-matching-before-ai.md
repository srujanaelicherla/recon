# ADR 0007 — Deterministic matching before any model

Date: 2026-12-17. Status: proposed.

## Decision

`match-v1` is a deterministic function: tokenize, index lookup, cap candidates at 25, score with fixed integer weights, and mark `ready_to_confirm` only for the strict full-settlement rule. The default workspace policy does not auto-post even those. A language model is not on this path.

Scores are ranks. The UI must not present them as probabilities.

## Why

A match posts a journal entry. The reason for that entry has to be replayable in a test: given this narration and these invoices, the suggestion is this allocation. A model does not give that property, and it can be steered by text inside a narration. The product still explains matches in plain language because the signals are structured.

Global assignment is deferred. The MVP already refuses to pick a winner when two invoices tie, which is the case assignment algorithms exist to improve. We should measure the greedy suggestions on the synthetic set before adding a cubic solver.

## Rejected

- Embedding similarity as the primary signal. Harder to explain, easy to false-positive on short narrations, and it requires a service the core product must not need.
- Auto-confirm whenever the score exceeds a threshold. A threshold will confirm one of two identical ₹8,000 invoices if the weights drift.
- Asking a model which invoice was paid and posting the answer. Forbidden by the product rules, and unnecessary for the exact-reference case.
