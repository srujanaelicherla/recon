-- API keys, a notification outbox, and webhook URLs.
-- Reminders are stored. Nothing in this migration opens a network connection.

CREATE TABLE api_keys (
    id uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspaces (id),
    user_id uuid NOT NULL REFERENCES users (id),
    name text NOT NULL,
    key_prefix text NOT NULL,
    key_hash bytea NOT NULL,
    revoked_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT api_keys_name CHECK (char_length(name) BETWEEN 1 AND 80),
    CONSTRAINT api_keys_prefix CHECK (char_length(key_prefix) BETWEEN 8 AND 16),
    CONSTRAINT api_keys_hash_unique UNIQUE (key_hash)
);

CREATE TABLE webhooks (
    id uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspaces (id),
    url text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT webhooks_url CHECK (char_length(url) BETWEEN 8 AND 300),
    CONSTRAINT webhooks_one UNIQUE (workspace_id)
);

CREATE TABLE notification_outbox (
    id uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspaces (id),
    kind text NOT NULL,
    payload jsonb NOT NULL,
    status text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT notification_outbox_kind CHECK (kind IN ('reminder', 'webhook')),
    CONSTRAINT notification_outbox_payload CHECK (jsonb_typeof(payload) = 'object'),
    CONSTRAINT notification_outbox_status CHECK (status IN ('stored', 'delivered', 'failed'))
);

CREATE FUNCTION api_key_lookup(p_hash bytea)
RETURNS TABLE (key_id uuid, workspace_id uuid, user_id uuid)
LANGUAGE sql
STABLE
SECURITY DEFINER
SET search_path = public
AS $$
    SELECT id, workspace_id, user_id
    FROM api_keys
    WHERE key_hash = p_hash AND revoked_at IS NULL;
$$;

REVOKE ALL ON FUNCTION api_key_lookup(bytea) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION api_key_lookup(bytea) TO recon_app;

GRANT SELECT, INSERT, UPDATE ON api_keys TO recon_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON webhooks TO recon_app;
GRANT SELECT, INSERT, UPDATE ON notification_outbox TO recon_app;

ALTER TABLE api_keys ENABLE ROW LEVEL SECURITY;
ALTER TABLE api_keys FORCE ROW LEVEL SECURITY;
ALTER TABLE webhooks ENABLE ROW LEVEL SECURITY;
ALTER TABLE webhooks FORCE ROW LEVEL SECURITY;
ALTER TABLE notification_outbox ENABLE ROW LEVEL SECURITY;
ALTER TABLE notification_outbox FORCE ROW LEVEL SECURITY;

CREATE POLICY api_keys_select ON api_keys
    FOR SELECT TO recon_app
    USING (workspace_id IN (SELECT app_visible_workspace_ids()));
CREATE POLICY api_keys_insert ON api_keys
    FOR INSERT TO recon_app
    WITH CHECK (app_workspace_role(workspace_id) = 'owner');
CREATE POLICY api_keys_update ON api_keys
    FOR UPDATE TO recon_app
    USING (app_workspace_role(workspace_id) = 'owner')
    WITH CHECK (app_workspace_role(workspace_id) = 'owner');

CREATE POLICY webhooks_select ON webhooks
    FOR SELECT TO recon_app
    USING (workspace_id IN (SELECT app_visible_workspace_ids()));
CREATE POLICY webhooks_write ON webhooks
    FOR ALL TO recon_app
    USING (app_workspace_role(workspace_id) IN ('owner', 'administrator'))
    WITH CHECK (app_workspace_role(workspace_id) IN ('owner', 'administrator'));

CREATE POLICY notification_outbox_select ON notification_outbox
    FOR SELECT TO recon_app
    USING (workspace_id IN (SELECT app_visible_workspace_ids()));
CREATE POLICY notification_outbox_insert ON notification_outbox
    FOR INSERT TO recon_app
    WITH CHECK (app_workspace_role(workspace_id) IN ('owner', 'administrator', 'accountant'));
CREATE POLICY notification_outbox_update ON notification_outbox
    FOR UPDATE TO recon_app
    USING (app_workspace_role(workspace_id) IN ('owner', 'administrator', 'accountant'))
    WITH CHECK (app_workspace_role(workspace_id) IN ('owner', 'administrator', 'accountant'));
