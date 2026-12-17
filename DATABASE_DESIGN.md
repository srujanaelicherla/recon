# Database design

Status: Phase 0 proposal. These tables are the contract for `migrations/` in later phases. No migration has been written.

PostgreSQL 16 is the target server. The local client on this machine is `psql` 14, which is fine as a client. The API role is `NOSUPERUSER` and `NOBYPASSRLS`.

Every tenant table has `workspace_id`. Row-level security policies allow a row only when `workspace_id::text = current_setting('app.workspace_id', true)`. The API sets that configuration at the start of each transaction with `set_config(..., true)` so it ends at commit. Migrations run as the owner role and do not use the API role.

Primary keys are UUIDs generated in the application (UUIDv7 when the Go version in Phase 1 provides it, otherwise UUIDv4). Timestamps are `timestamptz`. Invoice and transaction dates are `date` (civil dates in the workspace).

## Identity and workspaces

```text
users
  id                 uuid pk          -- same as the Supabase auth user id
  email              text not null
  display_name       text not null
  created_at         timestamptz not null

workspaces
  id                 uuid pk
  name               text not null
  business_type      text not null
  base_currency      char(3) not null default 'INR'
  timezone           text not null
  fy_start_month     int not null check (fy_start_month between 1 and 12)
  gstin              text null
  logo_storage_key   text null
  invoice_prefix     text not null
  payment_instructions text not null default ''
  auto_confirm_strict boolean not null default false
  file_retention_days int not null default 30
  is_demo            boolean not null default false
  data_origin        text not null check (data_origin in ('user', 'demo'))
  created_by         uuid not null
  created_at         timestamptz not null

workspace_members
  workspace_id       uuid not null references workspaces
  user_id            uuid not null references users
  role               text not null check (role in ('owner','administrator','accountant','viewer'))
  created_at         timestamptz not null
  primary key (workspace_id, user_id)

workspace_invitations
  id                 uuid pk
  workspace_id       uuid not null
  email              text not null
  role               text not null
  token_hash         bytea not null
  expires_at         timestamptz not null
  accepted_at        timestamptz null
  unique (workspace_id, email) where accepted_at is null
```

`gstin` is optional. Logs store the workspace id, not the GSTIN. The value is returned only to members who can open settings.

## Customers

```text
customers
  id, workspace_id, display_name, email, billing_address jsonb,
  tax_id, payment_terms_days, currency char(3),
  created_at, archived_at

customer_aliases
  id, workspace_id, customer_id,
  alias_normalized text not null,
  status text not null check (status in ('suggested','confirmed')),
  unique (workspace_id, alias_normalized)
```

An alias affects matching only when `status = confirmed`. Confirming a match may insert a `suggested` alias. It does not confirm itself.

Trigram index on `customers.display_name` and `customer_aliases.alias_normalized`.

## Invoices

```text
invoice_counters
  workspace_id, fy_label, last_value
  primary key (workspace_id, fy_label)

invoices
  id, workspace_id, customer_id,
  number text not null,
  status text not null check (status in ('draft','issued','cancelled')),
  currency char(3) not null,
  issue_date date, due_date date,
  subtotal_minor bigint not null,
  discount_minor bigint not null,
  tax_minor bigint not null,
  total_minor bigint not null,
  allocated_minor bigint not null default 0,
  credited_minor bigint not null default 0,
  payment_instructions text,
  issued_at, cancelled_at, created_at,
  unique (workspace_id, number)
  check (total_minor >= 0)
  check (allocated_minor >= 0 and credited_minor >= 0)
  check (allocated_minor + credited_minor <= total_minor)

invoice_lines
  id, workspace_id, invoice_id, position,
  description,
  quantity_micros bigint not null check (quantity_micros > 0),
  unit_amount_minor bigint not null,
  discount_minor bigint not null default 0,
  tax_rate_bps int not null default 0,
  tax_minor bigint not null,
  line_total_minor bigint not null

invoice_tax_components
  id, workspace_id, line_id,
  component text check (component in ('cgst','sgst','igst','other')),
  rate_bps int not null,
  amount_minor bigint not null

invoice_public_tokens
  invoice_id pk, workspace_id,
  token_hash bytea not null unique,
  revoked_at timestamptz null

credit_notes
  id, workspace_id, invoice_id, number,
  amount_minor bigint not null check (amount_minor > 0),
  currency char(3) not null,
  reason text not null,
  status text check (status in ('issued','cancelled')),
  issued_at
```

Outstanding is `total_minor - allocated_minor - credited_minor`. Overdue is this value being positive while `due_date` is before the workspace's current date. It is not a column.

Index: `(workspace_id, status, due_date)` and `(workspace_id, currency, total_minor)` for open invoices. A partial index on open issued invoices supports the amount lookup:

```text
(workspace_id, currency, (total_minor - allocated_minor - credited_minor))
  where status = 'issued'
```

The expression index is optional if the query computes outstanding in SQL and the planner prefers the status index at MVP volumes. Phase 8 will check the plan on the 10,000-invoice fixture before adding it.

## Imports and transactions

```text
source_accounts
  id, workspace_id, display_name,
  kind text check (kind in ('bank','gateway','cash','manual')),
  currency char(3) not null,
  masked_hint text null,          -- last 4 characters only, if the user supplied them
  created_at

import_mapping_templates
  id, workspace_id, name,
  date_format text not null,      -- explicit, e.g. DD/MM/YYYY
  amount_mode text not null,      -- split_columns | signed_amount | indicator
  sign_convention text null,      -- negative_is_debit | negative_is_credit
  column_map jsonb not null,
  created_at

import_batches
  id, workspace_id, source_account_id, created_by,
  status text check (status in
    ('uploaded','mapped','previewed','confirmed','processing','completed','failed','cancelled')),
  original_filename text not null,
  content_sha256 bytea not null,
  byte_size bigint not null,
  storage_key text null,
  retain_until timestamptz null,
  mapping_template_id uuid null,
  mapping jsonb null,
  counts jsonb not null default '{}',
  last_committed_row int not null default 0,
  created_at, confirmed_at, completed_at

import_rows
  id, workspace_id, batch_id, row_number,
  fingerprint bytea null,
  external_reference text null,
  duplicate_class text check (duplicate_class in ('none','definitive','possible')),
  status text check (status in
    ('pending','valid','invalid','imported','skipped','needs_review','rejected')),
  parsed jsonb not null,
  errors jsonb not null default '[]',
  transaction_id uuid null,
  unique (batch_id, row_number)

transactions
  id, workspace_id, source_account_id,
  import_batch_id null, import_row_id null,
  posted_on date not null,
  value_on date null,
  description text not null,
  reference text null,
  direction text check (direction in ('credit','debit')),
  amount_minor bigint not null check (amount_minor > 0),
  currency char(3) not null,
  allocated_minor bigint not null default 0,
  channel text not null default 'unknown',
  counterparty_label text null,
  status text not null,
  created_at
  check (allocated_minor >= 0 and allocated_minor <= amount_minor)
  unique (workspace_id, source_account_id, reference)
    where reference is not null and reference <> ''
```

`parsed` on an import row is financial data. Application logs record the row id and the error code, not `parsed`.

Definitive file duplicate: a completed or in-progress batch already exists with the same `(workspace_id, source_account_id, content_sha256)`.

Definitive row duplicate: the unique reference constraint conflicts, and the amount and direction match the stored transaction. The row is `skipped`. If the same reference arrives with a different amount, the row is `needs_review` and nothing is overwritten.

Possible duplicate: no reference, and another transaction on that source account has the same posted date, amount, direction, and normalized narration. There is **no** unique constraint on that tuple. The row stays `needs_review` until the user skips it or imports it as new.

Index: `(workspace_id, posted_on desc)`, and a partial index `(workspace_id, posted_on)` where `direction = 'credit' and allocated_minor < amount_minor` for the unmatched queue.

## Matching and allocations

```text
match_suggestions
  id, workspace_id, transaction_id,
  algorithm text not null,             -- match-v1
  score int not null check (score between 0 and 1000),
  action text check (action in ('ready_to_confirm','review','no_match')),
  status text check (status in ('open','confirmed','rejected','stale')),
  evidence jsonb not null,
  created_at

match_candidates
  suggestion_id, invoice_id, rank, score,
  proposed_amount_minor bigint not null,
  signals jsonb not null,
  primary key (suggestion_id, invoice_id)

allocations
  id, workspace_id,
  transaction_id, invoice_id,
  amount_minor bigint not null check (amount_minor > 0),
  currency char(3) not null,
  kind text check (kind in ('payment','credit_application')),
  idempotency_key text not null,
  reversed_at timestamptz null,
  reversal_of uuid null,
  created_by, created_at,
  unique (workspace_id, idempotency_key)
```

`evidence` stores signal names, the alternatives, and the conflicts. It does not store the original file.

## Ledger, jobs, audit

```text
ledger_entries
  id, workspace_id, currency char(3),
  kind text not null,
  source_type text not null,
  source_id uuid not null,
  idempotency_key text not null,
  posted_at timestamptz not null,
  reversal_of uuid null,
  unique (workspace_id, idempotency_key)

ledger_lines
  id, entry_id, workspace_id,
  account text not null check (account in
    ('accounts_receivable','invoiced','bank_clearing','unapplied_cash','outflow')),
  amount_minor bigint not null,       -- debit positive, credit negative
  currency char(3) not null,
  invoice_id uuid null,
  transaction_id uuid null,
  customer_id uuid null
```

Sign convention: debit is positive, credit is negative, and the deferred constraint is `sum(amount_minor) = 0` per `entry_id`. One convention only, documented here so reports do not reinterpret signs.

```text
idempotency_keys
  workspace_id, key, request_hash bytea not null,
  status_code int not null,
  response jsonb not null,
  created_at,
  primary key (workspace_id, key)

jobs
  id, workspace_id null, kind, idempotency_key,
  payload jsonb, status, attempts, max_attempts,
  run_at, locked_by, locked_until, last_error, created_at,
  unique (kind, idempotency_key)

audit_events
  id, workspace_id, actor_user_id, request_id,
  action, entity_type, entity_id,
  metadata jsonb not null default '{}',
  created_at
```

`jobs.payload` and `audit_events.metadata` carry ids and counts. They do not carry file bytes, raw CSV lines, or session tokens.

## Relationship sketch

```mermaid
erDiagram
  workspaces ||--o{ workspace_members : has
  workspaces ||--o{ customers : has
  customers ||--o{ customer_aliases : known_as
  customers ||--o{ invoices : billed
  invoices ||--o{ invoice_lines : contains
  invoices ||--o{ credit_notes : reduced_by
  workspaces ||--o{ source_accounts : has
  source_accounts ||--o{ import_batches : receives
  import_batches ||--o{ import_rows : contains
  import_rows |o--o| transactions : may_create
  transactions ||--o{ allocations : funds
  invoices ||--o{ allocations : settled_by
  allocations ||--|| ledger_entries : posts
  invoices ||--o{ ledger_lines : affects
  transactions ||--o{ ledger_lines : affects
```

## Deletion

- Delete source file: remove the object, null out `storage_key`, keep `import_rows.parsed` until the retention job or an explicit "delete extracted rows" action. The MVP acceptance item is deletion of the uploaded file. A second action deletes extracted row payloads. Posted transactions stay because the ledger depends on them.
- Delete workspace data: an audited job that removes financial rows for that `workspace_id` after the owner re-authenticates. Phase 7 implements the job. The schema does not rely on an unscoped `ON DELETE CASCADE` from a user record, because one user can belong to several workspaces.
