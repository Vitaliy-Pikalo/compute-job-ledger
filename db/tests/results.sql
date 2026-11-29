\set ON_ERROR_STOP on
BEGIN;
CREATE ROLE result_worker;
GRANT EXECUTE ON FUNCTION public.accept_result(bigint,integer) TO result_worker;
CREATE FUNCTION public.check_result(ok boolean) RETURNS void LANGUAGE plpgsql AS $$
BEGIN
    IF ok IS DISTINCT FROM true THEN RAISE EXCEPTION 'unexpected completion outcome'; END IF;
END $$;

SELECT * FROM public.start_attempt() \gset old_
UPDATE public.jobs SET lease_expires_at = clock_timestamp() WHERE id = :old_job_id;
SELECT public.check_result(NOT public.accept_result(:old_attempt_id, 5));
SELECT * FROM public.start_attempt() \gset live_
SELECT public.check_result(NOT public.accept_result(:old_attempt_id, 5));
SET SESSION AUTHORIZATION result_worker;
SELECT public.check_result(NOT public.accept_result(:live_attempt_id, 5));
RESET SESSION AUTHORIZATION;
SELECT public.check_result(NOT public.accept_result(:live_attempt_id, :live_trials + 1));
SAVEPOINT before_accept;
SELECT public.check_result(public.accept_result(:live_attempt_id, 5));
ROLLBACK TO before_accept;
SELECT public.check_result(accepted_at IS NULL AND lease_token IS NOT NULL)
FROM public.jobs WHERE id = :live_job_id;
SELECT public.check_result(public.accept_result(:live_attempt_id, 5));
SELECT accepted_at FROM public.jobs WHERE id = :live_job_id \gset first_
SELECT public.check_result(public.accept_result(:live_attempt_id, 5));
SELECT public.check_result(NOT public.accept_result(:live_attempt_id, 6));
SELECT public.check_result(NOT public.accept_result(:old_attempt_id, 5));
SELECT public.check_result(accepted_attempt_id = :live_attempt_id AND losses = 5
    AND accepted_at = :'first_accepted_at' AND lease_token IS NULL)
FROM public.jobs WHERE id = :live_job_id;
SELECT public.check_result(NOT EXISTS (SELECT FROM public.claim_job()));
ROLLBACK;
