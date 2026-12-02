#!/usr/bin/env bash
set -euo pipefail
umask 077
cd "$(dirname "$0")/.."
tmp=$(mktemp -d)
project="ledgerdemo$(openssl rand -hex 8)"
export LEDGER_DB_PASSWORD="$(openssl rand -hex 32)"
export LEDGER_DB_PORT=0
compose=(docker compose -f compose.yaml -p "$project")
cleanup() {
    "${compose[@]}" down -v
    rm -rf "$tmp"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

go build -o "$tmp/ledger" ./cmd/ledger
"${compose[@]}" up -d --wait db
address=$("${compose[@]}" port db 5432)
sql() {
    "${compose[@]}" exec -T db psql -XAtq -v ON_ERROR_STOP=1 -U ledger -d ledger "$@"
}
for migration in db/migrations/*.sql; do
    sql < "$migration" > /dev/null
done
viewer_password=$(openssl rand -hex 32)
researcher_password=$(openssl rand -hex 32)
sql <<SQL
CREATE ROLE demo_viewer LOGIN PASSWORD '$viewer_password';
CREATE ROLE demo_researcher LOGIN PASSWORD '$researcher_password';
GRANT EXECUTE ON FUNCTION public.submit_risk(text,bigint,integer) TO demo_viewer, demo_researcher;
INSERT INTO public.callers VALUES ('demo_viewer','viewer'), ('demo_researcher','researcher');
SQL
expect_exit() {
    local expected=$1 actual=0
    shift
    "$@" > "$tmp/rejected" || actual=$?
    if [[ $actual != "$expected" || -s "$tmp/rejected" ]]; then
        echo "Expected exit $expected and empty stdout, got exit $actual" >&2
        return 1
    fi
}
export LEDGER_DATABASE_URL="postgres://demo_viewer:$viewer_password@$address/ledger?sslmode=disable"
expect_exit 4 "$tmp/ledger" submit -request-id denied-demo
[[ $(sql -c "SELECT count(*) FROM submission_decisions WHERE request_id='denied-demo' AND outcome='denied' AND login='demo_viewer'") == 1 ]]
[[ $(sql -c "SELECT count(*) FROM jobs WHERE request_id='denied-demo'") == 0 ]]
echo 'Denial recorded. No job created.'

export LEDGER_DATABASE_URL="postgres://demo_researcher:$researcher_password@$address/ledger?sslmode=disable"
first=$("$tmp/ledger" submit -request-id retry-demo)
retry=$("$tmp/ledger" submit -request-id retry-demo)
[[ $first == "$retry" ]]
[[ $(sql -c "SELECT count(*) FROM jobs WHERE request_id='retry-demo'") == 1 ]]
echo "Identical retry returned the original job: $retry"

source_url="postgres://ledger:$LEDGER_DB_PASSWORD@$address/ledger?sslmode=disable"
export LEDGER_DATABASE_URL="$source_url"
openssl genpkey -algorithm Ed25519 -out "$tmp/private.pem"
openssl pkey -in "$tmp/private.pem" -pubout -out "$tmp/public.pem"
"$tmp/ledger" checkpoint -key "$tmp/private.pem" > "$tmp/checkpoint.json"
verify=("$tmp/ledger" verify -checkpoint "$tmp/checkpoint.json" -public-key "$tmp/public.pem")
original=$("${verify[@]}")
"${compose[@]}" exec -T db createdb -U ledger -T ledger demo_copy
export LEDGER_DATABASE_URL="postgres://ledger:$LEDGER_DB_PASSWORD@$address/demo_copy?sslmode=disable"
[[ $("${verify[@]}") == "$original" ]]
# Remove the last event and restore the preceding head in the copy only.
"${compose[@]}" exec -T db psql -Xq -v ON_ERROR_STOP=1 -U ledger -d demo_copy <<'SQL'
BEGIN;
DELETE FROM public.audit_events WHERE seq=(SELECT seq FROM public.audit_head);
UPDATE public.audit_head SET (seq,hash)=
    (SELECT seq,event_hash FROM public.audit_events ORDER BY seq DESC LIMIT 1);
COMMIT;
SQL
"$tmp/ledger" verify > /dev/null
expect_exit 3 "${verify[@]}"
echo 'Truncated copy passed internal verification and failed the retained checkpoint.'
export LEDGER_DATABASE_URL="$source_url"
[[ $("${verify[@]}") == "$original" ]]
echo "Source still verifies: $original"
