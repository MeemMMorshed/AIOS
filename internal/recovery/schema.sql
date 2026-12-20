CREATE TABLE IF NOT EXISTS aios_recovery_schema (version integer PRIMARY KEY);
INSERT INTO aios_recovery_schema VALUES (1) ON CONFLICT DO NOTHING;

CREATE TABLE IF NOT EXISTS aios_durable_runs (
 id text PRIMARY KEY,
 program text NOT NULL,
 code_version text NOT NULL,
 state text NOT NULL CHECK (state IN ('Created','Ready','Running','Waiting','Suspended','Completed','Failed','Cancelled')),
 lease_until timestamptz NOT NULL,
 document jsonb NOT NULL,
 updated_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX IF NOT EXISTS aios_durable_claim ON aios_durable_runs(program,code_version,state,updated_at);
CREATE TABLE IF NOT EXISTS aios_operations (
 run_id text NOT NULL REFERENCES aios_durable_runs(id),
 step bigint NOT NULL CHECK (step >= 0),
 document jsonb NOT NULL,
 PRIMARY KEY(run_id,step)
);
CREATE TABLE IF NOT EXISTS aios_durable_events (
 run_id text NOT NULL REFERENCES aios_durable_runs(id),
 version bigint NOT NULL,
 at timestamptz NOT NULL DEFAULT clock_timestamp(),
 state text NOT NULL,
 action text NOT NULL,
 generation bigint NOT NULL,
 PRIMARY KEY(run_id,version)
);
