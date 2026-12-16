#!/usr/bin/env bash
# Packages the pipeline's large exports into the archive a deployed server
# downloads at startup (see DATA_ARCHIVE_* in docs/DEPLOY.md), and prints
# the SHA-256 to configure alongside it.
#
#   scripts/package-data.sh [data-dir] [out-file]
set -euo pipefail

data_dir="${1:-server/data}"
out="${2:-dist/harmony-data.tar.gz}"

for f in features.json vectors.bin; do
  [[ -f "$data_dir/$f" ]] || { echo "missing $data_dir/$f -- run the pipeline first" >&2; exit 1; }
done

mkdir -p "$(dirname "$out")"
# Bare file names only: the server rejects archives with directories or
# anything outside its allowlist.
# clusters.json and normalization.json ride along when present so the
# deployed catalog and its cluster/mood data always come from the same run.
files=(features.json vectors.bin)
for f in clusters.json normalization.json; do
  [[ -f "$data_dir/$f" ]] && files+=("$f")
done
tar -C "$data_dir" -cf - "${files[@]}" | gzip -9 > "$out"

echo "archive: $out ($(du -h "$out" | cut -f1))"
echo "sha256:  $(sha256sum "$out" | cut -d' ' -f1)"
