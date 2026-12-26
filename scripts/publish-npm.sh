#!/usr/bin/env bash
# Run only after the release and both local npm installs have been verified.
set -euo pipefail
version=${1#v}
directory=$2
[[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]
registry=https://registry.npmjs.org
metadata=$(mktemp)
trap 'rm -f "$metadata"' EXIT
packages=(@nelvko/lazyclash-linux-x64 @nelvko/lazyclash-linux-arm64 lazyclash)
files=()
urls=()
integrities=()

# A retry can encounter immutable versions from a previous attempt.
# Detect conflicts (including the original combined package) before any uploads.
for name in "${packages[@]}"; do
  filename=${name#@}
  file="$directory/${filename//\//-}-$version.tgz"
  url="$registry/${name//\//%2f}/$version"
  integrity="sha512-$(openssl dgst -sha512 -binary "$file" | openssl base64 -A)"
  status=$(curl -sS --retry 3 -o "$metadata" -w '%{http_code}' "$url")
  case "$status" in
    404) ;;
    200)
      if ! jq -e --arg integrity "$integrity" '.dist.integrity == $integrity' "$metadata" >/dev/null; then
        echo "Different bytes already published for $name@$version" >&2
        exit 1
      fi
      echo "Verified existing $name@$version"
      continue ;;
    *) echo "Cannot check $name@$version (HTTP $status)" >&2; exit 1 ;;
  esac
  files+=("$file")
  urls+=("$url")
  integrities+=("$integrity")
done

# Never advertise the launcher before both platform tarballs are available.
for i in "${!files[@]}"; do
  npm publish "${files[i]}" --registry="$registry" --ignore-scripts --access public --tag latest
  for delay in 0 2 5 10 20; do
    sleep "$delay"
    if curl -fsS "${urls[i]}" | jq -e --arg integrity "${integrities[i]}" '.dist.integrity == $integrity' >/dev/null; then
      continue 2
    fi
  done
  echo "Cannot verify public integrity of ${files[i]}" >&2
  exit 1
done
