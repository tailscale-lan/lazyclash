#!/usr/bin/env bash
# Run the actual Go test binaries in an explicitly selected OrbStack Linux VM.
set -euo pipefail
if [[ $# != 1 ]]; then
  printf 'Usage: %s ORBSTACK_VM\n' "$0" >&2
  exit 2
fi
vm=$1
root=$(cd "$(dirname "$0")/.." && pwd)
if [[ -z ${LAZYCLASH_TEST_OUTPUT:-} ]]; then
  exec python3 "$root/scripts/test_artifacts.py" verify-linux -- "$0" "$@"
fi
cd "$root"
command -v orb >/dev/null
orb -m "$vm" sh -ec 'test "$(uname -s)" = Linux; test "$(id -u)" != 0; command -v python3 >/dev/null'
machine_arch=$(orb -m "$vm" uname -m)
case "$machine_arch" in
  aarch64|arm64) goarch=arm64 ;;
  x86_64) goarch=amd64 ;;
  *) printf 'Unsupported VM architecture: %s\n' "$machine_arch" >&2; exit 1 ;;
esac
host_stage=$(mktemp -d "${TMPDIR:-/tmp}/lazyclash-linux.XXXXXX")
linux_stage=
cleanup() {
  result=$?
  trap - EXIT
  if [[ -n $linux_stage ]]; then
    orb -m "$vm" rm -rf -- "$linux_stage" || result=1
  fi
  rm -rf -- "$host_stage"
  exit "$result"
}
trap cleanup EXIT
linux_stage=$(orb -m "$vm" mktemp -d /tmp/lazyclash-linux.XXXXXX)
export CGO_ENABLED=0 GOOS=linux GOARCH="$goarch"
./scripts/project-go list -f '{{.ImportPath}}{{"\t"}}{{.Dir}}' ./... github.com/charmbracelet/ultraviolet/... > "$host_stage/packages"

# Reproduce go test's per-package working directories inside the private VM
# tree, including source inputs for the catalog checks and package fixtures.
module=$(./scripts/project-go list -m -f '{{.Path}}')
project_stage="$host_stage/src/$module"
mkdir -p "$project_stage/scripts"
# The PTY driver launches the real CLI inside each interactive shell.
shell_binary=
if orb -m "$vm" sh -c 'command -v bash && command -v zsh && command -v fish' >/dev/null; then
  cp scripts/shell-integration-pty.py scripts/test_artifacts.py "$project_stage/scripts/"
  ./scripts/project-go build -o "$project_stage/lazyclash" .
  shell_binary="$linux_stage/src/$module/lazyclash"
else
  printf 'Skipping Shell Integration PTYs (requires Bash, Zsh and Fish in the VM).\n'
fi
find internal -name '*.go' ! -name '*_test.go' -print0 |
  COPYFILE_DISABLE=1 tar -cf - --null -T - | tar -xf - -C "$project_stage"
while IFS=$'\t' read -r package source_dir; do
  package_stage="$host_stage/src/$package"
  mkdir -p "$package_stage"
  if [[ -d "$source_dir/testdata" ]]; then
    cp -R "$source_dir/testdata" "$package_stage/"
  fi
done < "$host_stage/packages"
COPYFILE_DISABLE=1 tar -cf - -C "$host_stage" src | orb -m "$vm" tar -xf - -C "$linux_stage"

index=0
while IFS=$'\t' read -r package source_dir <&3; do
  index=$((index + 1))
  testbin="$host_stage/$index.test"
  printf 'Build Linux/%s tests: %s\n' "$goarch" "$package"
  ./scripts/project-go test -c -o "$testbin" "$package"
  if [[ -f "$testbin" ]]; then
    orb -m "$vm" sh -c 'umask 077; cat > "$1"; chmod 700 "$1"' sh "$linux_stage/$index.test" < "$testbin"
    printf 'Run in Linux VM: %s\n' "$package"
    # Allow the full TUI layout matrix to finish on the dedicated Linux VM.
    orb -m "$vm" -w "$linux_stage/src/$package" env LAZYCLASH_TEST_SHELL_BINARY="$shell_binary" \
      "$linux_stage/$index.test" -test.v -test.timeout=15m </dev/null
  fi
done 3< "$host_stage/packages"
printf 'Actual Linux test execution passed (%s, %s).\n' "$vm" "$goarch"
