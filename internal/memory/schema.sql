CREATE TABLE IF NOT EXISTS aios_memory (
 owner text NOT NULL,
 namespace text NOT NULL,
 id text NOT NULL,
 run_id text NOT NULL,
 kind text NOT NULL CHECK (kind IN ('working','episodic')),
 schema_version integer NOT NULL CHECK (schema_version = 1),
 revision bigint NOT NULL CHECK (revision > 0),
 payload text NOT NULL,
 readers jsonb NOT NULL DEFAULT '[]',
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 expires_at timestamptz,
 PRIMARY KEY (owner, namespace, id)
);
