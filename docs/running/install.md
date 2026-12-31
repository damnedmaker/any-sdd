# Install

What you need:

| Need | Required or optional |
|------|----------------------|
| The `any-sdd` binary or its container image | Required. SQLite is built in: no database server, no login |
| PostgreSQL | Optional: instead of SQLite, needed for several replicas |
| An OIDC provider | Optional for local use; required to serve beyond loopback (unless `--insecure`) |
| [any-rag](../guides/rag.md) | Optional: only for text search over specs |
| An MCP client (your agent) | Optional: the [CLI](../quickstart/1-first-spec.md) and [web UI](web-ui.md) work without one |
| Docker or Kubernetes | Optional: only for the container image or the [chart](kubernetes.md) |

Go is required only to build from source.

From source: `go install github.com/damnedmaker/any-sdd/cmd/any-sdd@latest`.

Each release also publishes one zip per platform (linux, darwin and windows on amd64 and arm64) and `checksums.txt` (SHA256) on the [releases page](https://github.com/damnedmaker/any-sdd/releases). From v0.45.0 the release is signed with cosign; [Check a release](../../README.md#check-a-release) shows how to verify it. A zip holds the binary (`any-sdd`, `any-sdd.exe` on Windows), `LICENSE`, `README.md` and `THIRD_PARTY_NOTICES/`. Replace the version and platform:

```sh
version=0.32.0
platform=linux_amd64
base=https://github.com/damnedmaker/any-sdd/releases/download/v$version
curl -fsSLO "$base/any-sdd_${version}_${platform}.zip"
curl -fsSLO "$base/checksums.txt"
sha256sum --check --ignore-missing checksums.txt   # shasum -a 256 --check --ignore-missing on macOS
unzip "any-sdd_${version}_${platform}.zip" -d any-sdd-$version
mkdir -p ~/.local/bin
install -m 0755 any-sdd-$version/any-sdd ~/.local/bin/any-sdd
any-sdd version
```

The binary needs no cgo and no runtime. The container image is `ghcr.io/damnedmaker/any-sdd:<version>`; see [service](../quickstart/service.md#container).

## Update

From v0.49.0:

```sh
any-sdd self-update --check          # print this version and the newest one
any-sdd self-update                  # install the newest release
any-sdd self-update --version X.Y.Z  # install this one
```

It downloads the zip from GitHub, checks that this repository's release workflow signed `checksums.txt` at that version's tag and that the zip matches, and only then replaces the binary. On any failure the old binary stays. It needs to write to the directory of the binary, reach `github.com`, its download host and `tuf-repo-cdn.sigstore.dev` (the Sigstore keys), and uses no GitHub token. It replaces the file whatever installed it, so mise or Homebrew go on showing the version they installed.

After an update to a newer release the new binary runs `migrate` with the same `--config`, `--tenant` and other global flags. That covers one database: PostgreSQL, or the SQLite file of the selected tenant if it exists. The files of other tenants are migrated when they are next opened. Nothing is migrated with `remote.url` set. If the migration fails, the command exits non-zero and the new binary stays. Restart running servers and MCP clients: they keep the old release until then, and [back up first](../guides/operations.md#backups). Agent skills that `any-sdd skills install` wrote are not updated: run it again.

- **Container:** refused; update the image. A container is recognised by `/.dockerenv`, `/run/.containerenv`, `/var/run/secrets/kubernetes.io/serviceaccount`, or the variable `container` or `KUBERNETES_SERVICE_HOST`. One where none of these is visible (sudo drops variables) is not detected, and the update is lost with the container.
- **`go install`:** refused; it prints the `go install` command to run.
- **Older release:** refused without `--allow-downgrade`, since it may not open a database that a newer release migrated. Run [`migrate down`](../guides/operations.md#migrations) with the newer binary first. Releases before v0.49.0 have no `self-update` to come back with.
- **Before v0.45.0:** those releases are not signed. `--version X.Y.Z --allow-downgrade --skip-signature` installs one on its checksum alone.

Release and `go install` binaries look for a newer release at most once a day, when a command starts, and print one line on stderr if there is one. The day is kept in the user cache directory; without a writable one there is no check. Turn it off with `update.notice: false` or `ANY_SDD_UPDATE__NOTICE=false`.

Next: [pick a mode](README.md).
