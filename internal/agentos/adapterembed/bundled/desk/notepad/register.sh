#!/usr/bin/env bash
set -euo pipefail
export BASHY_HINTS=off
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
# Shared desk modules come from the local Go module proxy, never a sibling path.
. "$here/../register-modules.sh"
bin=${XDG_CACHE_HOME:-$HOME/.cache}/bashy/desk-notepad/notepad
# go.exe would write a /c/... output below C:\c.
bin=$(desk_host_path "$bin")
mkdir -p "$(dirname "$bin")"
(cd "$here" && GOWORK=off CGO_ENABLED=0 go build -trimpath -o "$bin" .)

runner=${BASHY_BIN:-bashy}
name=${1:-notepad}

# Register command for atlas entry and CLI invocation
guide=$("$runner" --bashsharp "$here/notepad.bsh" --skill 2>/dev/null || cat << 'EOF'
View and edit any content as text (txt, md, html, json, PDF->text).
Agent drives via command/API (add, open, show, set, list, share, close); human edits Markdown in loopback page.
EOF
)

atlas_args=()
atlas_rows=$(cd "$here/../kit" && GOWORK=off go run ./cmd/atlas notepad 0)
while IFS= read -r row; do atlas_args+=(--set "$row"); done <<< "$atlas_rows"
"$runner" commands add "$name" --force \
  --set "exec.0=$runner" --set exec.1=--bashsharp --set "exec.2=$here/notepad.bsh" \
  --set synopsis='Desk notepad: view any content as text, edit Markdown in loopback page, agent show/set/list/share' \
  --set "long=$guide" \
  --set group=platform \
  --set effects.0=read --set effects.1=write --set effects.2=exec --set effects.3=net \
  --set args.flags.0.name=json --set args.flags.0.type=bool \
  --set args.flags.1.name=id --set args.flags.1.type=string \
  --set args.flags.2.name=title --set args.flags.2.type=string \
  --set args.flags.3.name=body --set args.flags.3.type=string \
  --set args.flags.4.name=file --set args.flags.4.shorthand=f --set args.flags.4.type=string \
  --set args.flags.5.name=format --set args.flags.5.type=string \
  --set args.flags.6.name=addr --set args.flags.6.type=string \
  --set args.flags.7.name=data --set args.flags.7.type=string \
  --set args.flags.8.name=prefix --set args.flags.8.type=string \
  --set args.flags.9.name=key --set args.flags.9.type=string \
  --set args.flags.10.name=break --set args.flags.10.type=string \
  --set args.flags.11.name=to --set args.flags.11.type=string \
  --set args.flags.12.name=output --set args.flags.12.shorthand=o --set args.flags.12.type=string \
  --set args.flags.13.name=base-rev --set args.flags.13.type=string \
  --set args.flags.14.name=rev --set args.flags.14.type=string \
  --set args.positionals.0.name=verb \
  "${atlas_args[@]}" \
  --set args.positionals.1.name=id \
  --set args.positionals.2.name=revision

# Register skill
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
printf '%s\n' "$guide" > "$tmp/SKILL.md"
"$runner" --bashsharp "$here/notepad.bsh" --contract > "$tmp/skill.dhnt" 2>/dev/null || true
"$runner" skill add "$tmp" --force 2>/dev/null || true

# Register through the public shaped-app path used by external apps.
"$runner" app add "$name" --type shaped --source "$here" \
  --label "Notepad" --icon "📝" --tip "View and edit notes in Markdown, HTML, JSON, PDF" --force

echo "Registered $name -> $bin as a shaped app"
