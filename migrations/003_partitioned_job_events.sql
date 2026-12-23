CREATE TABLE IF NOT EXISTS job_events (
 id BIGINT GENERATED ALWAYS AS IDENTITY,
 job_id BIGINT NOT NULL,
 job_type TEXT NOT NULL,
 payload JSONB NOT NULL,
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 PRIMARY KEY (id, created_at)
) PARTITION BY RANGE (created_at);
CREATE TABLE IF NOT EXISTS job_events_default PARTITION OF job_events DEFAULT;
CREATE INDEX IF NOT EXISTS idx_job_events_created_at ON job_events (created_at DESC);
CREATE INDEX IF NOT EXISTS idx_job_events_type_created_at ON job_events (job_type, created_at DESC);
