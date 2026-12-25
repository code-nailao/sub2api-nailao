-- Local site catalog and classification. Existing accounts and wallet records
-- are used as references and continue to be managed by their own services.
CREATE TABLE IF NOT EXISTS sources_ops_sites (
    id BIGSERIAL PRIMARY KEY,
    origin TEXT NOT NULL UNIQUE,
    name TEXT NOT NULL,
    category TEXT NOT NULL DEFAULT '',
    notes TEXT NOT NULL DEFAULT '',
    state TEXT NOT NULL DEFAULT 'active' CHECK (state IN ('active', 'archived')),
    revision BIGINT NOT NULL DEFAULT 1 CHECK (revision > 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS sources_ops_site_assets (
    kind TEXT NOT NULL CHECK (kind IN ('wallet', 'account')),
    asset_key TEXT NOT NULL,
    site_id BIGINT NOT NULL REFERENCES sources_ops_sites (id) ON DELETE CASCADE,
    PRIMARY KEY (kind, asset_key)
);
CREATE INDEX IF NOT EXISTS sources_ops_site_assets_site_idx
    ON sources_ops_site_assets (site_id, kind, asset_key);

CREATE TABLE IF NOT EXISTS sources_ops_site_notices (
    id BIGSERIAL PRIMARY KEY,
    site_id BIGINT NOT NULL REFERENCES sources_ops_sites (id) ON DELETE CASCADE,
    title TEXT NOT NULL,
    body TEXT NOT NULL,
    revision BIGINT NOT NULL DEFAULT 1 CHECK (revision > 0),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS sources_ops_site_notices_site_idx
    ON sources_ops_site_notices (site_id, updated_at DESC, id DESC);

CREATE TABLE IF NOT EXISTS sources_ops_site_activity (
    id BIGSERIAL PRIMARY KEY,
    site_id BIGINT NOT NULL REFERENCES sources_ops_sites (id) ON DELETE CASCADE,
    action TEXT NOT NULL,
    occurred_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS sources_ops_site_activity_site_idx
    ON sources_ops_site_activity (site_id, id DESC);
