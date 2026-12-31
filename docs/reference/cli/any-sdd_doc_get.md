## any-sdd doc get

Print a document body (the latest version unless --version is set)

```
any-sdd doc get <spec> <kind> [flags]
```

### Options

```
      --card int            print only this card and its nested cards (ids come from --toc)
  -h, --help[=true|false]   help for get
      --toc[=true|false]    print only the sections: card id, level, size in characters (nested cards included) and title
      --version int         version to print (default: latest)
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

* [any-sdd doc](any-sdd_doc.md)	 - Put, read and list the versioned documents of a spec

