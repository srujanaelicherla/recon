# ADR 0001 — Go for the financial core

Date: 2026-12-17. Status: proposed.

## Decision

The API, worker, ledger, import pipeline, and matcher are Go. The web app is TypeScript. Document extraction and the later assistant may be Python.

## Why

The financial core needs explicit transactions, static types, a race detector, and a single binary for the API and the worker. Go fits that, and it is the language this product is meant to demonstrate. Integer money and row locking are easier to review in a small set of Go packages than across an untyped stack.

## Rejected

- A Python API for everything. Faster to start, weaker race detection, and it splits the product away from the Go requirement.
- A Node API sharing types with the frontend. Convenient, and a poor fit for the long-running worker and the race-detector requirement.
- Go for the web UI. The product UI needs a mainstream component ecosystem.

Python stays behind an HTTP boundary so a model client cannot import the ledger.
