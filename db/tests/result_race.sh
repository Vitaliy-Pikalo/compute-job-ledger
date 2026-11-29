#!/usr/bin/env bash
# Run against the disposable test database with no pending jobs.
set -euo pipefail
query() { psql -XAtq -v ON_ERROR_STOP=1 -c "$1"; }
out=$(mktemp -d)
trap 'rm -rf "$out"' EXIT

job=$(query "INSERT INTO jobs(request_id,input_hash,seed,trials)
    VALUES ('result-race',decode(repeat('ac',32),'hex'),1,10) RETURNING id")
stale=$(query "SELECT attempt_id FROM public.start_attempt() WHERE job_id = $job")
query "UPDATE jobs SET lease_expires_at = clock_timestamp() WHERE id = $job"
live=$(query "SELECT attempt_id FROM public.start_attempt() WHERE job_id = $job")

# Mix identical retries, contradictory payloads and a superseded attempt.
pids=()
for i in {0..11}; do
    case $((i % 3)) in
        0) attempt=$stale; losses=1 ;;
        1) attempt=$live; losses=1 ;;
        2) attempt=$live; losses=2 ;;
    esac
    query "SELECT public.accept_result($attempt,$losses)" > "$out/$i" &
    pids+=("$!")
done
for pid in "${pids[@]}"; do wait "$pid"; done

winner=$(query "SELECT losses FROM jobs WHERE id = $job AND accepted_attempt_id = $live")
[[ $winner == 1 || $winner == 2 ]]
for i in {0..11}; do
    expected=f
    if (( i % 3 == winner )); then expected=t; fi
    [[ $(cat "$out/$i") == "$expected" ]]
done
