# Operations

## Migrations

Migrations are goose files for SQLite and Postgres. `any-sdd serve` applies pending ones at start; `any-sdd migrate` applies them to the configured database and exits (`-o json` prints driver and version).

With several replicas on Postgres, run `migrate` once before the servers start so they do not race. The chart does this in an initContainer (`migrate.enabled`, default true, Postgres only); SQLite has one replica and migrates on open.

A release refuses a database that a newer one has migrated: every command that opens it, `serve`, `migrate` and the chart's initContainer included, fails with both schema versions. The check runs at start only, so servers already running keep running. `database.unsafe_allow_newer_schema: true` (env `ANY_SDD_DATABASE__UNSAFE_ALLOW_NEWER_SCHEMA`, chart value `database.unsafeAllowNewerSchema`) starts anyway; the older release does not know the newer schema and may damage data, so back up first and turn it off afterwards. Releases up to 0.39 have no such check.

`any-sdd migrate down <version>` takes the database back to a schema version, the one the older release migrates to. Take it from the record you made before the upgrade, or run `migrate` of the older release on a new, empty database and read what it prints; the older release's `migrate` on the upgraded database is refused. Stop the servers, run it with the newer release, then install the older one; any command of the newer release that opens the database migrates it up again. With SQLite each `--tenant` has its own database file and `migrate down` takes down only the selected one, so repeat it for every tenant in use. Data held only by the reverted schema is lost. It refuses a version below 15: the migrations up to there are forward-only, so restore a backup instead.

```sh ci
ANY_SDD_DATABASE__URL="file:$PWD/ops.db" any-sdd migrate -o json
```

## Backups

All state is the database. Back it up with the tools of its engine: `pg_dump` (or your platform snapshots) for Postgres, a copy of the SQLite file taken while the server is stopped, or `sqlite3 <file> ".backup <copy>"`. The any-rag push cursor is a table of the same database, so a restore resumes where it left off. To move between SQLite and Postgres, or to keep an engine-neutral copy, use [admin export and import](admin-backup.md). Back up the OIDC and UI secrets with your secret manager; any-sdd holds no other secrets.

## Upgrades

Back up first: see the [migration guide](migration.md).

## Health

`/healthz` is liveness and `/readyz` readiness (database reachable); `log.format: json` suits log shippers.
