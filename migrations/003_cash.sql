-- Bank accounts, statement imports, match suggestions, and allocations.
-- The worker posts imported cash as recon_worker after set_config('app.user_id').

CREATE EXTENSION IF NOT EXISTS pg_trgm;

CREATE TABLE customer_aliases (
    id uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspaces (id),
    customer_id uuid NOT NULL,
    alias_normalized text NOT NULL,
    status text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT customer_aliases_customer_fk FOREIGN KEY (customer_id, workspace_id) REFERENCES customers (id, workspace_id),
    CONSTRAINT customer_aliases_unique UNIQUE (workspace_id, alias_normalized),
    CONSTRAINT customer_aliases_status CHECK (status IN ('suggested', 'confirmed')),
    CONSTRAINT customer_aliases_len CHECK (char_length(alias_normalized) BETWEEN 2 AND 160)
);

CREATE INDEX customer_aliases_trgm ON customer_aliases USING gin (alias_normalized gin_trgm_ops);
CREATE INDEX customers_name_trgm ON customers USING gin (display_name gin_trgm_ops);

CREATE TABLE source_accounts (
    id uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspaces (id),
    display_name text NOT NULL,
    kind text NOT NULL,
    currency text NOT NULL,
    masked_hint text,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT source_accounts_name CHECK (char_length(display_name) BETWEEN 1 AND 120),
    CONSTRAINT source_accounts_kind CHECK (kind IN ('bank', 'gateway', 'cash', 'manual')),
    CONSTRAINT source_accounts_currency CHECK (currency ~ '^[A-Z]{3}$'),
    CONSTRAINT source_accounts_hint CHECK (masked_hint IS NULL OR char_length(masked_hint) BETWEEN 1 AND 4),
    CONSTRAINT source_accounts_id_workspace UNIQUE (id, workspace_id)
);

CREATE TABLE import_batches (
    id uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspaces (id),
    source_account_id uuid NOT NULL,
    created_by uuid NOT NULL,
    status text NOT NULL,
    original_filename text NOT NULL,
    content_sha256 bytea NOT NULL,
    byte_size bigint NOT NULL,
    storage_key text,
    file_body bytea,
    retain_until timestamptz,
    mapping jsonb,
    counts jsonb NOT NULL DEFAULT '{}',
    last_committed_row integer NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now(),
    confirmed_at timestamptz,
    completed_at timestamptz,
    CONSTRAINT import_batches_account_fk FOREIGN KEY (source_account_id, workspace_id) REFERENCES source_accounts (id, workspace_id),
    CONSTRAINT import_batches_status CHECK (status IN (
        'uploaded', 'mapped', 'previewed', 'confirmed', 'processing', 'completed', 'failed', 'cancelled'
    )),
    CONSTRAINT import_batches_filename CHECK (char_length(original_filename) BETWEEN 1 AND 240),
    CONSTRAINT import_batches_size CHECK (byte_size >= 0 AND byte_size <= 5000000),
    CONSTRAINT import_batches_row CHECK (last_committed_row >= 0),
    CONSTRAINT import_batches_counts CHECK (jsonb_typeof(counts) = 'object'),
    CONSTRAINT import_batches_mapping CHECK (mapping IS NULL OR jsonb_typeof(mapping) = 'object'),
    CONSTRAINT import_batches_id_workspace UNIQUE (id, workspace_id)
);

CREATE UNIQUE INDEX import_batches_file_unique
    ON import_batches (workspace_id, source_account_id, content_sha256)
    WHERE status NOT IN ('cancelled', 'failed');

CREATE TABLE import_rows (
    id uuid PRIMARY KEY,
    workspace_id uuid NOT NULL,
    batch_id uuid NOT NULL,
    row_number integer NOT NULL,
    fingerprint bytea,
    external_reference text,
    duplicate_class text NOT NULL DEFAULT 'none',
    status text NOT NULL,
    parsed jsonb NOT NULL,
    errors jsonb NOT NULL DEFAULT '[]',
    transaction_id uuid,
    CONSTRAINT import_rows_batch_fk FOREIGN KEY (batch_id, workspace_id) REFERENCES import_batches (id, workspace_id),
    CONSTRAINT import_rows_number UNIQUE (batch_id, row_number),
    CONSTRAINT import_rows_number_positive CHECK (row_number >= 1),
    CONSTRAINT import_rows_duplicate CHECK (duplicate_class IN ('none', 'definitive', 'possible')),
    CONSTRAINT import_rows_status CHECK (status IN (
        'pending', 'valid', 'invalid', 'imported', 'skipped', 'needs_review', 'rejected'
    )),
    CONSTRAINT import_rows_parsed CHECK (jsonb_typeof(parsed) = 'object'),
    CONSTRAINT import_rows_errors CHECK (jsonb_typeof(errors) = 'array')
);

CREATE TABLE transactions (
    id uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspaces (id),
    source_account_id uuid NOT NULL,
    import_batch_id uuid,
    import_row_id uuid,
    posted_on date NOT NULL,
    value_on date,
    description text NOT NULL,
    reference text,
    direction text NOT NULL,
    amount_minor bigint NOT NULL,
    currency text NOT NULL,
    allocated_minor bigint NOT NULL DEFAULT 0,
    channel text NOT NULL DEFAULT 'unknown',
    counterparty_label text,
    status text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT transactions_account_fk FOREIGN KEY (source_account_id, workspace_id) REFERENCES source_accounts (id, workspace_id),
    CONSTRAINT transactions_direction CHECK (direction IN ('credit', 'debit')),
    CONSTRAINT transactions_amount CHECK (amount_minor > 0),
    CONSTRAINT transactions_allocated CHECK (allocated_minor >= 0 AND allocated_minor <= amount_minor),
    CONSTRAINT transactions_currency CHECK (currency ~ '^[A-Z]{3}$'),
    CONSTRAINT transactions_status CHECK (status IN ('posted', 'reversed', 'reversal')),
    CONSTRAINT transactions_description CHECK (char_length(description) BETWEEN 1 AND 500)
);

CREATE UNIQUE INDEX transactions_reference_unique
    ON transactions (workspace_id, source_account_id, reference)
    WHERE reference IS NOT NULL AND reference <> '';

CREATE INDEX transactions_posted_idx ON transactions (workspace_id, posted_on DESC);
CREATE INDEX transactions_unmatched_idx ON transactions (workspace_id, posted_on)
    WHERE direction = 'credit' AND allocated_minor < amount_minor;

ALTER TABLE import_rows
    ADD CONSTRAINT import_rows_transaction_fk FOREIGN KEY (transaction_id) REFERENCES transactions (id);

ALTER TABLE ledger_lines
    ADD CONSTRAINT ledger_lines_transaction_fk FOREIGN KEY (transaction_id) REFERENCES transactions (id);

CREATE TABLE match_suggestions (
    id uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspaces (id),
    transaction_id uuid NOT NULL REFERENCES transactions (id),
    algorithm text NOT NULL,
    score integer NOT NULL,
    action text NOT NULL,
    status text NOT NULL,
    evidence jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT match_suggestions_algorithm CHECK (algorithm = 'match-v1'),
    CONSTRAINT match_suggestions_score CHECK (score BETWEEN 0 AND 1000),
    CONSTRAINT match_suggestions_action CHECK (action IN ('ready_to_confirm', 'review', 'no_match')),
    CONSTRAINT match_suggestions_status CHECK (status IN ('open', 'confirmed', 'rejected', 'stale')),
    CONSTRAINT match_suggestions_evidence CHECK (jsonb_typeof(evidence) = 'object')
);

CREATE INDEX match_suggestions_open_idx ON match_suggestions (workspace_id, status, created_at DESC);

CREATE TABLE match_candidates (
    suggestion_id uuid NOT NULL REFERENCES match_suggestions (id) ON DELETE CASCADE,
    invoice_id uuid NOT NULL REFERENCES invoices (id),
    rank integer NOT NULL,
    score integer NOT NULL,
    proposed_amount_minor bigint NOT NULL,
    signals jsonb NOT NULL,
    PRIMARY KEY (suggestion_id, invoice_id),
    CONSTRAINT match_candidates_rank CHECK (rank >= 1),
    CONSTRAINT match_candidates_score CHECK (score BETWEEN 0 AND 1000),
    CONSTRAINT match_candidates_amount CHECK (proposed_amount_minor >= 0),
    CONSTRAINT match_candidates_signals CHECK (jsonb_typeof(signals) = 'object')
);

CREATE TABLE allocations (
    id uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspaces (id),
    transaction_id uuid NOT NULL REFERENCES transactions (id),
    invoice_id uuid NOT NULL REFERENCES invoices (id),
    amount_minor bigint NOT NULL,
    currency text NOT NULL,
    kind text NOT NULL,
    idempotency_key text NOT NULL,
    reversed_at timestamptz,
    reversal_of uuid,
    created_by uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT allocations_amount CHECK (amount_minor > 0),
    CONSTRAINT allocations_currency CHECK (currency ~ '^[A-Z]{3}$'),
    CONSTRAINT allocations_kind CHECK (kind IN ('payment', 'credit_application')),
    CONSTRAINT allocations_key_len CHECK (char_length(idempotency_key) BETWEEN 8 AND 128),
    CONSTRAINT allocations_key_unique UNIQUE (workspace_id, idempotency_key),
    CONSTRAINT allocations_reversal_fk FOREIGN KEY (reversal_of) REFERENCES allocations (id)
);

CREATE INDEX allocations_invoice_idx ON allocations (invoice_id) WHERE reversed_at IS NULL AND reversal_of IS NULL;
CREATE INDEX allocations_transaction_idx ON allocations (transaction_id) WHERE reversed_at IS NULL AND reversal_of IS NULL;

CREATE FUNCTION allocation_caches_must_match() RETURNS trigger
LANGUAGE plpgsql
AS $$
DECLARE
    inv uuid;
    txn uuid;
    summed bigint;
    cached bigint;
BEGIN
    IF TG_OP = 'DELETE' THEN
        inv := OLD.invoice_id;
        txn := OLD.transaction_id;
    ELSE
        inv := NEW.invoice_id;
        txn := NEW.transaction_id;
    END IF;
    SELECT COALESCE(sum(amount_minor), 0) INTO summed
    FROM allocations
    WHERE invoice_id = inv AND reversed_at IS NULL AND reversal_of IS NULL;
    SELECT allocated_minor INTO cached FROM invoices WHERE id = inv;
    IF cached IS DISTINCT FROM summed THEN
        RAISE EXCEPTION 'invoice allocation cache mismatch' USING ERRCODE = '23514';
    END IF;
    SELECT COALESCE(sum(amount_minor), 0) INTO summed
    FROM allocations
    WHERE transaction_id = txn AND reversed_at IS NULL AND reversal_of IS NULL;
    SELECT allocated_minor INTO cached FROM transactions WHERE id = txn;
    IF cached IS DISTINCT FROM summed THEN
        RAISE EXCEPTION 'payment allocation cache mismatch' USING ERRCODE = '23514';
    END IF;
    RETURN NULL;
END;
$$;

CREATE CONSTRAINT TRIGGER allocation_caches_match
AFTER INSERT OR UPDATE OR DELETE ON allocations
DEFERRABLE INITIALLY DEFERRED
FOR EACH ROW
EXECUTE FUNCTION allocation_caches_must_match();

GRANT EXECUTE ON FUNCTION app_current_user_id() TO recon_worker;
GRANT EXECUTE ON FUNCTION app_visible_workspace_ids() TO recon_worker;
GRANT EXECUTE ON FUNCTION app_workspace_role(uuid) TO recon_worker;

GRANT UPDATE ON idempotency_keys TO recon_app;

GRANT SELECT, INSERT ON customer_aliases TO recon_app;
GRANT SELECT, INSERT ON source_accounts TO recon_app;
GRANT SELECT, INSERT, UPDATE ON import_batches TO recon_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON import_rows TO recon_app;
GRANT SELECT, INSERT, UPDATE ON transactions TO recon_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON match_suggestions TO recon_app;
GRANT SELECT, INSERT, DELETE ON match_candidates TO recon_app;
GRANT SELECT, INSERT, UPDATE ON allocations TO recon_app;

GRANT SELECT ON source_accounts TO recon_worker;
GRANT SELECT, UPDATE ON import_batches TO recon_worker;
GRANT SELECT, UPDATE ON import_rows TO recon_worker;
GRANT SELECT, INSERT ON transactions TO recon_worker;
GRANT SELECT, INSERT ON ledger_entries TO recon_worker;
GRANT SELECT, INSERT ON ledger_lines TO recon_worker;

ALTER TABLE customer_aliases ENABLE ROW LEVEL SECURITY;
ALTER TABLE customer_aliases FORCE ROW LEVEL SECURITY;
ALTER TABLE source_accounts ENABLE ROW LEVEL SECURITY;
ALTER TABLE source_accounts FORCE ROW LEVEL SECURITY;
ALTER TABLE import_batches ENABLE ROW LEVEL SECURITY;
ALTER TABLE import_batches FORCE ROW LEVEL SECURITY;
ALTER TABLE import_rows ENABLE ROW LEVEL SECURITY;
ALTER TABLE import_rows FORCE ROW LEVEL SECURITY;
ALTER TABLE transactions ENABLE ROW LEVEL SECURITY;
ALTER TABLE transactions FORCE ROW LEVEL SECURITY;
ALTER TABLE match_suggestions ENABLE ROW LEVEL SECURITY;
ALTER TABLE match_suggestions FORCE ROW LEVEL SECURITY;
ALTER TABLE match_candidates ENABLE ROW LEVEL SECURITY;
ALTER TABLE match_candidates FORCE ROW LEVEL SECURITY;
ALTER TABLE allocations ENABLE ROW LEVEL SECURITY;
ALTER TABLE allocations FORCE ROW LEVEL SECURITY;

CREATE POLICY idempotency_update ON idempotency_keys
    FOR UPDATE TO recon_app
    USING (workspace_id IN (SELECT app_visible_workspace_ids()))
    WITH CHECK (workspace_id IN (SELECT app_visible_workspace_ids()));

CREATE POLICY customer_aliases_select ON customer_aliases
    FOR SELECT TO recon_app
    USING (workspace_id IN (SELECT app_visible_workspace_ids()));
CREATE POLICY customer_aliases_insert ON customer_aliases
    FOR INSERT TO recon_app
    WITH CHECK (
        workspace_id IN (SELECT app_visible_workspace_ids())
        AND app_workspace_role(workspace_id) IN ('owner', 'administrator', 'accountant')
    );

CREATE POLICY source_accounts_select ON source_accounts
    FOR SELECT TO recon_app, recon_worker
    USING (workspace_id IN (SELECT app_visible_workspace_ids()));
CREATE POLICY source_accounts_insert ON source_accounts
    FOR INSERT TO recon_app
    WITH CHECK (
        workspace_id IN (SELECT app_visible_workspace_ids())
        AND app_workspace_role(workspace_id) IN ('owner', 'administrator', 'accountant')
    );

CREATE POLICY import_batches_select ON import_batches
    FOR SELECT TO recon_app, recon_worker
    USING (workspace_id IN (SELECT app_visible_workspace_ids()));
CREATE POLICY import_batches_insert ON import_batches
    FOR INSERT TO recon_app
    WITH CHECK (
        workspace_id IN (SELECT app_visible_workspace_ids())
        AND app_workspace_role(workspace_id) IN ('owner', 'administrator', 'accountant')
    );
CREATE POLICY import_batches_update ON import_batches
    FOR UPDATE TO recon_app, recon_worker
    USING (app_workspace_role(workspace_id) IN ('owner', 'administrator', 'accountant'))
    WITH CHECK (app_workspace_role(workspace_id) IN ('owner', 'administrator', 'accountant'));

CREATE POLICY import_rows_select ON import_rows
    FOR SELECT TO recon_app, recon_worker
    USING (workspace_id IN (SELECT app_visible_workspace_ids()));
CREATE POLICY import_rows_write ON import_rows
    FOR ALL TO recon_app, recon_worker
    USING (app_workspace_role(workspace_id) IN ('owner', 'administrator', 'accountant'))
    WITH CHECK (app_workspace_role(workspace_id) IN ('owner', 'administrator', 'accountant'));

CREATE POLICY transactions_select ON transactions
    FOR SELECT TO recon_app, recon_worker
    USING (workspace_id IN (SELECT app_visible_workspace_ids()));
CREATE POLICY transactions_insert ON transactions
    FOR INSERT TO recon_app, recon_worker
    WITH CHECK (
        workspace_id IN (SELECT app_visible_workspace_ids())
        AND app_workspace_role(workspace_id) IN ('owner', 'administrator', 'accountant')
    );
CREATE POLICY transactions_update ON transactions
    FOR UPDATE TO recon_app
    USING (app_workspace_role(workspace_id) IN ('owner', 'administrator', 'accountant'))
    WITH CHECK (app_workspace_role(workspace_id) IN ('owner', 'administrator', 'accountant'));

CREATE POLICY match_suggestions_select ON match_suggestions
    FOR SELECT TO recon_app
    USING (workspace_id IN (SELECT app_visible_workspace_ids()));
CREATE POLICY match_suggestions_write ON match_suggestions
    FOR ALL TO recon_app
    USING (app_workspace_role(workspace_id) IN ('owner', 'administrator', 'accountant'))
    WITH CHECK (app_workspace_role(workspace_id) IN ('owner', 'administrator', 'accountant'));

CREATE POLICY match_candidates_select ON match_candidates
    FOR SELECT TO recon_app
    USING (suggestion_id IN (SELECT id FROM match_suggestions));
CREATE POLICY match_candidates_write ON match_candidates
    FOR ALL TO recon_app
    USING (suggestion_id IN (
        SELECT id FROM match_suggestions
        WHERE app_workspace_role(workspace_id) IN ('owner', 'administrator', 'accountant')
    ))
    WITH CHECK (suggestion_id IN (
        SELECT id FROM match_suggestions
        WHERE app_workspace_role(workspace_id) IN ('owner', 'administrator', 'accountant')
    ));

CREATE POLICY allocations_select ON allocations
    FOR SELECT TO recon_app
    USING (workspace_id IN (SELECT app_visible_workspace_ids()));
CREATE POLICY allocations_insert ON allocations
    FOR INSERT TO recon_app
    WITH CHECK (
        workspace_id IN (SELECT app_visible_workspace_ids())
        AND app_workspace_role(workspace_id) IN ('owner', 'administrator', 'accountant')
    );
CREATE POLICY allocations_update ON allocations
    FOR UPDATE TO recon_app
    USING (app_workspace_role(workspace_id) IN ('owner', 'administrator', 'accountant'))
    WITH CHECK (app_workspace_role(workspace_id) IN ('owner', 'administrator', 'accountant'));

CREATE POLICY ledger_entries_worker_select ON ledger_entries
    FOR SELECT TO recon_worker
    USING (workspace_id IN (SELECT app_visible_workspace_ids()));
CREATE POLICY ledger_entries_worker_insert ON ledger_entries
    FOR INSERT TO recon_worker
    WITH CHECK (
        workspace_id IN (SELECT app_visible_workspace_ids())
        AND app_workspace_role(workspace_id) IN ('owner', 'administrator', 'accountant')
    );
CREATE POLICY ledger_lines_worker_select ON ledger_lines
    FOR SELECT TO recon_worker
    USING (workspace_id IN (SELECT app_visible_workspace_ids()));
CREATE POLICY ledger_lines_worker_insert ON ledger_lines
    FOR INSERT TO recon_worker
    WITH CHECK (
        workspace_id IN (SELECT app_visible_workspace_ids())
        AND app_workspace_role(workspace_id) IN ('owner', 'administrator', 'accountant')
    );
