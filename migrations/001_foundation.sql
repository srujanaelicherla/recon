-- Foundation schema: identity, workspaces, audit, and jobs.
-- Financial tables are intentionally absent until later phases.
-- Roles recon_app and recon_worker must exist before this file runs.
-- recon_app is NOSUPERUSER NOBYPASSRLS. Policies key off app.user_id,
-- which the API sets from the verified token inside the transaction.

CREATE TABLE users (
    id uuid PRIMARY KEY,
    email text NOT NULL,
    display_name text NOT NULL,
    password_hash text,
    active_workspace_id uuid,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT users_email_unique UNIQUE (email),
    CONSTRAINT users_email_lowercase CHECK (email = lower(email)),
    CONSTRAINT users_display_name_len CHECK (char_length(display_name) BETWEEN 1 AND 80)
);

CREATE TABLE workspaces (
    id uuid PRIMARY KEY,
    name text NOT NULL,
    business_type text NOT NULL,
    base_currency text NOT NULL DEFAULT 'INR',
    timezone text NOT NULL DEFAULT 'Asia/Kolkata',
    fy_start_month integer NOT NULL DEFAULT 4,
    gstin text,
    invoice_prefix text NOT NULL DEFAULT 'INV',
    payment_instructions text NOT NULL DEFAULT '',
    auto_confirm_strict boolean NOT NULL DEFAULT false,
    file_retention_days integer NOT NULL DEFAULT 30,
    is_demo boolean NOT NULL DEFAULT false,
    data_origin text NOT NULL DEFAULT 'user',
    created_by uuid NOT NULL REFERENCES users (id),
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT workspaces_name_len CHECK (char_length(name) BETWEEN 1 AND 120),
    CONSTRAINT workspaces_business_type CHECK (business_type IN ('freelancer', 'agency', 'startup', 'other')),
    CONSTRAINT workspaces_currency CHECK (base_currency ~ '^[A-Z]{3}$'),
    CONSTRAINT workspaces_fy_month CHECK (fy_start_month BETWEEN 1 AND 12),
    CONSTRAINT workspaces_retention CHECK (file_retention_days BETWEEN 1 AND 365),
    CONSTRAINT workspaces_prefix CHECK (invoice_prefix ~ '^[A-Z0-9-]{1,12}$'),
    CONSTRAINT workspaces_origin CHECK (data_origin IN ('user', 'demo')),
    CONSTRAINT workspaces_instructions_len CHECK (char_length(payment_instructions) <= 2000)
);

ALTER TABLE users
    ADD CONSTRAINT users_active_workspace_fk
    FOREIGN KEY (active_workspace_id) REFERENCES workspaces (id);

CREATE TABLE workspace_members (
    workspace_id uuid NOT NULL REFERENCES workspaces (id),
    user_id uuid NOT NULL REFERENCES users (id),
    role text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, user_id),
    CONSTRAINT workspace_members_role CHECK (role IN ('owner', 'administrator', 'accountant', 'viewer'))
);

CREATE INDEX workspace_members_user_idx ON workspace_members (user_id);

CREATE TABLE sessions (
    id uuid PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    token_hash bytea NOT NULL UNIQUE,
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX sessions_user_idx ON sessions (user_id);

CREATE TABLE audit_events (
    id uuid PRIMARY KEY,
    workspace_id uuid REFERENCES workspaces (id),
    actor_user_id uuid REFERENCES users (id),
    request_id text,
    action text NOT NULL,
    entity_type text NOT NULL,
    entity_id uuid,
    metadata jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT audit_metadata_object CHECK (jsonb_typeof(metadata) = 'object')
);

CREATE INDEX audit_events_workspace_idx ON audit_events (workspace_id, created_at DESC);

CREATE TABLE jobs (
    id uuid PRIMARY KEY,
    workspace_id uuid REFERENCES workspaces (id),
    kind text NOT NULL,
    idempotency_key text NOT NULL,
    payload jsonb NOT NULL DEFAULT '{}'::jsonb,
    status text NOT NULL,
    attempts integer NOT NULL DEFAULT 0,
    max_attempts integer NOT NULL DEFAULT 8,
    run_at timestamptz NOT NULL DEFAULT now(),
    locked_by text,
    locked_until timestamptz,
    last_error text,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT jobs_status CHECK (status IN ('pending', 'running', 'succeeded', 'failed', 'dead')),
    CONSTRAINT jobs_attempts CHECK (attempts >= 0 AND max_attempts BETWEEN 1 AND 20),
    CONSTRAINT jobs_payload_object CHECK (jsonb_typeof(payload) = 'object'),
    CONSTRAINT jobs_idempotency_unique UNIQUE (kind, idempotency_key)
);

CREATE INDEX jobs_claim_idx ON jobs (run_at, id)
    WHERE status IN ('pending', 'failed', 'running');

-- Session user id comes from the verified token. Invalid values yield no rows.
CREATE FUNCTION app_current_user_id() RETURNS uuid
LANGUAGE plpgsql
STABLE
AS $$
DECLARE
    raw text;
BEGIN
    raw := current_setting('app.user_id', true);
    IF raw IS NULL OR raw = '' THEN
        RETURN NULL;
    END IF;
    RETURN raw::uuid;
EXCEPTION
    WHEN invalid_text_representation THEN
        RETURN NULL;
END;
$$;

CREATE FUNCTION app_visible_workspace_ids() RETURNS SETOF uuid
LANGUAGE sql
STABLE
SECURITY DEFINER
SET search_path = public
AS $$
    SELECT workspace_id
    FROM workspace_members
    WHERE user_id = app_current_user_id();
$$;

CREATE FUNCTION app_workspace_role(wid uuid) RETURNS text
LANGUAGE sql
STABLE
SECURITY DEFINER
SET search_path = public
AS $$
    SELECT role
    FROM workspace_members
    WHERE workspace_id = wid
      AND user_id = app_current_user_id();
$$;

CREATE FUNCTION app_workspace_other_member_count(wid uuid) RETURNS bigint
LANGUAGE sql
STABLE
SECURITY DEFINER
SET search_path = public
AS $$
    SELECT count(*)
    FROM workspace_members
    WHERE workspace_id = wid
      AND user_id IS DISTINCT FROM app_current_user_id();
$$;

CREATE FUNCTION app_workspace_created_by(wid uuid) RETURNS uuid
LANGUAGE sql
STABLE
SECURITY DEFINER
SET search_path = public
AS $$
    SELECT created_by FROM workspaces WHERE id = wid;
$$;

-- Pre-authentication lookups. The caller does not yet have app.user_id.
CREATE FUNCTION auth_insert_user(p_id uuid, p_email text, p_display_name text, p_password_hash text)
RETURNS void
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public
AS $$
BEGIN
    INSERT INTO users (id, email, display_name, password_hash)
    VALUES (p_id, p_email, p_display_name, p_password_hash);
END;
$$;

CREATE FUNCTION auth_user_by_email(p_email text)
RETURNS TABLE (id uuid, email text, display_name text, password_hash text)
LANGUAGE sql
STABLE
SECURITY DEFINER
SET search_path = public
AS $$
    SELECT id, email, display_name, password_hash
    FROM users
    WHERE email = p_email;
$$;

CREATE FUNCTION auth_update_password(p_user_id uuid, p_password_hash text)
RETURNS void
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public
AS $$
BEGIN
    UPDATE users SET password_hash = p_password_hash WHERE id = p_user_id;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'user not found' USING ERRCODE = 'P0002';
    END IF;
END;
$$;

CREATE FUNCTION auth_session_by_hash(p_hash bytea)
RETURNS TABLE (id uuid, user_id uuid, expires_at timestamptz, revoked_at timestamptz)
LANGUAGE sql
STABLE
SECURITY DEFINER
SET search_path = public
AS $$
    SELECT id, user_id, expires_at, revoked_at
    FROM sessions
    WHERE token_hash = p_hash;
$$;

REVOKE ALL ON FUNCTION app_current_user_id() FROM PUBLIC;
REVOKE ALL ON FUNCTION app_visible_workspace_ids() FROM PUBLIC;
REVOKE ALL ON FUNCTION app_workspace_role(wid uuid) FROM PUBLIC;
REVOKE ALL ON FUNCTION app_workspace_other_member_count(wid uuid) FROM PUBLIC;
REVOKE ALL ON FUNCTION app_workspace_created_by(wid uuid) FROM PUBLIC;
REVOKE ALL ON FUNCTION auth_insert_user(uuid, text, text, text) FROM PUBLIC;
REVOKE ALL ON FUNCTION auth_user_by_email(text) FROM PUBLIC;
REVOKE ALL ON FUNCTION auth_update_password(uuid, text) FROM PUBLIC;
REVOKE ALL ON FUNCTION auth_session_by_hash(bytea) FROM PUBLIC;

GRANT EXECUTE ON FUNCTION app_current_user_id() TO recon_app;
GRANT EXECUTE ON FUNCTION app_visible_workspace_ids() TO recon_app;
GRANT EXECUTE ON FUNCTION app_workspace_role(uuid) TO recon_app;
GRANT EXECUTE ON FUNCTION app_workspace_other_member_count(uuid) TO recon_app;
GRANT EXECUTE ON FUNCTION app_workspace_created_by(uuid) TO recon_app;
GRANT EXECUTE ON FUNCTION auth_insert_user(uuid, text, text, text) TO recon_app;
GRANT EXECUTE ON FUNCTION auth_user_by_email(text) TO recon_app;
GRANT EXECUTE ON FUNCTION auth_update_password(uuid, text) TO recon_app;
GRANT EXECUTE ON FUNCTION auth_session_by_hash(bytea) TO recon_app;

GRANT USAGE ON SCHEMA public TO recon_app, recon_worker;

GRANT SELECT (id, email, display_name, active_workspace_id, created_at) ON users TO recon_app;
GRANT UPDATE (display_name, active_workspace_id) ON users TO recon_app;

GRANT SELECT ON workspaces TO recon_app;
GRANT INSERT ON workspaces TO recon_app;
GRANT UPDATE (
    name,
    business_type,
    base_currency,
    timezone,
    fy_start_month,
    gstin,
    invoice_prefix,
    payment_instructions,
    auto_confirm_strict,
    file_retention_days
) ON workspaces TO recon_app;

GRANT SELECT, INSERT ON workspace_members TO recon_app;
GRANT UPDATE (role) ON workspace_members TO recon_app;

GRANT SELECT (id, user_id, expires_at, revoked_at, created_at) ON sessions TO recon_app;
GRANT INSERT (id, user_id, token_hash, expires_at, created_at) ON sessions TO recon_app;
GRANT UPDATE (revoked_at) ON sessions TO recon_app;

GRANT SELECT, INSERT ON audit_events TO recon_app;
GRANT SELECT, INSERT ON jobs TO recon_app;
GRANT SELECT, UPDATE ON jobs TO recon_worker;

ALTER TABLE users ENABLE ROW LEVEL SECURITY;
ALTER TABLE users FORCE ROW LEVEL SECURITY;
ALTER TABLE workspaces ENABLE ROW LEVEL SECURITY;
ALTER TABLE workspaces FORCE ROW LEVEL SECURITY;
ALTER TABLE workspace_members ENABLE ROW LEVEL SECURITY;
ALTER TABLE workspace_members FORCE ROW LEVEL SECURITY;
ALTER TABLE sessions ENABLE ROW LEVEL SECURITY;
ALTER TABLE sessions FORCE ROW LEVEL SECURITY;
ALTER TABLE audit_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE audit_events FORCE ROW LEVEL SECURITY;
ALTER TABLE jobs ENABLE ROW LEVEL SECURITY;
ALTER TABLE jobs FORCE ROW LEVEL SECURITY;

CREATE POLICY users_select_self ON users
    FOR SELECT TO recon_app
    USING (
        id = app_current_user_id()
        OR id IN (
            SELECT m.user_id
            FROM workspace_members m
            WHERE m.workspace_id IN (SELECT app_visible_workspace_ids())
        )
    );

CREATE POLICY users_update_self ON users
    FOR UPDATE TO recon_app
    USING (id = app_current_user_id())
    WITH CHECK (
        id = app_current_user_id()
        AND (
            active_workspace_id IS NULL
            OR active_workspace_id IN (SELECT app_visible_workspace_ids())
        )
    );

-- created_by keeps INSERT ... RETURNING visible before the membership row exists.
-- Membership removal is not implemented. When it is, drop this branch.
CREATE POLICY workspaces_select ON workspaces
    FOR SELECT TO recon_app
    USING (
        id IN (SELECT app_visible_workspace_ids())
        OR created_by = app_current_user_id()
    );

CREATE POLICY workspaces_insert ON workspaces
    FOR INSERT TO recon_app
    WITH CHECK (created_by = app_current_user_id());

CREATE POLICY workspaces_update ON workspaces
    FOR UPDATE TO recon_app
    USING (app_workspace_role(id) IN ('owner', 'administrator'))
    WITH CHECK (app_workspace_role(id) IN ('owner', 'administrator'));

CREATE POLICY workspace_members_select ON workspace_members
    FOR SELECT TO recon_app
    USING (
        user_id = app_current_user_id()
        OR workspace_id IN (SELECT app_visible_workspace_ids())
    );

CREATE POLICY workspace_members_insert ON workspace_members
    FOR INSERT TO recon_app
    WITH CHECK (
        (
            user_id = app_current_user_id()
            AND role = 'owner'
            AND app_workspace_created_by(workspace_id) = app_current_user_id()
            AND app_workspace_other_member_count(workspace_id) = 0
        )
        OR (
            app_workspace_role(workspace_id) = 'owner'
            AND user_id <> app_current_user_id()
            AND role IN ('administrator', 'accountant', 'viewer')
        )
    );

CREATE POLICY workspace_members_update ON workspace_members
    FOR UPDATE TO recon_app
    USING (app_workspace_role(workspace_id) = 'owner' AND user_id <> app_current_user_id())
    WITH CHECK (
        app_workspace_role(workspace_id) = 'owner'
        AND user_id <> app_current_user_id()
        AND role IN ('administrator', 'accountant', 'viewer')
    );

CREATE POLICY sessions_select_self ON sessions
    FOR SELECT TO recon_app
    USING (user_id = app_current_user_id());

CREATE POLICY sessions_insert_self ON sessions
    FOR INSERT TO recon_app
    WITH CHECK (user_id = app_current_user_id());

CREATE POLICY sessions_update_self ON sessions
    FOR UPDATE TO recon_app
    USING (user_id = app_current_user_id())
    WITH CHECK (user_id = app_current_user_id());

CREATE POLICY audit_select ON audit_events
    FOR SELECT TO recon_app
    USING (
        workspace_id IN (SELECT app_visible_workspace_ids())
        OR (workspace_id IS NULL AND actor_user_id = app_current_user_id())
    );

CREATE POLICY audit_insert ON audit_events
    FOR INSERT TO recon_app
    WITH CHECK (
        actor_user_id = app_current_user_id()
        AND (
            workspace_id IS NULL
            OR workspace_id IN (SELECT app_visible_workspace_ids())
        )
    );

CREATE POLICY jobs_app_select ON jobs
    FOR SELECT TO recon_app
    USING (workspace_id IN (SELECT app_visible_workspace_ids()));

CREATE POLICY jobs_app_insert ON jobs
    FOR INSERT TO recon_app
    WITH CHECK (
        workspace_id IN (SELECT app_visible_workspace_ids())
        AND status = 'pending'
        AND attempts = 0
    );

CREATE POLICY jobs_worker_all ON jobs
    FOR ALL TO recon_worker
    USING (true)
    WITH CHECK (true);
