#!/usr/bin/env bash
# Project hygiene gate: no URL host outside example domains, loopback and a short
# list of public sites; no module of the owner besides any-sdd itself; project
# files, mise tasks exist; every action is
# pinned by SHA. Usage: scripts/check-hygiene.sh (from anywhere inside the repo)
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"
fail=0
bad() { echo "hygiene: $*" >&2; fail=1; }

# Hosts in tracked text files. github.com, gitlab.com and the registries are limited to the
# owner paths this project uses; Go module paths in .go, go.mod and go.sum are
# covered by `go list -m all` below and the licenses job.
public='www.apache.org|json-schema.org|www.w3.org|api.github.com|token.actions.githubusercontent.com' # w3.org: the SVG namespace; api.github.com: issue labels; token.actions: the signing issuer in README
# The README lists the other any projects, one line each, so their public
# repositories may be linked. Links only: the module check below still holds.
siblings='any-rag|any-skills|any-secrets|any-agents-session-operator|any-agents-matrix-connector'
allowed_paths='github\.com/((damnedmaker|szymonrychu)/(any-sdd|'"$siblings"')|gitleaks/gitleaks|google/go-licenses|segmentio/asm|cyberphone/json-canonicalization|in-toto/(attestation|in-toto-golang))|ghcr\.io/szymonrychu/(any-sdd|charts)|ghcr\.io/damnedmaker/(any-sdd|any-rag|charts)|gitlab\.com/example/|ghcr\.io/dexidp/dex|docker\.io/example/|gcr\.io/distroless/'
# Vendored minified assets (htmx, cytoscape) and the vendored font licenses
# embed third-party URLs we do not control.
# The selfupdate test data is a real signature with its trust root.
scan() { git ls-files -z -- . ':!internal/selfupdate/testdata/*' ':!*_test.go' ':!internal/web/static/*.min.js' ':!tools/browser/package-lock.json' ':!internal/web/static/fonts/*' ':!docs/demo/static/fonts/*' "$@" | xargs -0 grep -IhoE "$pat" | sort -u; }
host_of() { sed -E 's#^https?://##; s#[/?\#].*##; s#.*@##; s#[^A-Za-z0-9.-].*##'; }
pat='https?://[^][[:space:]"'"'"'<>()`]+'
for h in $(scan | host_of | sort -u); do
  case $h in
    localhost | any-rag | 127.0.0.1 | 0.0.0.0 | example.com | *.example.com | *.invalid | github.com | gitlab.com | ghcr.io | docker.io | gcr.io) ;;
    *) printf '%s\n' "$h" | grep -qxE "$public" || bad "host $h is neither an example domain nor an allowed public site" ;;
  esac
done
pat='(ghcr\.io|docker\.io|quay\.io|gcr\.io|public\.ecr\.aws|registry[A-Za-z0-9.-]*\.[a-z]+|github\.com|gitlab\.com)/[A-Za-z0-9_.-]+(/[A-Za-z0-9_.-]+)?'
for r in $(scan ':!*.go' ':!go.mod' ':!go.sum'); do
  printf '%s\n' "$r" | grep -qE "^($allowed_paths)" || bad "reference $r is not an allowed registry or owner path"
done

mod=$(go list -m)
others=$(go list -m all | awk '{print $1}' | grep -E '^github\.com/(damnedmaker|szymonrychu)/' | grep -vx "$mod" || true)
[ -z "$others" ] || bad "depends on sibling modules: $others"

for f in LICENSE AGENTS.md MEMORY.md ROADMAP.md CHANGELOG.md mise.toml; do
  [ -s "$f" ] || bad "$f missing"
done
for t in install test test:critical lint fmt; do
  grep -qE "^\[tasks\.\"?$t\"?\]" mise.toml || bad "mise task $t missing"
done

unpinned=$(grep -hE '^\s*-?\s*uses:' .github/workflows/*.yml | grep -vE '@[0-9a-f]{40}( |$)' || true)
[ -z "$unpinned" ] || bad "actions not pinned by SHA: $unpinned"

[ "$fail" = 0 ] && echo "hygiene ok"
exit "$fail"
