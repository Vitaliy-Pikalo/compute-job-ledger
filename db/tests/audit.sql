\set ON_ERROR_STOP on
BEGIN;
DO $$
BEGIN
    IF encode(public.audit_hash_v1(decode(repeat('00',32),'hex'),1,42,'worker','jobs',
        'UPDATE',NULL,chr(233)||chr(10)||'|'),'hex') <>
        '65ab5e345aaccedc102c9d7c768bceebb9bc7b6466c578e0237fe9f4511b53b2' THEN
        RAISE EXCEPTION 'v1 encoding differs from fixed SHA-256 vector';
    END IF;
END $$;
CREATE TEMP TABLE initial_head AS SELECT * FROM public.audit_head;
SAVEPOINT fixture;
INSERT INTO public.callers(login,role) VALUES ('audit-fixture','viewer');
UPDATE public.callers SET role='researcher' WHERE login='audit-fixture';
DELETE FROM public.callers WHERE login='audit-fixture';
DO $$
DECLARE start_seq bigint := (SELECT seq FROM initial_head);
BEGIN
    IF (SELECT count(*) FROM public.audit_events WHERE seq > start_seq AND actor=session_user
        AND relation_name='callers') <> 3 OR NOT EXISTS (
        SELECT FROM public.audit_events WHERE seq=start_seq+2 AND operation='UPDATE'
        AND before_row::jsonb->>'role'='viewer' AND after_row::jsonb->>'role'='researcher') THEN
        RAISE EXCEPTION 'missing caller history';
    END IF;
END $$;
ROLLBACK TO fixture;
DO $$
BEGIN
    IF EXISTS (SELECT seq,hash FROM public.audit_head EXCEPT SELECT seq,hash FROM initial_head)
        OR EXISTS (SELECT FROM public.audit_events WHERE seq > (SELECT seq FROM initial_head)) THEN
        RAISE EXCEPTION 'rollback left an audit record';
    END IF;
END $$;
ALTER TABLE public.audit_events ADD CHECK (relation_name <> 'callers') NOT VALID;
DO $$
BEGIN
    BEGIN
        INSERT INTO public.callers(login,role) VALUES ('audit-fixture','viewer');
        RAISE EXCEPTION 'mutation survived a refused audit append';
    EXCEPTION WHEN check_violation THEN NULL;
    END;
    IF EXISTS (SELECT FROM public.callers WHERE login='audit-fixture') THEN
        RAISE EXCEPTION 'fixture survived failed append';
    END IF;
END $$;
ROLLBACK;
