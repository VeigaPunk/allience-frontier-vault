#!/bin/sh
# What the guard asks about and what it lets through.
set -eu
cd -- "$(dirname -- "$0")"
failed=0
check() { # ask|pass TOOL FIELD JSON-ESCAPED-VALUE
  out=$(printf '{"tool_name":"%s","tool_input":{"%s":"%s","description":"about afv get"},"tool_use_id":"x"}' "$2" "$3" "$4" | sh ./guard.sh)
  case $1:$out in
    pass:) ;;
    ask:'{"hookSpecificOutput":'*'"permissionDecision":"ask"'*) ;;
    *) echo "expected $1: $4 -> $out" >&2; failed=1 ;;
  esac
}
ask() { check ask Bash command "$1"; }
pass() { check pass Bash command "$1"; }

ask 'afv get GitHub/token'
ask '~/.local/bin/afv get GitHub/token'
ask 'cd /tmp && afv get GitHub/token'
ask 'true\nafv get GitHub/token'
ask '\"afv\" get GitHub'
ask 'echo $(afv get GitHub/token)'
ask 'echo \"$(afv get GitHub/token)\"'
ask 'afv get GitHub/token > /tmp/x; cat /tmp/x'
ask 'afv get GitHub/token | cat'
ask 'afv get GitHub/token | base64 -w0'
ask 'afv get A | docker login --password-stdin h; afv get B'
ask 'afv get A || true'
ask 'afv \\\n get A'
ask 'afv run --no-mask -e T=A -- env'
ask 'echo {} | afv bridge'
ask 'xxd ~/.config/afv/key'
check ask Read file_path /home/me/.config/afv/key
check ask Read file_path /home/me/.local/share/afv/store

pass 'ls -la'
pass 'afv ls --json github'
pass 'afv show --json Dev/GitHub'
pass 'afv run -e T=GitHub/token -- sh -c '"'"'curl -H \"Authorization: Bearer $T\" https://api.github.com/user'"'"
pass 'afv get ITEM | docker login -u NAME --password-stdin HOST'
pass 'afv get GitHub/password | wl-copy'
pass 'afv set Dev/Stripe/password --generate'
pass 'printf %s \"$OP_SERVICE_ACCOUNT_TOKEN\" | afv login'
pass 'go test ./afv/...'
check pass Read file_path /src/afv/README.md
[ $failed = 0 ] && echo "guard ok"
