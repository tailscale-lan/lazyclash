#!/usr/bin/env bash
# Fetch only the current public stable release. Never package a draft or a moving tag.
set -euo pipefail
repo=tailscale-lan/lazyclash
tag=$1
dest=$2
[[ $tag =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]
test "$(gh api "repos/$repo/releases/latest" --jq .tag_name)" = "$tag"
git fetch --no-tags origin "refs/tags/$tag"
sha=$(git rev-parse 'FETCH_HEAD^{commit}')
mkdir -p "$dest"
gh release download "$tag" --repo "$repo" --dir "$dest" \
  --pattern "lazyclash_${tag}_linux_*.tar.gz" --pattern 'lazyclash_linux_*.sha256'
for arch in amd64 arm64; do
  for file in "$dest/lazyclash_${tag}_linux_$arch.tar.gz" "$dest/lazyclash_linux_$arch.sha256"; do
    gh attestation verify "$file" --repo "$repo" --signer-workflow "$repo/.github/workflows/release.yml" \
      --source-ref "refs/tags/$tag" --source-digest "$sha" --deny-self-hosted-runners
  done
done
