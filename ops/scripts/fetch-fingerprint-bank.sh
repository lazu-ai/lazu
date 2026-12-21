#!/usr/bin/env bash
# Usage: ops/scripts/fetch-fingerprint-bank.sh .local-results/fingerprint-bank
set -euo pipefail
[[ $# == 1 && -n "$1" ]] || { echo "usage: $0 DIRECTORY" >&2; exit 2; }
revision=1768216c06124702992b2b1748c87a50a7359bbb
mkdir -p -- "$1"
dest=$(cd -- "$1" && pwd)
tmp=$(mktemp -d "$dest/.fetch.XXXXXXXX")
trap 'rm -rf -- "$tmp"' EXIT
cd "$tmp"
for file in unified_bank.json shared_detector.bin; do
  curl --fail --location --silent --show-error --retry 3 \
    "https://raw.githubusercontent.com/Ikaleio/dubias/$revision/data/$file" -o "$file"
done
if command -v sha256sum >/dev/null; then
  check=(sha256sum -c)
else
  check=(shasum -a 256 -c)
fi
"${check[@]}" - <<'SUMS'
088010abf352b534fbfe208c9fa70e45672cd389f5b41aa8bbd7a1c3a50368bf  unified_bank.json
fcb574e118f6ed1a5d60594284125d9fa9c69ff1dc286b7b94fd7bf162646fd2  shared_detector.bin
SUMS
mv unified_bank.json shared_detector.bin "$dest/"
