CREATE TABLE IF NOT EXISTS jobs (
 id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 job_type TEXT NOT NULL,
 payload JSONB NOT NULL,
 status TEXT NOT NULL CHECK (status IN ('queued','processed','failed')),
 created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_jobs_created_at ON jobs (created_at DESC);
CREATE INDEX IF NOT EXISTS idx_jobs_type_created_at ON jobs (job_type, created_at DESC);
