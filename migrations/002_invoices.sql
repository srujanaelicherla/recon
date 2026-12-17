-- Customers, invoices, credit notes, and the receivable journal for issuing them.
-- Imports, payments, and allocations stay out of this migration.

CREATE TABLE customers (
    id uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspaces (id),
    display_name text NOT NULL,
    email text,
    billing_address jsonb,
    tax_id text,
    payment_terms_days integer NOT NULL DEFAULT 0,
    currency text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    archived_at timestamptz,
    CONSTRAINT customers_workspace_id_unique UNIQUE (id, workspace_id),
    CONSTRAINT customers_name_len CHECK (char_length(display_name) BETWEEN 1 AND 160),
    CONSTRAINT customers_currency CHECK (currency ~ '^[A-Z]{3}$'),
    CONSTRAINT customers_terms CHECK (payment_terms_days BETWEEN 0 AND 365),
    CONSTRAINT customers_email_len CHECK (email IS NULL OR char_length(email) BETWEEN 3 AND 200),
    CONSTRAINT customers_address_object CHECK (billing_address IS NULL OR jsonb_typeof(billing_address) = 'object')
);

CREATE INDEX customers_workspace_idx ON customers (workspace_id, display_name);

CREATE TABLE invoice_counters (
    workspace_id uuid NOT NULL REFERENCES workspaces (id),
    fy_label text NOT NULL,
    last_value bigint NOT NULL,
    PRIMARY KEY (workspace_id, fy_label),
    CONSTRAINT invoice_counters_positive CHECK (last_value >= 0),
    CONSTRAINT invoice_counters_label CHECK (fy_label ~ '^[A-Z0-9-]{2,16}$')
);

CREATE TABLE invoices (
    id uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspaces (id),
    customer_id uuid NOT NULL,
    number text,
    status text NOT NULL,
    currency text NOT NULL,
    issue_date date,
    due_date date,
    subtotal_minor bigint NOT NULL,
    discount_minor bigint NOT NULL,
    tax_minor bigint NOT NULL,
    total_minor bigint NOT NULL,
    allocated_minor bigint NOT NULL DEFAULT 0,
    credited_minor bigint NOT NULL DEFAULT 0,
    payment_instructions text NOT NULL DEFAULT '',
    data_origin text NOT NULL DEFAULT 'user',
    issued_at timestamptz,
    cancelled_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT invoices_id_workspace UNIQUE (id, workspace_id),
    CONSTRAINT invoices_customer_fk FOREIGN KEY (customer_id, workspace_id) REFERENCES customers (id, workspace_id),
    CONSTRAINT invoices_status CHECK (status IN ('draft', 'issued', 'cancelled')),
    CONSTRAINT invoices_currency CHECK (currency ~ '^[A-Z]{3}$'),
    CONSTRAINT invoices_origin CHECK (data_origin IN ('user', 'demo')),
    CONSTRAINT invoices_number_unique UNIQUE (workspace_id, number),
    CONSTRAINT invoices_issued_has_number CHECK (status <> 'issued' OR (number IS NOT NULL AND issued_at IS NOT NULL)),
    CONSTRAINT invoices_draft_has_no_number CHECK (status <> 'draft' OR number IS NULL),
    CONSTRAINT invoices_amounts_nonnegative CHECK (
        subtotal_minor >= 0 AND discount_minor >= 0 AND tax_minor >= 0 AND total_minor >= 0
        AND allocated_minor >= 0 AND credited_minor >= 0
    ),
    CONSTRAINT invoices_balance CHECK (allocated_minor + credited_minor <= total_minor),
    CONSTRAINT invoices_total_identity CHECK (total_minor = subtotal_minor - discount_minor + tax_minor),
    CONSTRAINT invoices_instructions_len CHECK (char_length(payment_instructions) <= 2000)
);

CREATE INDEX invoices_open_idx ON invoices (workspace_id, status, due_date);
CREATE INDEX invoices_customer_idx ON invoices (workspace_id, customer_id);

CREATE TABLE invoice_lines (
    id uuid PRIMARY KEY,
    workspace_id uuid NOT NULL,
    invoice_id uuid NOT NULL,
    position integer NOT NULL,
    description text NOT NULL,
    quantity_micros bigint NOT NULL,
    unit_amount_minor bigint NOT NULL,
    discount_minor bigint NOT NULL DEFAULT 0,
    tax_rate_bps integer NOT NULL DEFAULT 0,
    tax_minor bigint NOT NULL,
    line_total_minor bigint NOT NULL,
    CONSTRAINT invoice_lines_invoice_fk FOREIGN KEY (invoice_id, workspace_id) REFERENCES invoices (id, workspace_id),
    CONSTRAINT invoice_lines_position UNIQUE (invoice_id, position),
    CONSTRAINT invoice_lines_position_positive CHECK (position >= 1),
    CONSTRAINT invoice_lines_description CHECK (char_length(description) BETWEEN 1 AND 500),
    CONSTRAINT invoice_lines_quantity CHECK (quantity_micros > 0),
    CONSTRAINT invoice_lines_amounts CHECK (
        unit_amount_minor >= 0 AND discount_minor >= 0 AND tax_minor >= 0 AND line_total_minor > 0
    ),
    CONSTRAINT invoice_lines_tax_rate CHECK (tax_rate_bps BETWEEN 0 AND 10000)
);

CREATE TABLE invoice_public_tokens (
    invoice_id uuid PRIMARY KEY,
    workspace_id uuid NOT NULL,
    token_hash bytea NOT NULL UNIQUE,
    revoked_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT invoice_public_tokens_invoice_fk FOREIGN KEY (invoice_id, workspace_id) REFERENCES invoices (id, workspace_id)
);

CREATE TABLE credit_notes (
    id uuid PRIMARY KEY,
    workspace_id uuid NOT NULL,
    invoice_id uuid NOT NULL,
    number text NOT NULL,
    amount_minor bigint NOT NULL,
    currency text NOT NULL,
    reason text NOT NULL,
    status text NOT NULL,
    issued_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT credit_notes_invoice_fk FOREIGN KEY (invoice_id, workspace_id) REFERENCES invoices (id, workspace_id),
    CONSTRAINT credit_notes_number_unique UNIQUE (workspace_id, number),
    CONSTRAINT credit_notes_amount CHECK (amount_minor > 0),
    CONSTRAINT credit_notes_currency CHECK (currency ~ '^[A-Z]{3}$'),
    CONSTRAINT credit_notes_reason CHECK (char_length(reason) BETWEEN 1 AND 500),
    CONSTRAINT credit_notes_status CHECK (status IN ('issued', 'cancelled'))
);

CREATE INDEX credit_notes_invoice_idx ON credit_notes (invoice_id);

CREATE TABLE idempotency_keys (
    workspace_id uuid NOT NULL REFERENCES workspaces (id),
    key text NOT NULL,
    request_hash bytea NOT NULL,
    status_code integer NOT NULL,
    response jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, key),
    CONSTRAINT idempotency_key_len CHECK (char_length(key) BETWEEN 8 AND 128),
    CONSTRAINT idempotency_response_object CHECK (jsonb_typeof(response) = 'object')
);

CREATE TABLE ledger_entries (
    id uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspaces (id),
    currency text NOT NULL,
    kind text NOT NULL,
    source_type text NOT NULL,
    source_id uuid NOT NULL,
    idempotency_key text NOT NULL,
    posted_at timestamptz NOT NULL DEFAULT now(),
    reversal_of uuid,
    CONSTRAINT ledger_entries_id_workspace UNIQUE (id, workspace_id),
    CONSTRAINT ledger_entries_currency CHECK (currency ~ '^[A-Z]{3}$'),
    CONSTRAINT ledger_entries_idempotency UNIQUE (workspace_id, idempotency_key),
    CONSTRAINT ledger_entries_reversal_fk FOREIGN KEY (reversal_of, workspace_id) REFERENCES ledger_entries (id, workspace_id)
);

CREATE TABLE ledger_lines (
    id uuid PRIMARY KEY,
    entry_id uuid NOT NULL,
    workspace_id uuid NOT NULL,
    account text NOT NULL,
    amount_minor bigint NOT NULL,
    currency text NOT NULL,
    invoice_id uuid,
    transaction_id uuid,
    customer_id uuid,
    CONSTRAINT ledger_lines_entry_fk FOREIGN KEY (entry_id, workspace_id) REFERENCES ledger_entries (id, workspace_id),
    CONSTRAINT ledger_lines_account CHECK (account IN (
        'accounts_receivable', 'invoiced', 'bank_clearing', 'unapplied_cash', 'outflow'
    )),
    CONSTRAINT ledger_lines_currency CHECK (currency ~ '^[A-Z]{3}$'),
    CONSTRAINT ledger_lines_amount_nonzero CHECK (amount_minor <> 0)
);

CREATE INDEX ledger_lines_invoice_idx ON ledger_lines (invoice_id);

CREATE FUNCTION ledger_lines_must_balance() RETURNS trigger
LANGUAGE plpgsql
AS $$
DECLARE
    entry uuid;
    total bigint;
BEGIN
    entry := COALESCE(NEW.entry_id, OLD.entry_id);
    SELECT COALESCE(sum(amount_minor), 0) INTO total
    FROM ledger_lines
    WHERE entry_id = entry;
    IF total <> 0 THEN
        RAISE EXCEPTION 'ledger entry does not balance' USING ERRCODE = '23514';
    END IF;
    RETURN NULL;
END;
$$;

CREATE CONSTRAINT TRIGGER ledger_lines_balance
AFTER INSERT OR UPDATE OR DELETE ON ledger_lines
DEFERRABLE INITIALLY DEFERRED
FOR EACH ROW
EXECUTE FUNCTION ledger_lines_must_balance();

-- No session. Returns one issued invoice for a token hash, or no row.
CREATE FUNCTION public_invoice_by_token(p_hash bytea)
RETURNS TABLE (
    business_name text,
    customer_name text,
    number text,
    status text,
    currency text,
    total_minor bigint,
    outstanding_minor bigint,
    due_date date,
    payment_instructions text,
    lines jsonb
)
LANGUAGE sql
STABLE
SECURITY DEFINER
SET search_path = public
AS $$
    SELECT
        w.name,
        c.display_name,
        i.number,
        i.status,
        i.currency,
        i.total_minor,
        i.total_minor - i.allocated_minor - i.credited_minor,
        i.due_date,
        COALESCE(NULLIF(i.payment_instructions, ''), w.payment_instructions),
        (
            SELECT COALESCE(jsonb_agg(jsonb_build_object(
                'description', l.description,
                'quantity_micros', l.quantity_micros,
                'unit_amount_minor', l.unit_amount_minor,
                'discount_minor', l.discount_minor,
                'tax_rate_bps', l.tax_rate_bps,
                'tax_minor', l.tax_minor,
                'line_total_minor', l.line_total_minor
            ) ORDER BY l.position), '[]'::jsonb)
            FROM invoice_lines l
            WHERE l.invoice_id = i.id
        )
    FROM invoice_public_tokens t
    JOIN invoices i ON i.id = t.invoice_id
    JOIN workspaces w ON w.id = i.workspace_id
    JOIN customers c ON c.id = i.customer_id
    WHERE t.token_hash = p_hash
      AND t.revoked_at IS NULL
      AND i.status = 'issued'
      AND i.number IS NOT NULL;
$$;

REVOKE ALL ON FUNCTION ledger_lines_must_balance() FROM PUBLIC;
REVOKE ALL ON FUNCTION public_invoice_by_token(bytea) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION public_invoice_by_token(bytea) TO recon_app;

GRANT SELECT, INSERT, UPDATE ON customers TO recon_app;
GRANT SELECT, INSERT, UPDATE ON invoice_counters TO recon_app;
GRANT SELECT, INSERT, UPDATE ON invoices TO recon_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON invoice_lines TO recon_app;
GRANT SELECT, INSERT, UPDATE ON invoice_public_tokens TO recon_app;
GRANT SELECT, INSERT ON credit_notes TO recon_app;
GRANT SELECT, INSERT ON idempotency_keys TO recon_app;
GRANT SELECT, INSERT ON ledger_entries TO recon_app;
GRANT SELECT, INSERT ON ledger_lines TO recon_app;

ALTER TABLE customers ENABLE ROW LEVEL SECURITY;
ALTER TABLE customers FORCE ROW LEVEL SECURITY;
ALTER TABLE invoice_counters ENABLE ROW LEVEL SECURITY;
ALTER TABLE invoice_counters FORCE ROW LEVEL SECURITY;
ALTER TABLE invoices ENABLE ROW LEVEL SECURITY;
ALTER TABLE invoices FORCE ROW LEVEL SECURITY;
ALTER TABLE invoice_lines ENABLE ROW LEVEL SECURITY;
ALTER TABLE invoice_lines FORCE ROW LEVEL SECURITY;
ALTER TABLE invoice_public_tokens ENABLE ROW LEVEL SECURITY;
ALTER TABLE invoice_public_tokens FORCE ROW LEVEL SECURITY;
ALTER TABLE credit_notes ENABLE ROW LEVEL SECURITY;
ALTER TABLE credit_notes FORCE ROW LEVEL SECURITY;
ALTER TABLE idempotency_keys ENABLE ROW LEVEL SECURITY;
ALTER TABLE idempotency_keys FORCE ROW LEVEL SECURITY;
ALTER TABLE ledger_entries ENABLE ROW LEVEL SECURITY;
ALTER TABLE ledger_entries FORCE ROW LEVEL SECURITY;
ALTER TABLE ledger_lines ENABLE ROW LEVEL SECURITY;
ALTER TABLE ledger_lines FORCE ROW LEVEL SECURITY;

CREATE POLICY customers_select ON customers
    FOR SELECT TO recon_app
    USING (workspace_id IN (SELECT app_visible_workspace_ids()));

CREATE POLICY customers_insert ON customers
    FOR INSERT TO recon_app
    WITH CHECK (
        workspace_id IN (SELECT app_visible_workspace_ids())
        AND app_workspace_role(workspace_id) IN ('owner', 'administrator', 'accountant')
    );

CREATE POLICY customers_update ON customers
    FOR UPDATE TO recon_app
    USING (app_workspace_role(workspace_id) IN ('owner', 'administrator', 'accountant'))
    WITH CHECK (app_workspace_role(workspace_id) IN ('owner', 'administrator', 'accountant'));

CREATE POLICY invoice_counters_select ON invoice_counters
    FOR SELECT TO recon_app
    USING (workspace_id IN (SELECT app_visible_workspace_ids()));

CREATE POLICY invoice_counters_insert ON invoice_counters
    FOR INSERT TO recon_app
    WITH CHECK (
        workspace_id IN (SELECT app_visible_workspace_ids())
        AND app_workspace_role(workspace_id) IN ('owner', 'administrator', 'accountant')
    );

CREATE POLICY invoice_counters_update ON invoice_counters
    FOR UPDATE TO recon_app
    USING (app_workspace_role(workspace_id) IN ('owner', 'administrator', 'accountant'))
    WITH CHECK (app_workspace_role(workspace_id) IN ('owner', 'administrator', 'accountant'));

CREATE POLICY invoices_select ON invoices
    FOR SELECT TO recon_app
    USING (workspace_id IN (SELECT app_visible_workspace_ids()));

CREATE POLICY invoices_insert ON invoices
    FOR INSERT TO recon_app
    WITH CHECK (
        workspace_id IN (SELECT app_visible_workspace_ids())
        AND app_workspace_role(workspace_id) IN ('owner', 'administrator', 'accountant')
    );

CREATE POLICY invoices_update ON invoices
    FOR UPDATE TO recon_app
    USING (app_workspace_role(workspace_id) IN ('owner', 'administrator', 'accountant'))
    WITH CHECK (app_workspace_role(workspace_id) IN ('owner', 'administrator', 'accountant'));

CREATE POLICY invoice_lines_select ON invoice_lines
    FOR SELECT TO recon_app
    USING (workspace_id IN (SELECT app_visible_workspace_ids()));

CREATE POLICY invoice_lines_write ON invoice_lines
    FOR ALL TO recon_app
    USING (app_workspace_role(workspace_id) IN ('owner', 'administrator', 'accountant'))
    WITH CHECK (app_workspace_role(workspace_id) IN ('owner', 'administrator', 'accountant'));

CREATE POLICY invoice_tokens_select ON invoice_public_tokens
    FOR SELECT TO recon_app
    USING (workspace_id IN (SELECT app_visible_workspace_ids()));

CREATE POLICY invoice_tokens_insert ON invoice_public_tokens
    FOR INSERT TO recon_app
    WITH CHECK (
        workspace_id IN (SELECT app_visible_workspace_ids())
        AND app_workspace_role(workspace_id) IN ('owner', 'administrator', 'accountant')
    );

CREATE POLICY invoice_tokens_update ON invoice_public_tokens
    FOR UPDATE TO recon_app
    USING (app_workspace_role(workspace_id) IN ('owner', 'administrator', 'accountant'))
    WITH CHECK (app_workspace_role(workspace_id) IN ('owner', 'administrator', 'accountant'));

CREATE POLICY credit_notes_select ON credit_notes
    FOR SELECT TO recon_app
    USING (workspace_id IN (SELECT app_visible_workspace_ids()));

CREATE POLICY credit_notes_insert ON credit_notes
    FOR INSERT TO recon_app
    WITH CHECK (
        workspace_id IN (SELECT app_visible_workspace_ids())
        AND app_workspace_role(workspace_id) IN ('owner', 'administrator', 'accountant')
    );

CREATE POLICY idempotency_select ON idempotency_keys
    FOR SELECT TO recon_app
    USING (workspace_id IN (SELECT app_visible_workspace_ids()));

CREATE POLICY idempotency_insert ON idempotency_keys
    FOR INSERT TO recon_app
    WITH CHECK (
        workspace_id IN (SELECT app_visible_workspace_ids())
        AND app_workspace_role(workspace_id) IN ('owner', 'administrator', 'accountant')
    );

CREATE POLICY ledger_entries_select ON ledger_entries
    FOR SELECT TO recon_app
    USING (workspace_id IN (SELECT app_visible_workspace_ids()));

CREATE POLICY ledger_entries_insert ON ledger_entries
    FOR INSERT TO recon_app
    WITH CHECK (
        workspace_id IN (SELECT app_visible_workspace_ids())
        AND app_workspace_role(workspace_id) IN ('owner', 'administrator', 'accountant')
    );

CREATE POLICY ledger_lines_select ON ledger_lines
    FOR SELECT TO recon_app
    USING (workspace_id IN (SELECT app_visible_workspace_ids()));

CREATE POLICY ledger_lines_insert ON ledger_lines
    FOR INSERT TO recon_app
    WITH CHECK (
        workspace_id IN (SELECT app_visible_workspace_ids())
        AND app_workspace_role(workspace_id) IN ('owner', 'administrator', 'accountant')
    );
