CREATE TABLE IF NOT EXISTS aios_workflows (
 root_id text PRIMARY KEY REFERENCES aios_durable_runs(id) ON DELETE CASCADE,
 policy jsonb NOT NULL,
 descendants integer NOT NULL DEFAULT 0,
 outstanding integer NOT NULL DEFAULT 0,
 messages integer NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS aios_delegations (
 parent_id text NOT NULL REFERENCES aios_durable_runs(id) ON DELETE CASCADE,
 request_id text NOT NULL,
 child_id text NOT NULL UNIQUE REFERENCES aios_durable_runs(id) ON DELETE CASCADE,
 root_id text NOT NULL REFERENCES aios_workflows(root_id) ON DELETE CASCADE,
 request jsonb NOT NULL,
 settled boolean NOT NULL DEFAULT false,
 PRIMARY KEY(parent_id,request_id)
);
CREATE TABLE IF NOT EXISTS aios_routes (
 sender text NOT NULL REFERENCES aios_durable_runs(id) ON DELETE CASCADE,
 recipient text NOT NULL REFERENCES aios_durable_runs(id) ON DELETE CASCADE,
 PRIMARY KEY(sender,recipient)
);
CREATE TABLE IF NOT EXISTS aios_messages (
 sender text NOT NULL REFERENCES aios_durable_runs(id) ON DELETE CASCADE,
 id text NOT NULL,
 recipient text NOT NULL REFERENCES aios_durable_runs(id) ON DELETE CASCADE,
 root_id text NOT NULL REFERENCES aios_workflows(root_id) ON DELETE CASCADE,
 message jsonb NOT NULL,
 state text NOT NULL CHECK(state IN ('accepted','delivered','acknowledged','expired','rejected')),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 expires_at timestamptz NOT NULL,
 system boolean NOT NULL DEFAULT false,
 PRIMARY KEY(sender,id)
);
CREATE INDEX IF NOT EXISTS aios_mailbox ON aios_messages(recipient,state,created_at);
CREATE INDEX IF NOT EXISTS aios_outbox ON aios_messages(state,created_at);
INSERT INTO aios_recovery_schema VALUES(2) ON CONFLICT DO NOTHING;
