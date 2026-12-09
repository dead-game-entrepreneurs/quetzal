-- Quetzal's persistent state. Accounts are shared by every title; each
-- title (tenant) keeps its own state documents and private keys.

CREATE TABLE accounts (
    pid          bigint PRIMARY KEY CHECK (pid >= 1000 AND pid < 4294967295),
    name         text NOT NULL,                             -- display spelling
    name_key     text COLLATE "C" NOT NULL UNIQUE,          -- lower-cased name
    initial_hash bytea NOT NULL CHECK (octet_length(initial_hash) = 16), -- signup hash, never a password
    contact      text NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);

-- Each title's public and private account data records (AnyDataHolder).
CREATE TABLE account_records (
    pid          bigint NOT NULL REFERENCES accounts(pid),
    title        text NOT NULL,
    public_type  text NOT NULL,
    public_data  bytea NOT NULL,
    private_type text NOT NULL,
    private_data bytea NOT NULL,
    updated_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (pid, title)
);

-- The next PID to issue. Exactly one row.
CREATE TABLE account_sequence (
    id       smallint PRIMARY KEY CHECK (id = 1),
    next_pid bigint NOT NULL CHECK (next_pid >= 1000)
);
INSERT INTO account_sequence (id, next_pid) VALUES (1, 1000);

-- A title's state documents (25 to Life's community, Snowblind's clans, TDU's
-- title data, ...), stored byte-for-byte as the title validates them.
CREATE TABLE tenant_documents (
    tenant     text NOT NULL,
    name       text NOT NULL,
    data       bytea NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant, name)
);

-- A title's private keys (its service principal key, TDU's peer key).
CREATE TABLE tenant_keys (
    tenant     text NOT NULL,
    name       text NOT NULL,
    key        bytea NOT NULL CHECK (octet_length(key) = 16),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant, name)
);
