#!/usr/bin/env bash
# Chart check: exactly one chart, lint and template pass for the default and the
# Postgres+Ingress values, the chart renders no Secret object, and the guards
# refuse unsafe combinations. Needs helm only (no cluster).
set -euo pipefail

chart=charts/any-sdd
pg=$chart/ci/postgres-ingress-values.yaml
base="--set insecure=true"

n=$(git ls-files | grep -Ec '(^|/)Chart\.yaml$' || true)
[ "$n" = 1 ] || { echo "want exactly one chart, found $n" >&2; exit 1; }

for args in "" "-f $pg"; do
  # shellcheck disable=SC2086
  helm lint --strict $chart $args
  # shellcheck disable=SC2086
  out=$(helm template rel $chart $args)
  if grep -q '^kind: Secret$' <<<"$out"; then
    echo "chart renders a Secret; secrets are referenced by name only" >&2
    exit 1
  fi
done

out=$(helm template rel $chart -f $pg)
grep -q '^kind: Ingress$' <<<"$out" || { echo "ingress values rendered no Ingress" >&2; exit 1; }
grep -q 'secretKeyRef' <<<"$out" || { echo "postgres values reference no Secret" >&2; exit 1; }
grep -q 'path: /readyz' <<<"$out" || { echo "readiness probe missing" >&2; exit 1; }
grep -q 'imagePullSecrets:' <<<"$out" || { echo "imagePullSecrets values rendered no imagePullSecrets" >&2; exit 1; }
grep -q 'enableServiceLinks: false' <<<"$out" || { echo "pod spec must set enableServiceLinks: false" >&2; exit 1; }
grep -q 'name: migrate' <<<"$out" || { echo "postgres values rendered no migrate initContainer" >&2; exit 1; }
out=$(helm template rel $chart)
! grep -q 'name: migrate' <<<"$out" || { echo "sqlite values rendered a migrate initContainer" >&2; exit 1; }
out=$(helm template rel $chart --set notify.token.enabled=true,notify.token.secretName=wake)
grep -q 'secretName: wake' <<<"$out" || { echo "notify.token.secretName mounts no Secret" >&2; exit 1; }
! grep -q 'serviceAccountToken' <<<"$out" || { echo "notify.token.secretName still projects a ServiceAccount token" >&2; exit 1; }

out=$(helm template rel $chart --set issues.github.token.secretName=gh,issues.gitlab.token.secretName=gl)
for s in gh:GITHUB:github gl:GITLAB:gitlab; do
  IFS=: read -r secret env site <<<"$s"
  grep -q "secretName: $secret\$" <<<"$out" || { echo "issues.$site.token.secretName mounts no Secret" >&2; exit 1; }
  grep -q "mountPath: /var/run/secrets/any-sdd-issues-$site\$" <<<"$out" || { echo "$site token is not mounted" >&2; exit 1; }
  grep -A1 "name: ANY_SDD_ISSUES__${env}__TOKEN_FILE" <<<"$out" | grep -q "/var/run/secrets/any-sdd-issues-$site/token" ||
    { echo "$site token_file is not wired" >&2; exit 1; }
done
out=$(helm template rel $chart)
! grep -q 'any-sdd-issues-\|ANY_SDD_ISSUES' <<<"$out" || { echo "default values mount an issue token" >&2; exit 1; }

out=$(helm template rel $chart -f $pg --set database.unsafeAllowNewerSchema=true)
n=$(grep -c 'name: ANY_SDD_DATABASE__UNSAFE_ALLOW_NEWER_SCHEMA' <<<"$out")
[ "$n" = 2 ] || { echo "unsafeAllowNewerSchema must reach the server and the migrate initContainer" >&2; exit 1; }

must_fail() {
  if helm template rel $chart $base "$@" >/dev/null 2>&1; then
    echo "expected failure: $*" >&2
    exit 1
  fi
}
must_fail --set ingress.enabled=true
must_fail --set database.driver=postgres
must_fail --set replicaCount=2
must_fail --set unknown=1
echo "chart ok"
