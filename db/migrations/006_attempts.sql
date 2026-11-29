\set ON_ERROR_STOP on
BEGIN;
SELECT pg_advisory_xact_lock(734211, 1);
SELECT NOT EXISTS (
    SELECT FROM public.schema_migrations WHERE version = 6
) AS apply_v6 \gset
\if :apply_v6
CREATE TABLE public.job_attempts (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    job_id bigint NOT NULL REFERENCES public.jobs(id),
    worker name NOT NULL,
    lease_token uuid NOT NULL UNIQUE,
    started_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

CREATE FUNCTION public.start_attempt()
RETURNS TABLE(attempt_id bigint, job_id bigint, seed bigint, trials integer)
LANGUAGE sql VOLATILE SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
    WITH claimed AS MATERIALIZED (
        SELECT * FROM public.claim_job()
    ), started AS (
        INSERT INTO public.job_attempts(job_id, worker, lease_token)
        SELECT c.job_id, session_user, c.token FROM claimed c
        RETURNING id, lease_token
    )
    SELECT s.id, c.job_id, c.seed, c.trials
    FROM started s JOIN claimed c ON c.token = s.lease_token;
$$;
REVOKE ALL ON FUNCTION public.start_attempt() FROM PUBLIC;
INSERT INTO public.schema_migrations(version) VALUES (6);
\endif
COMMIT;
