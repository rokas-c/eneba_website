# Incident response and deployment

Treat the production PostgreSQL URL disclosed in the AI submission as compromised. Do not copy it into tickets, prompts, command arguments, screenshots, logs or source. Restrict the chat and submission, ask recipients to remove shared copies, preserve restricted evidence and record exposure times. Inventory every other credential shared there and revoke or replace it with its issuer. Review access, exports, unusual queries, role changes, sessions and deployment logs from first exposure onward. Escalate suspected data access to the incident owner. Preserve encrypted backups before changes.

## Status and scope

**OPEN — hold release.** Replacing a setting, changing the default user or obtaining a clean scan cannot close this incident. Prior disclosure of a working production database login is treated as confirmed even though the submitted package was unavailable. Never send secrets to the assistant.

| Item | Disposition |
|---|---|
| Render Postgres login embedded in DATABASE_URL | Rotate now. Invalidate the username/password pair and every separately exposed login. Internal and external URLs may be two routes to the same login. Replace all copies and check all pools. |
| Local PostgreSQL password and demo sign-in disclosed in project messages | Replace wherever still valid. Revoke active demo sessions. If reused in production, treat every reuse as compromised. These local disclosures do not identify the production role. |
| KEY_ENCRYPTION_KEY | Required by the Go process. No confirmed disclosure in the recovered text. Keep stable for database login rotation. If independently exposed, initiate the separate key recovery procedure below. |
| Render, GitHub, CI tokens, deploy hooks and other integrations | No additional production secret confirmed in the accessible records. Check issuer inventories and the actual submitted export privately. Revoke and replace any exposed secret at its issuer. |
| POSTGRES_USER, POSTGRES_PASSWORD and TEST_DATABASE_URL | Local Compose or isolated tests only. Never copy production settings here. Changing a Compose initialization setting does not rotate a password in an existing database. |

README.md and Dockerfile describe Render Postgres and a single Docker Web Service. The Go API, background workers, migrations and seed tasks share one database pool. The React bundle is served by Go and must receive no secrets. No separate production worker, pooler, service ID or dashboard configuration was established from source. Check actual bindings privately, including preview services, shared environment groups, release tasks and external clients. Never provision another production database as a substitute for rotating access.

## Authorized operator only — Render Postgres

Confirm provider and database identity in the dashboard first. The README describes Render. If different, use the actual provider's credential controls. Do not delay containment for a code release.

1. Restrict external database access to necessary trusted networks. If misuse is suspected, disable the compromised login immediately and accept downtime. Inventory API instances, workers, pools, cron, CI, integrations and local clients. Record the old role identifier privately. Check restore readiness and ownership dependencies.
2. Open the database in Render Dashboard, Info, Credential Rotation. Choose **+ New default credential**, then **Create Credential**. The previous login still works. Check the new user's effective privileges and ability to run the deployed startup path privately before cutover. Resolve ownership with the database administrator. Never drop owned objects.
3. Transfer the new internal connection URL directly from Render into each same-network service's Environment setting for DATABASE_URL through the private dashboard. Use the provider's TLS URL for authorized external clients. Update secret stores and pools. For Blueprint database references, run a manual sync. Save, redeploy every consumer and recycle pooled connections. For a directly configured web service open Environment, edit the existing variable, choose Save and deploy and use the approved running revision. If a shared group supplies it, edit the group and check for service overrides. Do not deploy unrelated pending changes. Keep KEY_ENCRYPTION_KEY stable. Check startup, catalog reads, a controlled write and worker health. If cutover fails, fix the new login or issue another fresh credential.
4. In Credential Rotation select the trash icon for the **old** credential and confirm. Render deactivates the original owner login if applicable. Retire every other exposed login. For SQL-managed users have the DBA apply NOLOGIN directly. Revoke any separate pool credentials too.
5. In an authorized private PostgreSQL administration session bind $1 to the retired role name in each parameterized query below. Check scope first. Terminate only its remaining client sessions across the cluster. If provider permissions prevent termination, contact Render support immediately. Verify no login and zero sessions, including after pool recycling. Confirm new connections and application health. Record only outcomes and timestamps. Do not recover or use passwords from chat or logs. Follow the controlled rejection check below.

~~~sql
SELECT count(*) FROM pg_stat_activity WHERE usename=$1;
SELECT pg_terminate_backend(pid) FROM pg_stat_activity
 WHERE usename=$1 AND pid<>pg_backend_pid() AND backend_type='client backend';
SELECT NOT EXISTS (SELECT FROM pg_roles WHERE rolname=$1 AND rolcanlogin);
SELECT count(*) FROM pg_stat_activity WHERE usename=$1;
~~~

6. Verify rejection with the incident owner. Using an approved credential manager and a fresh, non-pooled client on a trusted network, verify a new-login connection to the intended endpoint first. If authorized and the previous version is already securely retained, have the operator perform one fresh login check with that retired version, using the same endpoint, TLS settings and database. Do not put credentials in command arguments, screenshots, shell history, URLs in logs or tickets. Require explicit authentication rejection or a disabled/absent role. A timeout, blocked network, certificate error or cached session is inconclusive. Confirm the new login still succeeds and that the retired role remains absent or unable to log in with zero sessions. Verify any independently authenticated proxy separately. If the previous version is unavailable, obtain provider-side confirmation of rejection without reconstructing the password. Keep this incident open until verified.
7. Review historical application logs, search_queries, job_execution_logs.message and background_jobs.last_error under restricted access. After evidence preservation, redact retained copies according to retention rules. Investigate unauthorized accounts and revoke affected sessions. If the inventory encryption key was exposed, isolate it and arrange an audited decrypt/re-encrypt migration with backup and restore tests before retiring it. A direct replacement can make existing orders unreadable.

8. For the disclosed local PostgreSQL login, use the authorized database client’s role password dialog or psql’s interactive password-change prompt on the local instance. Update the private local configuration and verify the retired login no longer works. For the demo account use Settings to change its password and verify old sessions have been revoked. Disable accounts that are no longer needed. Never reuse either secret.
9. Record the UTC time, incident owner, affected service labels, new-login success, revocation confirmation, explicit rejection result, zero retired sessions, worker recovery, log review and sign-off in a restricted incident record. Retain no secret values in that record. If any gate is missing, keep the incident open.

Provider instructions [Render credential rotations](https://render.com/docs/postgresql-credentials) and [environment settings](https://render.com/docs/configure-environment-variables).

### Encryption key contingency

The service reads one active AES key. Do not swap it on a live dataset. If exposure is confirmed, restrict access, pause writes and workers, back up encrypted data and preserve the old key in controlled escrow. Have an authorized engineer prepare and test a version-aware re-encryption migration on an isolated restore for inventory and purchased keys. Verify all rows decrypt under the replacement without printing plaintext. Cut over all readers and writers together, verify order access, and retire old access only after backup recovery requirements are met. No key migration was performed here.

## Least privilege

Review current_user in pg_roles for superuser, createdb, createrole, replication and bypassrls flags. Review pg_auth_members, object ownership, PUBLIC grants, schema CREATE, table and sequence privileges including inherited grants. Use a separate non-login owner and a controlled release identity for pg_trgm and schema changes. Never use the Compose bootstrap account in production.

For each release, test on a restored isolated database, then have the release identity apply backend/schema.sql with psql -X -v ON_ERROR_STOP=1 -1 -f backend/schema.sql using private connection settings. Set SCHEMA_MANAGED_EXTERNALLY=true only after success. The default retains startup DDL. Grant the runtime login CONNECT to its database, USAGE on the application schema, only required SELECT/INSERT/UPDATE/DELETE by table and USAGE on needed sequences. Include startup seed and encrypted inventory migration operations. Verify those, checkout and queue processing before removing old grants. Exclude ownership, role administration, schema creation and unrelated data. Restrict public schema creation and inherited rights after checking other consumers.

## Prevention

In a trusted checkout with Node installed, run git config --local core.hooksPath .githooks after inspecting existing hooks and merging any needed checks. When first adding the hook on Windows, use git add --chmod=+x .githooks/pre-commit and verify git ls-files -s .githooks/pre-commit shows 100755 before publishing. Run node .githooks/check-secrets.cjs to scan the entire Git index. Require the Secret scan workflow's scan job before merge and enable host push protection. A local hook can be bypassed. Review history scan failures privately with redaction. Never share raw scanner output. No scanner covers every format or chat transcript.

Only the root .env.example is tracked. Store real values in a secret manager. Compose can read local .env, Go needs process variables. Keep secrets out of VITE_* variables, public assets, build arguments and frontend source. Serve only trusted dist files without symlinks. Use an isolated disposable TEST_DATABASE_URL. Never publish raw test failures, environment dumps, rendered Compose config, debug logs or chat exports. Inspect exported content separately before submitting it.

The pre-commit hook reads Git blobs, not unstaged working files. The push and pull request workflow runs node .githooks/check-secrets.test.cjs, checks the index and scans all fetched refs with Gitleaks. Check the actual hosted job and required status policy before publishing. Frontend dotenv loading and automatic env exposure are disabled. Keep search terms out of upstream request logs and restrict historical search data. The API counts the first approved result on the first page for popular searches and excludes historical entries that are not approved titles.
