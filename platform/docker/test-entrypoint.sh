#!/bin/sh
set -eu

image=${1:?usage: test-entrypoint.sh IMAGE}
volume="lazu-entrypoint-test-$$"

cleanup() {
  docker volume rm -f "$volume" >/dev/null 2>&1 || true
}
trap cleanup EXIT INT TERM

docker volume create "$volume" >/dev/null
# Seed the volume as root without running the ownership repair. Reuse
# the tested Alpine runtime so validation never pulls a separate image.
docker run --rm --user 0:0 --entrypoint /bin/sh \
  -v "$volume:/data" \
  "$image" -ec '
    test ! -e /data/.lazu-owned-v1
    mkdir -p /data/logs
    touch /data/logs/legacy.jsonl
    chown -R 0:0 /data
    test "$(stat -c %u:%g /data/logs/legacy.jsonl)" = 0:0
  '

docker run --rm \
  -v "$volume:/data" \
  "$image" \
  /bin/sh -c '
    id -u | grep -vx 0 >/dev/null
    test -w /data/logs/legacy.jsonl
    test -f /data/.lazu-owned-v1
    touch /data/logs/runtime.jsonl
  '
