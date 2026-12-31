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

## Markdown export

`any-sdd export` writes one folder per spec of the tenant, archived ones included, as Markdown that any editor opens. It works on a local database and against a server (`remote.url`), and needs only the read role.

    any-sdd export ./specs-export

- `index.md` holds the status, every question with its options and answer, all approvals and rejections, the to-dos, the comments on the spec and the graph.
- Each document kind has one `<kind>.md` (research with a topic: `research-<topic>.md`). Where the kind has cards, this is the outline of the working cards, one file each in `<kind>/`, which may hold changes not published or approved.
- `<kind>.published.md` is the latest published version of a kind with cards. A kind without cards has it in `<kind>.md`.
- A file name too long for a file system, or shared by two topics, is cut and ends in a short hash.
- `tasks.md` lists the tasks, `tasks/T-<n>.md` holds one task with its comments.

The folder must be empty or new. Comments, notes and answers may hold private text: check the folder before you share it. The export is one way; to keep a copy that can be imported, use [admin export and import](admin-backup.md). Older document versions, the history and subscriptions are not in it.

## Move a spec to another tenant

`any-sdd admin move-spec` moves a spec with its documents, cards, tasks, comments, decisions, to-dos, approvals, history, edges, links and subscriptions to another tenant of the same database, in one transaction. `S-` and `T-` numbers, decision ids, dates and authors stay; the spec gets the lowest rank of the new tenant.

    any-sdd --tenant team-a admin move-spec S-12 --to team-b --dry-run
    any-sdd --tenant team-a admin move-spec S-12 --to team-b

- `--dry-run` makes the same checks, prints the rows per table and changes nothing.
- It refuses when the new tenant has a spec of that name or an item with the same `external_ref`, and when an edge joins the spec or one of its tasks to a spec that stays behind; remove such an edge first.
- A tenant that comes from the feed needs `--allow-undeclared-tenant`.
- The move is a `spec_moved` event with `from_tenant` in the history of the new tenant, so its readers see the name of the old one. Subscriptions of level 1 wake on it.
- The next push to any-rag for the new tenant (the worker role, or `rag push`) uploads the copies there and deletes those of the old tenant. The push needs write access to both areas; after a network error or a 5xx answer the deletion is retried and the new tenant's cursor stays. When any-rag answers 401, 403 or 404 for the old area, the push logs a warning with the spec and the old tenant and goes on; delete those copies by hand. A spec moved with v0.41.0 has no such event: run `rag push --all` for the new tenant and delete the old copies by hand.
- Run the move with a single pusher: a second push worker, or a manual `rag push` running during the move, can upload the old copies again.
- An old web link (`?tenant=<old>`) of the spec or one of its tasks leads to the tenant that has it now, when the login is granted that tenant; else it answers as before. A link by spec name does so only when one other granted tenant has the name. API and MCP requests, and the CLI, must name the new tenant.
- It needs the admin role in every tenant, like the [admin backup](admin-backup.md#who-may-run-it). On Postgres the server may keep running; its requests wait for the move.
- On SQLite `--tenant` opens the own file of that tenant, which holds no other. Stop the server and run the command without `--tenant` on the shared database; `tenancy.default_tenant` names the tenant to move from.
- A spec with an edge to another spec is refused, even when that spec moves too. Remove the edge, move both specs, then add the edge again. Once the spec the edge starts from is archived this is no longer possible, so do it before archiving.
- Move a spec only when it is quiet: a wake delivered during the move can be sent twice.

## Labels on linked issues

A link of kind `issue` on a spec or task can show its state on the issue itself. This is off by default and goes one way: any-sdd only adds and removes its own labels. It writes no comment, never closes an issue and reads nothing back.

| State | Label |
|---|---|
| spec or task in progress (or task in review) | `sdd: in progress` |
| done | `sdd: done` |
| task dropped | `sdd: dropped` |
| spec archived | `sdd: archived` |
| draft, review, approved, todo | none |

Turn it on per tenant and name every repository that may be written to; a link to any other one is ignored. The worker role must run. While a tenant of `issues.tenants` is missing from the tenant list (a projects feed that is stale or not read yet), no label is written for any tenant. A misspelled tenant in `issues.tenants`, or one that has left the tenant list, stops all label updates: the worker logs `issue updates skipped: tenant not in the tenant list` with the tenant name, so look for that warning in the log and remove retired tenants from the setting. A `/issues/N` address whose number is a pull request labels that pull request. A copy of the database restored into a second instance must have `issues.tenants` cleared, else both write on the same issues.

```yaml
issues:
  tenants: [default]
  repositories: [github.com/damnedmaker/any-sdd, gitlab.com/example/group/project]
  github:
    token_file: /run/secrets/github-token
  gitlab:
    url: https://gitlab.com
    token_file: /run/secrets/gitlab-token
```

The GitHub token needs write access to issues of the listed repositories and nothing else. The GitLab token needs the `api` scope and at least the Reporter role in the listed projects; use a project access token. Redirects are not followed, so list a moved repository under its new name and link its new URL.

A removed link takes its label off. A tenant or repository that you take out of the settings keeps the labels already written. A failed write is retried with a growing pause of up to an hour, and a rate limit is waited out. An issue that cannot be seen any more (deleted on GitLab, or access lost) is retried hourly and stays in the failing count. `GET /metrics` on the views port has `any_sdd_issue_updates_failing` and `any_sdd_issue_last_update_timestamp_seconds` per tenant.

## Upgrades

Back up first: see the [migration guide](migration.md).

## Health

`/healthz` is liveness and `/readyz` readiness (database reachable); `log.format: json` suits log shippers.
