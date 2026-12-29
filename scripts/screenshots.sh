#!/usr/bin/env bash
# Writes the terminal pictures of the docs (docs/images/*.svg): seeds a
# throwaway demo with invented data, runs the commands of the numbered path
# against it, draws each command with its output as SVG and copies the same
# text into the ```text block under every Markdown reference to the picture.
# It runs with an empty HOME and no ANY_* settings from outside.
# ANY_DOCS_DENYLIST may name a file of words that must not be pictured.
# Usage: scripts/screenshots.sh <any-sdd binary> | --list
set -euo pipefail
shopt -s inherit_errexit
names=(first-spec decision decision-tree graph mcp service rag-config)
if [ "${1:-}" = --list ]; then
  printf 'docs/images/%s.svg\n' "${names[@]}"
  exit
fi
bin=$(cd "$(dirname "$1")" && pwd)/$(basename "$1")
cd "$(dirname "$0")/.."
repo=$PWD
port=${SCREENSHOTS_PORT:-17890}
deny=${ANY_DOCS_DENYLIST:-}
if [ -n "$deny" ]; then
  [ -s "$deny" ] || { echo "screenshots: ANY_DOCS_DENYLIST is empty or missing" >&2; exit 1; }
  deny=$(realpath "$deny")
fi

work=$(mktemp -d)
server=
trap '[ -z "$server" ] || kill "$server" 2>/dev/null || true; rm -rf "$work"' EXIT
for v in $(compgen -e); do
  case $v in ANY_* | XDG_*) unset "$v" ;; esac
done
mkdir -p "$work/bin" "$work/home/demo" "$work/out"
ln -s "$bin" "$work/bin/any-sdd"
export HOME=$work/home PATH="$work/bin:$PATH" LC_ALL=C
cd "$HOME/demo"

# shot <name> <command>: run the command, keep it and its output, draw both.
shot() {
  local out text cols rows y=30 line color
  out=$(eval "$2" | expand)
  [ -n "$out" ] || { echo "screenshots: $1 printed nothing" >&2; exit 1; }
  text="\$ $2"$'\n'"$out"
  if [ -n "$deny" ] && grep -qiF -f "$deny" <<<"$text"; then
    echo "screenshots: a denied word is in $1" >&2
    exit 1
  fi
  printf '%s\n' "$text" >"$work/out/$1.txt"
  cols=$(awk '{if (length > n) n = length} END {print n}' <<<"$text")
  rows=$(wc -l <<<"$text")
  {
    printf '<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" font-family="ui-monospace, Menlo, Consolas, monospace" font-size="14">\n' \
      $((cols * 9 + 32)) $((rows * 20 + 24))
    printf '<rect width="100%%" height="100%%" rx="8" fill="#0a0f10"/>\n'
    color='#9ccfd6'
    while IFS= read -r line; do
      line=$(sed 's/&/\&amp;/g; s/</\&lt;/g; s/>/\&gt;/g' <<<"$line")
      printf '<text x="16" y="%d" fill="%s" xml:space="preserve">%s</text>\n' "$y" "$color" "$line"
      y=$((y + 20))
      # A command ends on its first line without a trailing backslash or pipe.
      [[ $line == *\\ || $line == *\| ]] || color='#dde7e9'
    done <<<"$text"
    echo '</svg>'
  } >"$work/out/$1.svg"
  [ "$(wc -c <"$work/out/$1.svg")" -le 300000 ] || { echo "screenshots: $1 is over 300 kB" >&2; exit 1; }
}

serve() {
  # A server already there would answer /readyz and be seeded in place of ours.
  if (exec 3<>"/dev/tcp/127.0.0.1/$port") 2>/dev/null; then
    echo "screenshots: port $port is in use, set SCREENSHOTS_PORT" >&2
    exit 1
  fi
  any-sdd serve --listen "127.0.0.1:$port" 2>"$work/serve.log" &
  server=$!
  curl -sf -o /dev/null --retry 30 --retry-delay 1 --retry-connrefused "http://127.0.0.1:$port/readyz"
  kill -0 "$server"
}
stop() { kill "$server"; wait "$server" || true; server=; }
post() { curl -sf -o /dev/null -X POST "$api/$1" -H 'Content-Type: application/json' -d "$2"; }
api=http://127.0.0.1:$port/api/v1

# Steps 1 to 4 share one database, as in the docs.
export ANY_SDD_DATABASE__URL="file:$PWD/path.db"
any-sdd spec create notes-page --title "Release notes page" >/dev/null
any-sdd card add notes-page plan --title "Release notes page" --body "One page that lists releases." >/dev/null
shot first-spec 'any-sdd outline get notes-page plan'

serve
post decisions '{"target":"notes-page","question":"Where do the notes come from?","options":["The changelog file","Written by hand"],"recommended":0}'
# shellcheck disable=SC2016 # $api is shown as typed and expanded by eval
list='curl -s "$api/decisions?spec=notes-page" |
  tr "," "\n" | grep -E "\"(question|state)\""'
shot decision "$list"
post decisions '{"target":"notes-page","question":"Which entries are shown?","options":["All releases","The last ten"],"recommended":1,"parent":1,"parent_option":1}'
shot decision-tree "$list"
post decisions/1/decide '{"chosen":0}'
post decisions/2/decide '{"chosen":1}'
stop

{
  any-sdd task create notes-page --title "Build the page"
  any-sdd task create notes-page --title "Write the template" --part-of T-1
  any-sdd task create notes-page --title "Legal sign-off" --kind blocker
  any-sdd edge add T-1 depends_on T-3
  any-sdd spec update notes-page --status review
  any-sdd approve notes-page --verdict approve --note "scope is clear"
  any-sdd task update T-2 --status in_progress
} >/dev/null
shot graph 'any-sdd graph notes-page'

export ANY_SDD_DATABASE__URL="file:$PWD/mcp-stdio.db"
printf '%s\n' \
  '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"demo","version":"0"}}}' \
  '{"jsonrpc":"2.0","method":"notifications/initialized"}' \
  '{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"spec_create","arguments":{"name":"from-mcp","title":"Created over MCP"}}}' |
  any-sdd mcp >/dev/null 2>&1
shot mcp 'any-sdd spec list'

export ANY_SDD_DATABASE__URL="file:$PWD/service.db"
serve
post specs '{"name":"api-demo","title":"API demo","labels":[]}'
# shellcheck disable=SC2016
shot service 'curl -s "$api/specs" |
  tr "," "\n" | grep -E "\"(name|title|status)\""'
stop

mkdir .any-sdd
printf 'rag:\n  url: http://any-rag.example.com\n  collection: sdd\nserver:\n  roles: [api, mcp, worker]\n' >.any-sdd/config.yaml
shot rag-config 'any-sdd config validate'

# Publish only when every picture was made.
mkdir -p "$repo/docs/images"
cd "$repo"
for n in "${names[@]}"; do
  cp "$work/out/$n.svg" "docs/images/$n.svg"
  grep -rlE "^!\[.+\]\([^)]*images/$n\.svg\)$" README.md docs | while read -r md; do
    awk -v ref="images/$n.svg)" -v txt="$work/out/$n.txt" '
      skip { if ($0 == "```") { skip = 0; print } next }
      /^!\[/ && index($0, ref) { want = 1 }
      want && $0 == "```text" {
        print
        while ((getline l < txt) > 0) print l
        close(txt)
        skip = 1; want = 0; next
      }
      { print }' "$md" >"$work/md"
    cp "$work/md" "$md"
  done
done
echo "screenshots: ${#names[@]} pictures written" >&2
