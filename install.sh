#!/bin/sh
# Build and install afv, or remove it. Never touches your login or shell configuration.
#   ./install.sh                     install to ~/.local/bin/afv
#   PREFIX=/usr/local ./install.sh   install to /usr/local/bin/afv
#
# Options (one at most):
#   --fetch-go    without Go, download the official one, use it for this build and delete it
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
  install | --fetch-go | --check | --dry-run | --uninstall) ;;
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

have_go() { command -v go >/dev/null 2>&1; }
have_go || [ "$mode" = --fetch-go ] || {
  echo "building afv needs Go: https://go.dev/dl, or run ./install.sh --fetch-go" >&2
  exit 1
}
tmp=$(mktemp -d)
staged=
trap 'rm -rf -- "$tmp"; [ -z "$staged" ] || rm -f -- "$staged"' EXIT

if ! have_go; then
  go=go1.27.5
  case $(uname -s)-$(uname -m) in # checksums from https://go.dev/dl
    Linux-x86_64) go=$go.linux-amd64 sum=174b28eaedab04ef98bf14ee72d24122d14f66fcde618c76028b61d9f88fff91 ;;
    Linux-aarch64 | Linux-arm64) go=$go.linux-arm64 sum=6646f0fca41f88090aef3ebbfc2b93a80b33c329f16f8a140302809eea0ebbdb ;;
    Darwin-x86_64) go=$go.darwin-amd64 sum=830cfc7aa9cac957f03908131bee2a0e0e5d5b22f1596e2b5dcdd8740e1ee597 ;;
    Darwin-arm64) go=$go.darwin-arm64 sum=fc3e42ad253316ca380b8c79650e5949a2070035240bcba14020400eef19d2b0 ;;
    *) echo "no Go download for $(uname -sm); install Go: https://go.dev/dl" >&2; exit 1 ;;
  esac
  echo "downloading $go (70 MB, deleted after the build)" >&2
  curl -fsSL --proto '=https' -o "$tmp/go.tar.gz" "https://go.dev/dl/$go.tar.gz"
  if command -v sha256sum >/dev/null 2>&1; then got=$(sha256sum <"$tmp/go.tar.gz"); else got=$(shasum -a 256 <"$tmp/go.tar.gz"); fi
  [ "${got%% *}" = "$sum" ] || { echo "checksum of $go does not match; nothing installed" >&2; exit 1; }
  tar -xzf "$tmp/go.tar.gz" -C "$tmp"
  PATH=$tmp/go/bin:$PATH
  export PATH GOPATH="$tmp/gopath" GOCACHE="$tmp/gocache" GOFLAGS=-modcacherw GOTOOLCHAIN=local
fi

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
