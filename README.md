# Compute Job Ledger

A local compute scheduler for answering who submitted a job, which worker ran it, and whether its recorded history still verifies. The CLI runs deterministic workloads and persists retry-safe job submissions to PostgreSQL. PostgreSQL binds each submission to its authenticated caller and records the decision. Workers can claim queued jobs, renew a live lease and reclaim work after a lease expires.

## Run the local demo

From the repository root, run:

```sh
bash scripts/demo.sh
```

You need Go 1.22 or newer, Bash, Docker Compose with a running Docker daemon, and OpenSSL with Ed25519 support. The demo builds the CLI and starts PostgreSQL 16 on a dynamically assigned loopback port. Each invocation creates its own Compose project, database volume, credentials and temporary signing key. The script removes those resources on exit.

Watch for three outcomes:

1. A viewer's submission exits with status 4. PostgreSQL records the denial and creates zero jobs for that request.
2. A researcher submits the same request twice. Both responses contain the same job ID, and PostgreSQL contains one matching job.
3. The demo signs the source history and verifies a database copy against that checkpoint. It removes the final event from the copy and resets the copy's head. Internal verification passes, but the retained checkpoint detects the truncation with status 3. The final line prints the original source's verified head.

The job ID and hash shown are values from your run. A successful demo exits with status 0 after checking all three outcomes.

## CI evidence and trust assumptions

Both GitHub Actions workflows passed on commit `6a9d5f3`. The PostgreSQL workflow runs the same demo command shown above. The linked runs preserve the checks for that revision. [PostgreSQL integration and demo](https://github.com/Vitaliy-Pikalo/compute-job-ledger/actions/runs/46776338677) · [Go race suite and vet](https://github.com/Vitaliy-Pikalo/compute-job-ledger/actions/runs/46776339052)

| Question | What the integration tests check |
| --- | --- |
| Can an unauthorized request create work? | A viewer gets a recorded denial and zero matching jobs. An identical authorized retry returns the existing job ID. |
| What survives a worker crash? | A worker exits before writing its acknowledgement. A new connection reads the accepted result, and replay preserves its attempt ID, loss count and acceptance time. |
| Can a shorter history look valid? | The demo removes the last event on a copy and restores the previous head. Plain verification succeeds. Verification against the retained checkpoint exits with status 3. The original still verifies. |

The scheduler guarantees one accepted result per job. Expiration can lead to multiple executions. The worker is trusted to perform the computation correctly. A signed history records the result the database accepted.

The audit chain starts when migration 008 is installed. Verification reads the recorded events and head. It does not reconcile every current business row with its recorded history. A privileged administrator controls the database and its triggers. Detecting a rewrite of recorded history depends on a verifier retaining an authentic public key and checkpoint outside that administrator's control, and on the signing key staying private. The checkpoint covers events through its signed sequence. A later unsigned suffix can disappear without invalidating that checkpoint.

## First workload

Run `go run ./cmd/ledger risk -seed 42 -trials 1000` with Go 1.22 or later. Each synthetic trial has a 5% chance of a loss. The command prints the input and loss count as JSON. Run `go test ./...` to check repeatability and input limits.

## Development database

With Docker Compose installed, set `LEDGER_DB_PASSWORD` to a local development password in your shell. PostgreSQL 16 listens on loopback port 5432. Set `LEDGER_DB_PORT` to choose another port. From the repository root in Bash:

```sh
docker compose up -d --wait db
docker compose exec -T db psql -X -U ledger -d ledger < db/migrations/001_jobs.sql
docker compose exec -T db psql -X -U ledger -d ledger -c '\d public.jobs'
docker compose exec -T db psql -X -U ledger -d ledger < db/migrations/002_callers.sql
docker compose exec -T db psql -X -U ledger -d ledger < db/migrations/003_claim.sql
docker compose exec -T db psql -X -U ledger -d ledger < db/migrations/004_reclaim.sql
docker compose exec -T db psql -X -U ledger -d ledger < db/migrations/005_renew.sql
docker compose exec -T db psql -X -U ledger -d ledger < db/migrations/006_attempts.sql
docker compose exec -T db psql -X -U ledger -d ledger < db/migrations/007_results.sql
docker compose exec -T db psql -X -U ledger -d ledger < db/migrations/008_audit.sql
```

The named volume retains data between restarts. The migration records its version in the same transaction that creates the jobs table. Running it again preserves existing rows. CI applies it twice against a fresh service and checks that invalid trial counts and duplicate request IDs are rejected.

## Configure a local caller

The local development database uses PostgreSQL password authentication. As the ledger database administrator, open `docker compose exec db psql -X -U ledger -d ledger` and provision a dedicated login for the CLI:

```sql
CREATE ROLE alice LOGIN;
\password alice
GRANT EXECUTE ON FUNCTION public.submit_risk(text,bigint,integer) TO alice;
INSERT INTO public.callers(login,role) VALUES ('alice','researcher');
```

Use the password prompt to set a unique secret. Use `viewer` for a caller who may reach the submission endpoint but cannot submit. Give callers only the function grant. The database owner controls login provisioning and the role mapping.

The function reads the authenticated login from PostgreSQL. A successful submission records its caller, role, request ID and job ID atomically with the job. Viewer and unmapped CLI submissions exit with status 4 and persist a denial. Request IDs remain globally unique. A retry must match both the original owner and inputs. Jobs created before migration 002 retain an unknown owner and reserve their original request IDs.

The decision table covers completed CLI submission attempts. Connection failures, malformed CLI arguments and manually rolled-back SQL transactions fall outside that history. Changes to decision rows after migration 008 enter the audit history and can be checked against a retained signed checkpoint.

## Submit a job

Start the database, apply migrations 001 and 002, and provision a caller above. Leave the database running. Set `LEDGER_DATABASE_URL` to its PostgreSQL connection string, for example `postgres://alice:<url-encoded-password>@127.0.0.1:5432/ledger?sslmode=disable` for local Compose.

```sh
go build -o ledger ./cmd/ledger
./ledger submit -request-id demo-001 -seed 42 -trials 1000
```

Expect a JSON object containing the database-assigned `job_id`. An identical retry returns the original ID, including when callers race. Changing the seed or trial count under the same request ID exits with status 3 and preserves the original job. Use a new request ID to submit another job with identical inputs. Submission stores the request for a future worker.

The input digest is SHA-256 of the ASCII text `risk/v1\n<seed>\n<trials>\n`, with decimal integers and LF separators. Request IDs are independent of this digest.

## Claim a job

Apply migrations 001 through 005 in order as the database administrator. Provision a dedicated worker login in the same administrator psql session used for caller setup:

```sql
CREATE ROLE worker_a LOGIN;
\password worker_a
GRANT EXECUTE ON FUNCTION public.claim_job(), public.renew_lease(bigint,uuid) TO worker_a;
```

Set `LEDGER_DATABASE_URL` to the worker's connection string and run `./ledger claim`. It prints the job ID, risk inputs, lease token and expiration as JSON. An empty poll prints `null` and exits successfully. A login lacking the function grant exits with status 4.

PostgreSQL locks the lowest-ID available row, skips rows locked by other transactions, and writes the worker login, token and 60-second expiration together. The database clock sets the deadline. If the transaction rolls back, the job becomes available again. After expiration, the next successful claim of that job issues a fresh token, even when the same login reclaims it.

To renew, connect with `psql "$LEDGER_DATABASE_URL"` as the worker that claimed the job. Set the psql variables `job_id` and `lease_token` to the values from the claim response, then run:

```sql
SELECT public.renew_lease(:job_id, :'lease_token');
```

A timestamp acknowledges renewal for another 60 seconds from the database check. A SQL `NULL` means the worker has lost the lease or supplied an incorrect job ID or token. Stop work on that attempt. A worker whose lease has expired must claim again.

## Run one worker attempt

After applying migrations through 007, grant the worker permission as the database administrator:

```sql
GRANT EXECUTE ON FUNCTION public.start_attempt(), public.accept_result(bigint,integer) TO worker_a;
```

Point `LEDGER_DATABASE_URL` at the worker login and run `./ledger work` with a queued job available. This command claims the job itself. It prints JSON containing `job_id`, `attempt_id` and the deterministic risk `result`. An empty poll prints `null`.

PostgreSQL records the attempt ID, authenticated worker, job, lease token and start time in `public.job_attempts` before computation begins. If the worker stops, the row remains and a later worker can start a new attempt after expiry. The attempt identifies who started work.

The worker prints the result after PostgreSQL commits the accepted attempt ID, loss count and acceptance time together. Completed jobs leave the queue. To retry a completion with a known attempt ID and loss count, connect as its original worker and call `SELECT public.accept_result(:attempt_id, :losses);` using psql variables. An identical replay returns true and preserves the original acceptance time. A different loss count, a superseded attempt or a different login returns false. The worker exits with status 3 if the database rejects its result.

## Reproduce a lost worker acknowledgement

Use a disposable database with migrations 001 through 007 applied, an empty queue and no other workers. Set `LEDGER_CRASH_TEST_ADMIN_URL` to its administrator connection string and `LEDGER_DATABASE_URL` to the worker connection string from the previous section. Run from the repository root:

```sh
go test -count=1 -v -run '^TestCrashBeforeAcknowledgement$' ./cmd/ledger
```

The test inserts one job and runs the worker in a child process. The child exits with status 86 at its first attempt to write the JSON acknowledgement. The parent checks that stdout is empty and reads the committed result from PostgreSQL. A restarted worker polls the empty queue, then the test replays the completion as the original worker. The accepted attempt ID, loss count, acceptance time and single attempt record must survive both checks. Each run leaves one completed job for inspection.

## Transactional audit history

Migration 008 starts the chain at sequence zero with 32 zero bytes. From installation onward, row triggers capture inserts, updates and deletes on `jobs`, `job_attempts`, `submission_decisions` and `callers`. Existing records retain their state. History before installation is outside the chain. An identical result replay makes no row change. A submission retry writes another decision, so it adds an event.

Each writer locks the single `audit_head` row through transaction end. The business change, events and new head commit together. A rollback releases the sequence numbers for reuse. This gives a single committed order across workers and makes the head a point of contention. As the database administrator, inspect the latest entries with this query.

```sql
SELECT seq, actor, relation_name, operation, encode(event_hash, 'hex') AS sha256
FROM public.audit_events ORDER BY seq DESC LIMIT 10;
```

**Version 1 wire format.** Compute SHA-256 over the following bytes in order:

1. The UTF-8 bytes of `compute-job-ledger/audit/v1` without a terminator, then the 32 raw bytes of the previous hash.
2. The sequence number (starting at 1) and Unix timestamp in microseconds, each a signed 64-bit big-endian integer.
3. The authenticated login, table name, uppercase operation, before image and after image, in that order. Each field starts with a signed 32-bit big-endian UTF-8 byte length. A length of -1 means SQL NULL and consumes no data bytes. Zero means an empty string.

The row images are the exact stored text. A verifier must use their UTF-8 bytes directly. Parsing and reformatting JSON can change those bytes. The writer fixes timestamp rendering to UTC and bytea output to hex, and replaces lease tokens with SHA-256 fingerprints. The database administrator still controls both history and head. A separately retained checkpoint anchors the history through its signed sequence.

## Verify the audit chain

Apply migrations through 008 and build the CLI. Set `LEDGER_DATABASE_URL` to a login with `SELECT` on `public.audit_events` and `public.audit_head`. Run `./ledger verify` to read a consistent PostgreSQL snapshot, including while workers are active. The Go verifier starts at the zero hash, checks every sequence number and previous hash, recomputes each digest from the stored fields, and compares the final sequence and digest with the database head.

Success prints JSON with `sequence` and the lowercase hexadecimal `hash`. An empty chain has sequence zero and 64 zero hex digits. Exit status 3 signals invalid history and writes the reason to stderr. A connection or read failure exits with status 1. The verifier streams one event at a time. A consistent rewrite of both events and head can pass this check. Use checkpoint verification below to compare the signed prefix against an external record.

## Sign a checkpoint

Use the same read-only database login as `ledger verify`. Create a dedicated Ed25519 key for this ledger on the signing host. In Bash, the following setup creates a new private directory outside the checkout. Run it once and retain the directory path for subsequent checkpoints.

```sh
umask 077
key_dir=$(mktemp -d "$HOME/ledger-signer.XXXXXXXX")
openssl genpkey -algorithm Ed25519 -out "$key_dir/private.pem"
openssl pkey -in "$key_dir/private.pem" -pubout -out "$key_dir/public.pem"
```

Keep the private key on the signing host. Give the verifier a trusted copy of the public key through a separate channel. To sign, set `LEDGER_DATABASE_URL` and run:

```sh
checkpoint_file=$(mktemp "$key_dir/checkpoint.XXXXXXXX")
if ./ledger checkpoint -key "$key_dir/private.pem" > "$checkpoint_file"; then
    printf 'Signed checkpoint: %s\n' "$checkpoint_file"
else
    rm -f "$checkpoint_file"
fi
```

Retain the successful checkpoint outside PostgreSQL. The signer verifies the chain in one read-only snapshot before emitting JSON with `version`, `sequence`, `hash` and a standard base64 `signature`. An invalid chain exits with status 3 and produces no checkpoint.

For version 1, Ed25519 signs the ASCII bytes of `compute-job-ledger/checkpoint/v1`, one zero byte, the sequence as an eight-byte big-endian integer and the 32 raw bytes of the verified SHA-256 hash. The signature covers history through that sequence. It does not establish when the checkpoint was taken or whether an older checkpoint is the latest one.

## Verify against a retained checkpoint

Point `LEDGER_DATABASE_URL` at the ledger being checked. Supply the checkpoint you retained outside PostgreSQL and the signer public key obtained through your trusted channel:

```sh
./ledger verify -checkpoint "$checkpoint_file" -public-key "$key_dir/public.pem"
```

The CLI authenticates the signature, then verifies the entire database history in one read-only snapshot. At the signed sequence it compares the recomputed hash to the retained hash. A valid extension succeeds and prints the current head, which can be newer than the checkpoint. A shorter history or a different hash at the signed sequence exits with status 3 and prints no head, even if the database passes plain `ledger verify`.

Keep the newest trusted checkpoint for each ledger. Events after that checkpoint are checked for internal consistency. Detecting their later removal requires a checkpoint that covers them.

## Week-one milestones

All 14 milestones are complete, listed in dependency order.

1. **Complete.** PostgreSQL development service with Compose, migrations and integration-test setup.
2. **Complete.** Persist submissions with stable input hashes and idempotent request IDs.
3. **Complete.** Bind a local caller credential to a role. Record both authorized submissions and denials.
4. **Complete.** Claim a queued job transactionally with a worker lease.
5. **Complete.** Reclaim expired leases and reject stale worker tokens.
6. **Complete.** Execute the risk workload in a worker and record attempt identity.
7. **Complete.** Accept exactly one result transactionally across retries and competing completions.
8. **Complete.** Reproduce a worker crash after durable result acceptance but before acknowledgement.
9. **Complete.** Append ordered audit events with canonical encoding and a hash chain in the mutation transaction.
10. **Complete.** Verify event order, hashes and chain linkage independently.
11. **Complete.** Sign a versioned ledger checkpoint with a key held outside PostgreSQL.
12. **Complete.** Verify history against a separately stored, trusted checkpoint, including truncation.
13. **Complete.** Provide a repeatable local demonstration of denial, retry and tamper detection on a copy.
14. **Complete.** Exercise the complete demo in CI and document evidence, trust assumptions and limitations.

The target guarantee is one **accepted result**. A worker can execute a workload more than once after a crash. Signed checkpoints cover history through the signed head and rely on the verifier retaining a trusted public key and checkpoint.
