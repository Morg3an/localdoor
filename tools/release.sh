#!/usr/bin/env bash
# Builds the release tarballs and SHA256SUMS into dist/, one tarball per CPU. Reproducible:
# the same commit gives the same bytes (fixed times, owners, order and Go build flags).
# Usage: tools/release.sh v1.0.0 (make release).
set -euo pipefail
cd "$(dirname "$0")/.."
ver=${1:-}
[[ $ver =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "usage: tools/release.sh vX.Y.Z" >&2; exit 1; }
[[ -z $(git status --porcelain) ]] || { echo "uncommitted changes: commit them first, a release is built from a commit" >&2; exit 1; }
SOURCE_DATE_EPOCH=$(git log -1 --format=%ct)
export SOURCE_DATE_EPOCH CGO_ENABLED=0 GOTOOLCHAIN=auto

rm -rf dist
mkdir -p dist
for arch in amd64 arm64; do
	name=localdoor-$ver-linux-$arch
	d=dist/$name
	mkdir -p "$d"
	GOOS=linux GOARCH=$arch go build -trimpath -ldflags "-s -w -buildid= -X main.release=$ver" -o "$d/localdoor" ./cmd/localdoor
	# shortcut: binary and licence only, add README.md and CHANGELOG.md when S5 writes them
	cp LICENSE "$d/"
	chmod 755 "$d" "$d/localdoor"
	chmod 644 "$d/LICENSE"
	tar --sort=name --mtime="@$SOURCE_DATE_EPOCH" --owner=0 --group=0 --numeric-owner --format=gnu \
		-C dist -cf - "$name" | gzip -9n >"dist/$name.tar.gz"
	rm -rf "$d"
done
(cd dist && sha256sum -- *.tar.gz >SHA256SUMS)
cat dist/SHA256SUMS
