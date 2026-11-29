\set ON_ERROR_STOP on
BEGIN;
SELECT pg_advisory_xact_lock(734211, 1);
SELECT NOT EXISTS (
    SELECT FROM public.schema_migrations WHERE version = 7
) AS apply_v7 \gset
\if :apply_v7
ALTER TABLE public.job_attempts ADD UNIQUE (job_id, id);
ALTER TABLE public.jobs
    ADD COLUMN accepted_attempt_id bigint,
    ADD COLUMN losses integer,
    ADD COLUMN accepted_at timestamptz,
    ADD FOREIGN KEY (id, accepted_attempt_id) REFERENCES public.job_attempts(job_id, id),
    ADD CHECK (num_nonnulls(accepted_attempt_id, losses, accepted_at) IN (0, 3)),
    ADD CHECK (losses BETWEEN 0 AND trials),
    ADD CHECK (accepted_attempt_id IS NULL OR lease_token IS NULL);

CREATE OR REPLACE FUNCTION public.claim_job()
RETURNS TABLE(job_id bigint, seed bigint, trials integer, token uuid, expires_at timestamptz)
LANGUAGE sql VOLATILE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
    WITH candidate AS (
        SELECT q.id FROM public.jobs q
        WHERE q.accepted_attempt_id IS NULL
          AND (q.lease_token IS NULL OR q.lease_expires_at <= statement_timestamp())
        ORDER BY q.id
        LIMIT 1 FOR UPDATE SKIP LOCKED
    )
    UPDATE public.jobs j
    SET lease_owner = session_user, lease_token = gen_random_uuid(),
        lease_expires_at = clock_timestamp() + interval '60 seconds'
    FROM candidate
    WHERE j.id = candidate.id
    RETURNING j.id, j.seed, j.trials, j.lease_token, j.lease_expires_at;
$$;

CREATE FUNCTION public.accept_result(p_attempt_id bigint, p_losses integer)
RETURNS boolean
LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
DECLARE
    attempt public.job_attempts%ROWTYPE;
    job public.jobs%ROWTYPE;
    checked_at timestamptz;
BEGIN
    SELECT * INTO attempt FROM public.job_attempts WHERE id = p_attempt_id AND worker = session_user;
    IF NOT FOUND OR p_losses IS NULL THEN
        RETURN false;
    END IF;
    SELECT * INTO STRICT job FROM public.jobs WHERE id = attempt.job_id FOR UPDATE;
    IF job.accepted_attempt_id IS NOT NULL THEN
        RETURN job.accepted_attempt_id = attempt.id AND job.losses = p_losses;
    END IF;
    checked_at := clock_timestamp();
    IF job.lease_owner IS DISTINCT FROM session_user OR job.lease_token IS DISTINCT FROM attempt.lease_token
       OR job.lease_expires_at <= checked_at OR p_losses NOT BETWEEN 0 AND job.trials THEN
        RETURN false;
    END IF;
    UPDATE public.jobs SET accepted_attempt_id = attempt.id, losses = p_losses, accepted_at = checked_at,
        lease_owner = NULL, lease_token = NULL, lease_expires_at = NULL WHERE id = job.id;
    RETURN true;
END $$;
REVOKE ALL ON FUNCTION public.accept_result(bigint,integer) FROM PUBLIC;
INSERT INTO public.schema_migrations(version) VALUES (7);
\endif
COMMIT;
