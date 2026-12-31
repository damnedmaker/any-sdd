## any-sdd admin move-spec

Move a spec and everything belonging to it to another tenant

### Synopsis

Move a spec from the tenant of --tenant (else tenancy.default_tenant) to another
tenant of the same database, in one transaction: documents with their versions,
cards, tasks, comments, decisions, to-dos, approvals, history, edges, links and
subscriptions.
Ids, dates and authors stay; the spec gets the lowest rank of the new tenant.

It refuses when the new tenant has a spec of that name or an item with the same
external_ref, and when an edge joins the spec or one of its tasks to a spec that
stays behind. --dry-run makes the same checks and prints what would move.

The next push (worker role or rag push of the new tenant) moves the copies in
any-rag. Old web links lead to the new tenant for a login that is granted it; API
and MCP requests must name the new tenant.

Admin only; the server may keep running on Postgres, where other requests wait
for the move. A SQLite file of one tenant (--tenant) is refused: it holds no
other.

```
any-sdd admin move-spec <spec> --to <tenant> [--dry-run] [flags]
```

### Options

```
      --allow-undeclared-tenant[=true|false]   move to a tenant that tenancy.tenants does not list (a tenant of the feed)
      --dry-run[=true|false]                   print what would move and change nothing
  -h, --help[=true|false]                      help for move-spec
      --to string                              tenant to move the spec to (required)
```

### Options inherited from parent commands

```
      --config string         path to a config file layered over the discovered ones (default: $ANY_SDD_CONFIG)
      --database-url string   database URL
      --log-format string     log format: text or json
      --log-level string      log level: debug, info, warn, error
  -o, --output string         output format: text or json (default "text")
      --tenant string         local tenant (ANY_SDD_TENANT wins over this flag)
```

### SEE ALSO

* [any-sdd admin](any-sdd_admin.md)	 - Administer the local database (backup, origin import, moving a spec between tenants)

