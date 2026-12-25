CREATE TABLE IF NOT EXISTS sources_ops_holds (
    account_id bigint PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
    subsystem text NOT NULL,
    owner_id bigint NOT NULL,
    account_version timestamptz NOT NULL
);
