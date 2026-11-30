\set ON_ERROR_STOP on
BEGIN;
SELECT pg_advisory_xact_lock(734211, 1);
SELECT NOT EXISTS (SELECT FROM public.schema_migrations WHERE version = 8) AS apply_v8 \gset
\if :apply_v8
CREATE TABLE public.audit_head (
    singleton boolean PRIMARY KEY CHECK (singleton),
    seq bigint NOT NULL CHECK (seq >= 0),
    hash bytea NOT NULL CHECK (octet_length(hash) = 32)
);
INSERT INTO public.audit_head VALUES (true, 0, decode(repeat('00',32),'hex'));
CREATE TABLE public.audit_events (
    seq bigint PRIMARY KEY CHECK (seq > 0),
    recorded_us bigint NOT NULL,
    actor text NOT NULL,
    relation_name text NOT NULL,
    operation text NOT NULL,
    before_row text,
    after_row text,
    previous_hash bytea NOT NULL CHECK (octet_length(previous_hash) = 32),
    event_hash bytea NOT NULL CHECK (octet_length(event_hash) = 32)
);

CREATE FUNCTION public.audit_text_v1(value text) RETURNS bytea
LANGUAGE sql IMMUTABLE SET search_path = pg_catalog, pg_temp AS $$
    SELECT CASE WHEN value IS NULL THEN int4send(-1)
                ELSE int4send(octet_length(bytes)) || bytes END
    FROM (SELECT convert_to(value,'UTF8') AS bytes) encoded;
$$;

CREATE FUNCTION public.audit_hash_v1(prev bytea, n bigint, us bigint, actor text,
    rel text, op text, prior text, following text) RETURNS bytea
LANGUAGE sql IMMUTABLE SET search_path = pg_catalog, pg_temp AS $$
    SELECT sha256(convert_to('compute-job-ledger/audit/v1','UTF8') || prev ||
        int8send(n) || int8send(us) || public.audit_text_v1(actor) ||
        public.audit_text_v1(rel) || public.audit_text_v1(op) ||
        public.audit_text_v1(prior) || public.audit_text_v1(following));
$$;

-- Keep row images readable without putting a reusable lease token in history.
CREATE FUNCTION public.audit_image_v1(row_image jsonb) RETURNS text
LANGUAGE sql IMMUTABLE STRICT SET search_path = pg_catalog, pg_temp AS $$
    SELECT CASE WHEN row_image ? 'lease_token' THEN
        ((row_image - 'lease_token') || jsonb_build_object('lease_token_sha256',
            encode(sha256(convert_to(row_image->>'lease_token','UTF8')),'hex')))::text
        ELSE row_image::text END;
$$;

CREATE FUNCTION public.record_audit_event() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp
SET TimeZone = 'UTC' SET DateStyle = 'ISO, YMD' SET bytea_output = 'hex' AS $$
DECLARE
    head public.audit_head%ROWTYPE;
    e public.audit_events%ROWTYPE;
BEGIN
    SELECT * INTO STRICT head FROM public.audit_head WHERE singleton FOR UPDATE;
    e.seq := head.seq + 1;
    e.recorded_us := (extract(epoch FROM clock_timestamp()) * 1000000)::bigint;
    e.actor := session_user;
    e.relation_name := TG_TABLE_NAME;
    e.operation := TG_OP;
    IF TG_OP <> 'INSERT' THEN e.before_row := public.audit_image_v1(to_jsonb(OLD)); END IF;
    IF TG_OP <> 'DELETE' THEN e.after_row := public.audit_image_v1(to_jsonb(NEW)); END IF;
    e.previous_hash := head.hash;
    e.event_hash := public.audit_hash_v1(head.hash,e.seq,e.recorded_us,e.actor,
        e.relation_name,e.operation,e.before_row,e.after_row);
    INSERT INTO public.audit_events SELECT e.*;
    UPDATE public.audit_head SET seq=e.seq, hash=e.event_hash WHERE singleton;
    RETURN NULL;
END $$;
REVOKE ALL ON FUNCTION public.record_audit_event() FROM PUBLIC;

CREATE TRIGGER audit_jobs AFTER INSERT OR UPDATE OR DELETE ON public.jobs
FOR EACH ROW EXECUTE FUNCTION public.record_audit_event();
CREATE TRIGGER audit_attempts AFTER INSERT OR UPDATE OR DELETE ON public.job_attempts
FOR EACH ROW EXECUTE FUNCTION public.record_audit_event();
CREATE TRIGGER audit_decisions AFTER INSERT OR UPDATE OR DELETE ON public.submission_decisions
FOR EACH ROW EXECUTE FUNCTION public.record_audit_event();
CREATE TRIGGER audit_callers AFTER INSERT OR UPDATE OR DELETE ON public.callers
FOR EACH ROW EXECUTE FUNCTION public.record_audit_event();

INSERT INTO public.schema_migrations(version) VALUES (8);
\endif
COMMIT;
