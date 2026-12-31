## any-sdd spec update

Change a spec's title, labels, status, base estimate or waiting note

```
any-sdd spec update <spec> [flags]
```

### Options

```
      --base-loc int          lines changed against the base so far
  -h, --help[=true|false]     help for update
      --label stringArray     replace the labels; repeat for several
      --status string         move the spec to this status
      --title string          new title
      --waiting string        note on what the spec waits for, blocking nothing; empty clears it
      --waiting-date string   YYYY-MM-DD on which the developer is woken once; empty removes the date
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

* [any-sdd spec](any-sdd_spec.md)	 - Create, list, show, update and reprioritise specs

