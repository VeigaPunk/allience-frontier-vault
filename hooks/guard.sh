#!/bin/sh
# Claude Code PreToolUse hook: ask the user before a tool call that would put a secret of afv in
# the conversation. Silent for everything else. It catches mistakes; it is not a sandbox.
input=$(cat)
case $input in *afv*) ;; *) exit 0 ;; esac

ask() {
  printf '{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"ask","permissionDecisionReason":"%s"}}\n' "$1"
  exit 0
}

# The value of "command" or "file_path", with JSON escapes undone as far as matters here.
# Quotes go, so that "afv" get and a path in quotes look like the plain ones.
call=$(printf %s "$input" | tr '\n' ' ' |
  sed -nE 's/.*"tool_input"[[:space:]]*:[[:space:]]*\{(.*)/\1/p' |
  grep -oE '"(command|file_path)"[[:space:]]*:[[:space:]]*"([^"\\]|\\.)*"' | head -n 1 |
  sed -E 's/^"[a-z_]+"[[:space:]]*:[[:space:]]*"//; s/"$//; s/\\\\\\n/ /g; s/\\n/;/g; s/\\t/ /g; s/\\"//g; s/\\\\//g' |
  tr -d "'")

case $call in
  *afv/key* | *share/afv/store*) ask "This opens the encrypted store of afv or its key." ;;
esac

# One simple command per line; a pipe stays on the line of the command that feeds it.
printf '%s\n' "$call" | sed -E 's/\|\|/;/g; s/&&/;/g' | tr ';&' '\n\n' | {
  while IFS= read -r line; do
    if printf '%s\n' "$line" | grep -qE '(^|[^[:alnum:]_.-])afv[[:space:]]+run[[:space:]].*--no-mask'; then
      ask "afv run --no-mask shows secrets in the output, and so in the conversation."
    fi
    printf '%s\n' "$line" | grep -qE '(^|[^[:alnum:]_.-])afv[[:space:]]+(get|bridge)([[:space:]]|$)' || continue
    # Fine only when a program that does not print its input takes the value.
    next=$(printf '%s\n' "$line" | sed -nE 's/.*afv[[:space:]]+get[^|)`]*\|[[:space:]]*([^[:space:]]+).*/\1/p')
    case ${next##*/} in
      '' | awk | base64 | bat | cat | cut | fold | grep | head | hexdump | jq | less | more | nl | od | perl | \
        python* | rev | sed | sh | bash | sort | strings | tail | tee | tr | xargs | xxd)
        ask "This can print a secret of afv in the conversation. afv run -e NAME=REF -- CMD uses it without showing it." ;;
    esac
  done
}
exit 0
