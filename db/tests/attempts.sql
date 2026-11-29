\set ON_ERROR_STOP on
BEGIN;
CREATE ROLE attempt_worker;
GRANT EXECUTE ON FUNCTION public.start_attempt() TO attempt_worker;
SET SESSION AUTHORIZATION attempt_worker;
SELECT * FROM public.start_attempt() \gset first_
RESET SESSION AUTHORIZATION;
DO $$
BEGIN
    IF EXISTS (SELECT FROM public.start_attempt()) THEN
        RAISE EXCEPTION 'started second attempt during live lease';
    END IF;
END $$;
UPDATE public.jobs SET lease_expires_at = clock_timestamp() - interval '1 second'
WHERE id = :first_job_id;
SELECT * FROM public.start_attempt() \gset next_
DO $$
BEGIN
    IF (SELECT count(*) FROM public.job_attempts) <> 2
        OR (SELECT count(DISTINCT job_id) FROM public.job_attempts) <> 1
        OR (SELECT count(*) FROM public.job_attempts WHERE worker = 'attempt_worker') <> 1
        OR NOT EXISTS (SELECT FROM public.jobs j JOIN public.job_attempts a
            ON (a.job_id,a.worker,a.lease_token) = (j.id,j.lease_owner,j.lease_token)
            WHERE a.worker = session_user) THEN
        RAISE EXCEPTION 'attempt history or lease attribution incorrect';
    END IF;
END $$;
ROLLBACK;
