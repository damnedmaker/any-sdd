#!/usr/bin/env bash
# Upgrade test (mise run test:upgrade), for changes that add or change a migration
# since the newest released tag HEAD contains: that release writes data, this
# tree reads it, then the release starts on the migrated database again, as a
# rollback after a failed upgrade would, and keeps serving reads and writes.
# A release that refuses newer data, on a database this tree moved to a newer
# migration version, is first checked to refuse, then started with
# database.unsafe_allow_newer_schema; else it starts without it.
# SQLite always runs; PostgreSQL too when ANY_SDD_TEST_POSTGRES_URL names an
# empty database. Needs git with the release tags, go, curl and jq.
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"
repo=$PWD
port=${UPGRADE_PORT:-18190}
api=http://127.0.0.1:$port/api/v1
pg=${ANY_SDD_TEST_POSTGRES_URL:-}
die() { echo "upgrade test: $*" >&2; exit 1; }

# Tags on HEAD are left out: that is the release under test, not the previous one.
tags=$(git tag --list 'v*' --merged HEAD --no-contains HEAD --sort=-v:refname)
tag=$(grep -m1 -xE 'v[0-9]+\.[0-9]+\.[0-9]+' <<<"$tags") ||
  die "no release tag found; fetch the tags and the full history"

tmp=$(mktemp -d)
server=
stop() {
  [ -z "$server" ] || { kill "$server" 2>/dev/null || true; wait "$server" 2>/dev/null || true; }
  server=
}
cleanup() {
  local code=$?
  stop
  [ "$code" = 0 ] || tail -n 40 "$tmp/serve.log" >&2 2>/dev/null || true
  rm -rf "$tmp"
}
trap cleanup EXIT

mkdir "$tmp/src"
git archive "$tag" | tar -x -C "$tmp/src"
same() { diff -rq "$tmp/src/internal/migrations/$1" "$repo/internal/migrations/$1" >/dev/null; }
if same sqlite && same postgres; then
  echo "upgrade test: skipped, no migration added or changed since $tag"
  exit 0
fi

go -C "$tmp/src" build -o "$tmp/old" ./cmd/any-sdd
go build -o "$tmp/new" ./cmd/any-sdd
refuses=
if grep -q unsafe_allow_newer_schema "$tmp/src/internal/config/config.go"; then refuses=1; fi

# Neither binary may pick up a config file or setting of the caller.
for v in $(compgen -e | grep '^ANY_SDD_' || true); do unset "$v"; done
export HOME=$tmp XDG_CONFIG_HOME=$tmp ANY_SDD_VIEWS__LISTEN=127.0.0.1:$((port + 1))
cd "$tmp"

start() { # start <binary>
  "$1" serve --listen "127.0.0.1:$port" >"$tmp/serve.log" 2>&1 &
  server=$!
  curl -fs -o /dev/null --retry 60 --retry-delay 1 --retry-connrefused "http://127.0.0.1:$port/readyz"
  kill -0 "$server" || die "the server exited; is port $port taken?"
}
send() { # send <method> <path> <json>
  curl -fsS -o /dev/null -X "$1" "$api/$2" -H 'Content-Type: application/json' -d "$3" || die "$1 $2 failed"
}
read_all() { # read_all <file>: everything written, one JSON object
  local q
  for q in specs/upgrade specs/upgrade/docs/plan specs/upgrade/approvals 'decisions?spec=upgrade' \
    'tasks?spec=upgrade' 'comments?target=T-1' 'history?spec=upgrade'; do
    curl -fsS "$api/$q" | jq --arg q "$q" '{($q): .}'
  done | jq -s add >"$1"
}
# Every field the writer answered is still there with its value; a newer reader
# may add fields, an array may not gain or lose entries.
keeps() { # keeps <written.json> <read.json>
  jq -en --slurpfile a "$1" --slurpfile b "$2" '
    def keeps($a; $b):
      if ($a | type) == "object" then ($b | type) == "object" and all($a | keys[]; . as $k | keeps($a[$k]; $b[$k]))
      elif ($a | type) == "array" then ($b | type) == "array" and ($a | length) == ($b | length) and all(range($a | length); . as $i | keeps($a[$i]; $b[$i]))
      else $a == $b end;
    keeps($a[0]; $b[0])' >/dev/null || { diff <(jq -S . "$1") <(jq -S . "$2") >&2 || true; die "data changed: $3"; }
}

version() { # version <tree> <driver>: its newest migration
  local f
  f=$(printf '%s\n' "$1/internal/migrations/$2"/*.sql | tail -n 1)
  f=${f##*/}
  echo "$((10#${f%%_*}))"
}

upgrade() { # upgrade <driver> <url>
  export ANY_SDD_DATABASE__DRIVER=$1 ANY_SDD_DATABASE__URL=$2
  unset ANY_SDD_DATABASE__UNSAFE_ALLOW_NEWER_SCHEMA
  echo "== $1: $tag writes"
  start "$tmp/old"
  curl -fsS "$api/specs?include_archived=true" | jq -e '.items == []' >/dev/null || die "the $1 database is not empty"
  send POST specs '{"name":"upgrade","title":"Upgrade test","labels":["ci"]}'
  send POST specs/upgrade/cards '{"kind":"plan","title":"Plan","body":"Written before the upgrade."}'
  send POST decisions '{"target":"upgrade","question":"Keep the data?","options":["Yes","No"],"recommended":0}'
  send POST decisions/1/decide '{"chosen":0,"note":"kept"}'
  # before the approval: a build task added later sends the spec back to review
  send POST tasks '{"spec":"upgrade","title":"Survive the upgrade","body":"Body"}'
  send PATCH specs/upgrade '{"status":"review"}'
  send POST specs/upgrade/approvals '{"verdict":"approve","note":"ok"}'
  send PATCH tasks/1 '{"status":"in_progress"}'
  send POST comments '{"target":"T-1","body":"A comment."}'
  read_all "$tmp/written.json"
  stop

  echo "== $1: this tree reads"
  start "$tmp/new"
  read_all "$tmp/upgraded.json"
  keeps "$tmp/written.json" "$tmp/upgraded.json" "this tree reads $tag data differently"
  stop

  echo "== $1: $tag starts on the migrated database"
  if [ -n "$refuses" ] && [ "$(version "$repo" "$1")" -gt "$(version "$tmp/src" "$1")" ]; then
    if "$tmp/old" migrate >"$tmp/serve.log" 2>&1; then die "$tag opened newer data without the flag"; fi
    grep -q 'newer than version' "$tmp/serve.log" || die "$tag failed for another reason than the newer schema"
    export ANY_SDD_DATABASE__UNSAFE_ALLOW_NEWER_SCHEMA=true
  fi
  start "$tmp/old"
  read_all "$tmp/rolled-back.json"
  keeps "$tmp/written.json" "$tmp/rolled-back.json" "$tag reads differently after the upgrade"
  send PATCH tasks/1 '{"status":"review"}'
  send POST specs '{"name":"after-rollback","title":"Written after the rollback","labels":[]}'
  curl -fsS "$api/tasks/1" | jq -e '.status == "review"' >/dev/null || die "the task update after the rollback was lost"
  curl -fsS "$api/specs/after-rollback" >/dev/null || die "the spec written after the rollback is missing"
  stop
  echo "upgrade test: ok on $1 from $tag"
}

upgrade sqlite "file:$tmp/upgrade.db"
if [ -n "$pg" ]; then upgrade postgres "$pg"; fi
