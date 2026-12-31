## any-sdd migrate down

Take the local database down to a schema version and exit

### Synopsis

Revert the migrations after <version> and exit. Run it with the release that migrated the database, with the servers stopped, before installing the older one. Data held only by the reverted schema is lost.

```
any-sdd migrate down <version> [flags]
```

### Options

```
  -h, --help[=true|false]   help for down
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

* [any-sdd migrate](any-sdd_migrate.md)	 - Apply pending database migrations to the local database and exit

