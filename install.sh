#!/bin/sh
# Build and install afv, or remove it. Never touches your login or shell configuration.
#   ./install.sh                     install to ~/.local/bin/afv
#   PREFIX=/usr/local ./install.sh   install to /usr/local/bin/afv
#
# Options (one at most):
#   --check       report whether the installed copy matches this checkout
#   --dry-run     say what would happen without writing
#   --uninstall   remove the installed copy, keep the login (afv logout removes that)
#   -h, --help    show this help
#
# Exit codes: 0 done or up to date · 1 refused, or --check found a difference · 2 bad usage
set -eu

[ $# -le 1 ] || { echo "one option at most" >&2; exit 2; }
mode=${1:-install}
case $mode in
  install | --check | --dry-run | --uninstall) ;;
  -h | --help) awk 'NR > 1 { if (!/^#/) exit; sub(/^# ?/, ""); print }' "$0"; exit 0 ;;
  *) echo "unknown option: $mode" >&2; exit 2 ;;
esac

target=${PREFIX:-$HOME/.local}/bin/afv
state=absent
if [ -e "$target" ] || [ -L "$target" ]; then
  case $("$target" --version 2>/dev/null || :) in "afv "*) state=outdated ;; *) state=foreign ;; esac
fi
if [ $state = foreign ] && [ "$mode" != --check ]; then
  echo "refusing to touch $target: it is not afv" >&2
  exit 1
fi

if [ "$mode" = --uninstall ]; then
  if [ $state = absent ]; then echo "not installed: $target"; else rm -f -- "$target"; echo "removed $target"; fi
  exit 0
fi

command -v go >/dev/null 2>&1 || { echo "building afv needs Go: https://go.dev/dl" >&2; exit 1; }
tmp=$(mktemp -d)
staged=
trap 'rm -rf -- "$tmp"; [ -z "$staged" ] || rm -f -- "$staged"' EXIT
(cd -- "$(dirname -- "$0")" && CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags='-s -w' -o "$tmp/afv" .)
if [ $state = outdated ] && cmp -s "$tmp/afv" "$target"; then state=current; fi

case $mode:$state in
  *:current) echo "up to date: $target" ;;
  --check:*) echo "$state: $target"; exit 1 ;;
  --dry-run:*) echo "would install $target" ;;
  *)
    mkdir -p -- "${target%/*}"
    staged=$target.$$
    cp -- "$tmp/afv" "$staged"
    chmod 755 "$staged"
    mv -f -- "$staged" "$target"
    staged=
    echo "installed $target"
    ;;
esac
