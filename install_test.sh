#!/bin/sh
# Installer round trip in a throwaway prefix.
set -eu
cd -- "$(dirname -- "$0")"
PREFIX=$(mktemp -d)
export PREFIX
trap 'rm -rf -- "$PREFIX"' EXIT
expect() { # EXIT PATTERN ARGS…
  want=$1 pattern=$2; shift 2
  code=0; out=$(./install.sh "$@" 2>&1) || code=$?
  case $code:$out in "$want:"$pattern) ;; *) echo "install.sh $*: got $code: $out" >&2; exit 1 ;; esac
}
expect 1 'absent:*' --check
expect 0 'would install*' --dry-run
[ ! -e "$PREFIX/bin/afv" ]
expect 0 'installed*'
expect 0 'up to date*'
expect 0 'up to date*' --check
"$PREFIX/bin/afv" --version
expect 0 'removed*' --uninstall
expect 0 'not installed*' --uninstall
echo 'echo other' >"$PREFIX/bin/afv"; chmod +x "$PREFIX/bin/afv"
expect 1 'refusing*'
expect 1 'refusing*' --uninstall
expect 2 'unknown*' --nope
echo "installer ok"
