\set ON_ERROR_STOP on
-- Run after the integration workload, including concurrent writes.
DO $$
DECLARE
    genesis bytea := decode(repeat('00',32),'hex');
BEGIN
    IF EXISTS (
        SELECT FROM (
            SELECT e.*, row_number() OVER (ORDER BY seq) AS expected_seq,
                lag(event_hash,1,genesis) OVER (ORDER BY seq) AS expected_prev
            FROM public.audit_events e
        ) chain WHERE seq <> expected_seq OR previous_hash <> expected_prev
            OR event_hash <> public.audit_hash_v1(previous_hash,seq,recorded_us,actor,
                relation_name,operation,before_row,after_row)
    ) OR NOT EXISTS (
        SELECT FROM public.audit_head h JOIN public.audit_events e
            ON e.seq=h.seq AND e.event_hash=h.hash
        WHERE h.seq=(SELECT count(*) FROM public.audit_events)
    ) THEN RAISE EXCEPTION 'gap, fork, digest mismatch or incorrect chain head'; END IF;

    IF NOT EXISTS (SELECT FROM public.audit_events WHERE relation_name='submission_decisions'
        AND actor='viewer' AND after_row::jsonb->>'outcome'='denied')
    OR NOT EXISTS (SELECT FROM public.audit_events WHERE relation_name='job_attempts'
        AND actor='worker_a' AND after_row::jsonb->>'lease_token_sha256' IS NOT NULL)
    OR NOT EXISTS (SELECT FROM public.audit_events WHERE relation_name='jobs'
        AND actor='worker_a' AND after_row::jsonb->>'accepted_attempt_id' IS NOT NULL)
    OR EXISTS (SELECT FROM public.audit_events WHERE after_row::jsonb ? 'lease_token'
        OR before_row::jsonb ? 'lease_token') THEN
        RAISE EXCEPTION 'unexpected lifecycle coverage or unredacted token';
    END IF;
    IF has_table_privilege('worker_a','public.audit_events','INSERT,UPDATE,DELETE')
        OR has_table_privilege('researcher','public.audit_head','UPDATE')
        OR has_function_privilege('viewer','public.record_audit_event()','EXECUTE') THEN
        RAISE EXCEPTION 'unexpected caller access to chain writes';
    END IF;
END $$;
