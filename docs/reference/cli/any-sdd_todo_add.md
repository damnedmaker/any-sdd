## any-sdd todo add

Add a to-do with a title and instructions

```
any-sdd todo add <spec|task> [flags]
```

### Options

```
      --body string         instructions (markdown)
      --file string         read the instructions from FILE, - for stdin
  -h, --help[=true|false]   help for add
      --task strings        task of the spec that waits for this to-do, repeatable
      --title string        what to do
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

* [any-sdd todo](any-sdd_todo.md)	 - To-dos: what only a person can do for a spec

