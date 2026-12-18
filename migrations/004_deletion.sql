-- Owner-only deletion of one workspace's financial rows.
-- SECURITY DEFINER so the API role does not receive DELETE on every table.
-- The function still requires app.user_id to resolve to the owner.

CREATE FUNCTION delete_workspace_financial_data(p_workspace uuid)
RETURNS void
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public
AS $$
BEGIN
    IF app_workspace_role(p_workspace) IS DISTINCT FROM 'owner' THEN
        RAISE EXCEPTION 'forbidden' USING ERRCODE = '42501';
    END IF;

    -- Constraint triggers check caches and balanced lines at commit. This deletion
    -- removes both sides of those checks in one transaction, so the triggers are
    -- suspended until commit and then restored.
    PERFORM set_config('session_replication_role', 'replica', true);

    UPDATE invoices SET allocated_minor = 0 WHERE workspace_id = p_workspace;
    UPDATE transactions SET allocated_minor = 0 WHERE workspace_id = p_workspace;
    UPDATE allocations SET reversal_of = NULL WHERE workspace_id = p_workspace;
    DELETE FROM allocations WHERE workspace_id = p_workspace;
    DELETE FROM match_suggestions WHERE workspace_id = p_workspace;
    UPDATE import_rows SET transaction_id = NULL WHERE workspace_id = p_workspace;
    UPDATE ledger_lines SET transaction_id = NULL WHERE workspace_id = p_workspace;
    UPDATE ledger_entries SET reversal_of = NULL WHERE workspace_id = p_workspace;
    DELETE FROM ledger_lines WHERE workspace_id = p_workspace;
    DELETE FROM ledger_entries WHERE workspace_id = p_workspace;
    DELETE FROM import_rows WHERE workspace_id = p_workspace;
    DELETE FROM transactions WHERE workspace_id = p_workspace;
    DELETE FROM import_batches WHERE workspace_id = p_workspace;
    DELETE FROM source_accounts WHERE workspace_id = p_workspace;
    DELETE FROM credit_notes WHERE workspace_id = p_workspace;
    DELETE FROM invoice_public_tokens WHERE workspace_id = p_workspace;
    DELETE FROM invoice_lines WHERE workspace_id = p_workspace;
    DELETE FROM invoices WHERE workspace_id = p_workspace;
    DELETE FROM invoice_counters WHERE workspace_id = p_workspace;
    DELETE FROM customer_aliases WHERE workspace_id = p_workspace;
    DELETE FROM customers WHERE workspace_id = p_workspace;
    DELETE FROM idempotency_keys WHERE workspace_id = p_workspace;
    DELETE FROM jobs WHERE workspace_id = p_workspace;
END;
$$;

REVOKE ALL ON FUNCTION delete_workspace_financial_data(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION delete_workspace_financial_data(uuid) TO recon_app;

DROP FUNCTION public_invoice_by_token(bytea);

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
    lines jsonb,
    data_origin text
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
        ),
        i.data_origin
    FROM invoice_public_tokens t
    JOIN invoices i ON i.id = t.invoice_id
    JOIN workspaces w ON w.id = i.workspace_id
    JOIN customers c ON c.id = i.customer_id
    WHERE t.token_hash = p_hash
      AND t.revoked_at IS NULL
      AND i.status = 'issued'
      AND i.number IS NOT NULL;
$$;

REVOKE ALL ON FUNCTION public_invoice_by_token(bytea) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION public_invoice_by_token(bytea) TO recon_app;
