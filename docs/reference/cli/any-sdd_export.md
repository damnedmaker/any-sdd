## any-sdd export

Write one folder per spec as Markdown; comments may hold private text

### Synopsis

Write every spec of the tenant, archived ones included, to <dir>/<spec>/ as Markdown files that any editor opens: index.md (status, decisions with their options and answers, all approvals, to-dos, comments, links), one <kind>.md per document kind, tasks.md and one file per task with its comments. Where a kind has cards, <kind>.md is the outline of the working cards in <kind>/, which may hold unpublished changes, and <kind>.published.md is the latest published version; without cards <kind>.md is the latest published version. <dir> must be empty or new. Comments, notes and answers may hold private text: check the folder before you share it. The export is one way, it cannot be imported; admin export makes a copy that can.

```
any-sdd export <dir> [flags]
```

### Options

```
  -h, --help[=true|false]   help for export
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

* [any-sdd](any-sdd.md)	 - Spec-driven development service, CLI and MCP server in a single binary

