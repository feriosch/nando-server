# Workflows

`deploy.yml` and `backup.yml` sign in through Workload Identity Federation (no JSON keys) and read their GCP values from repo variables (#5).

## pr.yml: PR checks

- MongoDB comes from `testmongo` (testcontainers-go), so no service container is needed.
- `check` stays on `ubuntu-22.04`: MongoDB 8 won't start on `ubuntu-latest`'s kernel (SERVER-121912, #17).
- `poppler-utils` is for the Messenger's PDF tests.
- `-count=1`: see the README's Test section.
- `image` catches a broken Dockerfile before merge.

## deploy.yml: Deploy

- Deploys `main` to Cloud Run (ADR 0001), one at a time, in merge order.
- The `--set-*` flags replace the service's whole env and secret lists, so this file is their source of truth.
- The smoke check looks for the CORS header because Cloud Run's placeholder image also answers 200. It retries while the domain picks up the new revision.

## backup.yml: Backup

- Dumps core, calories, japanese, career and travel to the private bucket (#13, #36), Sundays 03:17 Tokyo time. Off the hour, since GitHub delays or drops runs at :00.
- One at a time; a manual run waits for the scheduled one.
- The backup account can read the Mongo secret and create objects, but not read, overwrite or delete them.
- Backups expire after 56 days (the last 8). The bucket only expires names starting with `nando-`.
- `ubuntu-latest` is fine here: it runs `mongodump`, not `mongod`.
- Restore: see the README's Backups section.

## career-sync.yml: Career Sync

- Runs the tests in `scripts/career-sync/` on PRs that touch it.
