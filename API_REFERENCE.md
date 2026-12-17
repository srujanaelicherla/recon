# API reference

Status: Phase 0 contract. No server implements these routes.

The machine-readable contract is [docs/openapi/openapi.yaml](docs/openapi/openapi.yaml). This file explains the rules and two financial examples. If the two disagree during implementation, fix them together before shipping the route. Do not silently prefer whichever is convenient.

## Conventions

- Base path `/v1` for product routes. `/health` and `/ready` are unversioned.
- JSON requests and responses. File upload is `multipart/form-data`.
- Authentication: `Authorization: Bearer <access_token>`.
- Every response includes `X-Request-Id`. The client may send one; otherwise the server creates one.
- Money fields are integers in minor units plus a `currency` code. Field names end in `_minor`. The API does not accept amount strings such as `"15000.00"` for stored values. The UI formats them.
- Lists use cursor pagination:

```json
{ "data": [], "page": { "next_cursor": null, "has_more": false } }
```

- Errors:

```json
{
  "error": {
    "code": "allocation_exceeds_payment",
    "message": "This allocation is larger than the unallocated payment.",
    "request_id": "req_01h",
    "details": []
  }
}
```

| HTTP | When |
| --- | --- |
| 401 | Missing or invalid token |
| 403 | Member's role cannot perform the action |
| 404 | Unknown id, or the id belongs to another workspace |
| 409 | Idempotency key reused with a different body, or the document state changed |
| 422 | Validation, including ambiguous dates that were not given a format |
| 429 | Rate limit |

Writes that move money or publish an invoice require `Idempotency-Key`.

Roles: owner, administrator, and accountant may mutate financial records. Viewers may read and export. Only an owner may delete a workspace's data or an original statement file. Administrators may invite members. Owners may change roles.

## Worked example: issue an invoice

`POST /v1/workspaces/{workspace_id}/invoices/{invoice_id}/issue`

```http
POST /v1/workspaces/ws_1/invoices/inv_1/issue
Authorization: Bearer eyJ...
Idempotency-Key: issue-inv-1
```

The server loads the draft, recomputes each line with `DivRoundHalfAwayFromZero`, checks the stored totals, locks the invoice counter for the workspace financial year, assigns `INV-2026-0042` if the draft has no number yet, posts the receivable journal, and returns the issued invoice.

A second call with the same key returns the same body and does not post a second journal. A call with the same key and a different invoice id returns 409.

The client-supplied `total_minor` on create is ignored. The response total is the server total.

## Worked example: confirm a match

Payment `txn_15` is the ₹15,000 UPI credit in [MATCHING_ENGINE.md](MATCHING_ENGINE.md). Suggestion `sug_1` proposes allocating `1500000` paise to `INV-1042`.

`POST /v1/workspaces/{workspace_id}/reconciliation/suggestions/{suggestion_id}/confirm`

```json
{
  "allocations": [
    { "invoice_id": "inv_1042", "amount_minor": 1500000 }
  ]
}
```

Inside one transaction the server locks the payment, then the invoice, rejects the call if anything material changed, inserts the allocation and the balancing journal, and marks the suggestion confirmed.

Partial confirmation sends a smaller `amount_minor`. The outstanding balance becomes the difference. Split confirmation sends several invoice rows whose amounts sum to at most the unallocated payment, each within that invoice's outstanding balance.

`POST /v1/workspaces/{workspace_id}/allocations/{allocation_id}/reverse` appends a reversal. It does not remove the original row.

## Route groups

Authenticated, workspace-scoped:

| Method and path | Purpose |
| --- | --- |
| `POST /v1/workspaces` | Create a workspace for the signed-in user, who becomes owner |
| `GET /v1/workspaces` | List workspaces the user belongs to |
| `GET, PATCH /v1/workspaces/{workspace_id}` | Read or update settings |
| `POST /v1/workspaces/{workspace_id}/demo` | Create an isolated demo workspace |
| `POST /v1/workspaces/{workspace_id}/invitations` | Invite a member |
| `GET /v1/workspaces/{workspace_id}/members` | List members |
| `PATCH /v1/workspaces/{workspace_id}/members/{user_id}` | Change role |
| `POST, GET /v1/workspaces/{workspace_id}/customers` | Create and list customers |
| `GET, PATCH /v1/workspaces/{workspace_id}/customers/{customer_id}` | Read and update |
| `POST /v1/workspaces/{workspace_id}/customers/{customer_id}/aliases` | Suggest or confirm an alias |
| `POST, GET /v1/workspaces/{workspace_id}/invoices` | Create draft and list |
| `GET, PATCH /v1/workspaces/{workspace_id}/invoices/{invoice_id}` | Read and update a draft |
| `POST .../invoices/{invoice_id}/issue` | Issue |
| `POST .../invoices/{invoice_id}/cancel` | Cancel if nothing is allocated |
| `POST .../invoices/{invoice_id}/credit-notes` | Issue a credit note |
| `POST .../invoices/{invoice_id}/duplicate` | New draft copied from an invoice |
| `POST .../invoices/import` | CSV invoice import, same preview-then-confirm shape as bank imports |
| `POST, GET /v1/workspaces/{workspace_id}/source-accounts` | Bank or gateway account labels |
| `POST /v1/workspaces/{workspace_id}/imports` | Upload a file |
| `POST .../imports/{import_id}/mapping` | Save explicit mapping and produce a preview |
| `PATCH .../imports/{import_id}/rows/{row_id}` | Correct or reject one preview row |
| `POST .../imports/{import_id}/rows/{row_id}/decision` | `skip` or `import_as_new` for a possible duplicate |
| `POST .../imports/{import_id}/confirm` | Enqueue processing |
| `GET .../imports` and `GET .../imports/{import_id}` | History and status |
| `DELETE .../imports/{import_id}/file` | Delete the original object |
| `GET, POST /v1/workspaces/{workspace_id}/transactions` | List and manual entry |
| `POST .../reconciliation/suggestions:generate` | Run the matcher for unmatched credits |
| `GET .../reconciliation/suggestions` | Queue |
| `POST .../suggestions/{suggestion_id}/confirm` | Allocate |
| `POST .../suggestions/{suggestion_id}/reject` | Reject |
| `POST .../allocations` | Manual allocation |
| `POST .../allocations/{allocation_id}/reverse` | Reverse |
| `GET .../activity` | Ledger activity for a payment or invoice |
| `GET .../reports/overview` | Dashboard figures for one currency |
| `GET .../reports/reconciliation` | Outstanding, unmatched, allocations |
| `POST .../reports/exports` | CSV or XLSX, member only |
| `POST .../data-deletion` | Owner requests workspace data deletion |

Public, no workspace session:

| Method and path | Purpose |
| --- | --- |
| `GET /v1/public/invoices/{token}` | One invoice, if the token is active |
| `GET /health`, `GET /ready` | Process and database |

Generating suggestions is safe to retry. It replaces `open` suggestions for the payments in the batch and leaves `confirmed` history in place.

## Overview response shape

`GET /v1/workspaces/{workspace_id}/reports/overview?currency=INR&from=2026-04-01&to=2026-04-30`

```json
{
  "currency": "INR",
  "from": "2026-04-01",
  "to": "2026-04-30",
  "data_origin": "user",
  "invoiced_minor": 0,
  "cash_in_minor": 0,
  "cash_out_minor": 0,
  "outstanding_minor": 0,
  "overdue_minor": 0,
  "unallocated_minor": 0,
  "reconciliation_rate_bps": 0,
  "aging": [
    { "bucket": "current", "amount_minor": 0 },
    { "bucket": "1_30", "amount_minor": 0 },
    { "bucket": "31_60", "amount_minor": 0 },
    { "bucket": "61_90", "amount_minor": 0 },
    { "bucket": "over_90", "amount_minor": 0 }
  ]
}
```

`reconciliation_rate_bps` is allocated credits divided by imported credits in the range, in basis points, or zero when cash-in is zero. The field is a ratio of recorded rows, not a model score.

Omitting `currency` is a 422. The server will not add INR to USD.

## What this API will not do in the MVP

- Charge a card or call a bank transfer API
- Accept a SQL string
- Expose a public report URL
- Send email
