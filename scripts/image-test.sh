#!/usr/bin/env bash
# SPDX-License-Identifier: AGPL-3.0-only
#
# Integration test of the image (US-SH1.1.1): build it, run it with only a
# volume, and check /healthz, a web vault path, /api/khong-co, the headers,
# the user, setup, sign-in and a vault entry, /data/vault.db, a clean stop,
# new-epoch, and the account and the entry still there after a restart on the
# same volume. Needs Docker and curl.
#
#   scripts/image-test.sh
#     builds the image, web vault included (web/), from this checkout.
#     EDITION=core by default; EDITION=ee EE_CONTEXT=<checkout> checks the
#     official image.
set -euo pipefail

cd "$(dirname "$0")/.."
IMAGE=${IMAGE:-vault-server:image-test}
# core by default, so the check runs without the EE source; EDITION=ee with
# EE_CONTEXT=<vault-server-ee checkout> checks the official image instead.
EDITION=${EDITION:-core}
# PORT pins the host port; without it Docker picks a free one, so a port
# another container holds never fails the run.
PORT=${PORT:-}
publish() { if [ -n "$PORT" ]; then echo "$PORT:8080"; else echo "127.0.0.1::8080"; fi; }
host_port() { docker port "$NAME" 8080/tcp | head -1 | sed 's/.*://'; }
NAME=vault-image-test-$$
VOLUME=vault-image-test-$$
WORK=$(mktemp -d)
fails=0

cleanup() {
  docker rm -f "$NAME" >/dev/null 2>&1 || true
  docker volume rm -f "$VOLUME" >/dev/null 2>&1 || true
  rm -rf "$WORK"
}
trap cleanup EXIT

ok()   { echo "ok   $*"; }
fail() { echo "FAIL $*"; fails=$((fails + 1)); }
check() { local what=$1; shift; if "$@"; then ok "$what"; else fail "$what"; fi; }

CONTEXT_ARGS=
if [ "$EDITION" = ee ]; then
  : "${EE_CONTEXT:?set EE_CONTEXT to the vault-server-ee checkout for EDITION=ee}"
  CONTEXT_ARGS="--build-context ee=$EE_CONTEXT"
fi

echo "== build $IMAGE (EDITION=$EDITION)"
docker build -q --build-arg "EDITION=$EDITION" $CONTEXT_ARGS -t "$IMAGE" . >/dev/null
echo "== build $IMAGE-dev (GO_TAGS=dev)"
docker build -q --build-arg "EDITION=$EDITION" $CONTEXT_ARGS --build-arg GO_TAGS=dev -t "$IMAGE-dev" . >/dev/null

user=$(docker image inspect -f '{{.Config.User}}' "$IMAGE")
check "image user is not root ($user)" test -n "$user" -a "${user%%:*}" != 0 -a "${user%%:*}" != root

echo "== run with no environment variable"
docker volume create "$VOLUME" >/dev/null
docker run -d --name "$NAME" -p "$(publish)" -v "$VOLUME:/data" "$IMAGE" >/dev/null
base=http://127.0.0.1:$(host_port)
for _ in $(seq 1 50); do curl -fsS "$base/healthz" >/dev/null 2>&1 && break; sleep 0.2; done

check "listens on :8080" bash -c "docker logs '$NAME' 2>&1 | grep -q 'addr=\[::\]:8080'"
check "GET /healthz 200 {\"ok\":true}" test "$(curl -sS -w ' %{http_code}' "$base/healthz" | tr -d '\n')" = '{"ok":true} 200'

check "GET /api/server/info edition $EDITION" bash -c "curl -sS '$base/api/server/info' | grep -q '\"edition\":\"$EDITION\"'"
check "GET /api/extension/sign-in takes a password" test "$(curl -sS -w ' %{http_code}' "$base/api/extension/sign-in" | tr -d '\n')" = '{"password":true} 200'

spa=$(curl -sS "$base/x/y")
check "GET /x/y serves index.html" grep -qi '<div id="root">' <<<"$spa"
root=$(curl -sS "$base/")
check "GET / serves index.html" test "$root" = "$spa"
asset=$(grep -o '/assets/[^"]*\.js' <<<"$root" | head -1)
check "asset $asset is immutable" bash -c "curl -sSI '$base$asset' | grep -qi '^cache-control:.*immutable'"

api=$(curl -sS -D "$WORK/h" "$base/api/khong-co")
check "GET /api/khong-co 404" grep -q '^HTTP/1.1 404' "$WORK/h"
check "GET /api/khong-co is JSON {\"error\":…}" grep -q '^{"error":"' <<<"$api"
check "GET /api/khong-co is not index.html" bash -c "! grep -qi '<html' <<<'$api'"

for p in / /api/khong-co /extension/connect; do
  curl -sS -o /dev/null -D "$WORK/h" "$base$p"
  check "$p nosniff" grep -qi '^x-content-type-options: nosniff' "$WORK/h"
  check "$p no-referrer" grep -qi '^referrer-policy: no-referrer' "$WORK/h"
  check "$p CSP" grep -qi "^content-security-policy: default-src 'self'; script-src 'self'; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'" "$WORK/h"
  check "$p no HSTS on http" bash -c "! grep -qi '^strict-transport-security' '$WORK/h'"
done
check "release image sends no X-Api-Id" bash -c "! curl -sSI '$base/healthz' | grep -qi '^x-api-id'"

echo "== setup, sign in, the vault"
# post <curl args>: the status code; the body goes to $WORK/body.
post() { curl -sS -o "$WORK/body" -w '%{http_code}' -H 'content-type: application/json' "$@"; }
field() { sed -n "s/.*\"$1\":\"\([^\"]*\)\".*/\1/p" "$WORK/body"; }
ADMIN_EMAIL=admin@image-test.example
ADMIN_PASSWORD="image test password $$"
sign_in() { post -d "{\"email\":\"$ADMIN_EMAIL\",\"password\":\"$1\"}" "$base/auth/sign-in"; }
setup_token=$(docker logs "$NAME" 2>&1 | sed -n 's/.*setup_token=\([^ ]*\).*/\1/p' | tail -1)
check "the log gives a setup token" test -n "$setup_token"
code=$(post -d "{\"token\":\"$setup_token\",\"email\":\"$ADMIN_EMAIL\",\"password\":\"$ADMIN_PASSWORD\"}" "$base/setup")
check "POST /setup makes the first admin ($code)" test "$code" = 201 -a -n "$(field token)"
code=$(post -d "{\"token\":\"$setup_token\",\"email\":\"again@image-test.example\",\"password\":\"$ADMIN_PASSWORD\"}" "$base/setup")
check "POST /setup a second time is refused ($code)" test "${code:0:1}" = 4
code=$(sign_in "not the password")
check "POST /auth/sign-in with a wrong password is refused ($code)" test "${code:0:1}" = 4
code=$(sign_in "$ADMIN_PASSWORD")
session=$(field token)
check "POST /auth/sign-in gives a session ($code)" test "$code" = 200 -a -n "$session"
# Only ciphertext reaches the server: any base64 stands in for a sealed entry.
# If-None-Match: * makes a new one.
ENTRY=6f1c2a3b-5d4e-4f60-8a71-92b3c4d5e6f7
code=$(post -X PUT -H "authorization: Bearer $session" -H "if-none-match: *" \
  -d '{"kind":"login","meta":{"name":"Image test"},"ciphertext":"c2VhbGVkIGVudHJ5","nonce":"bm9uY2Vub25jZTEy","keyVersion":1}' \
  "$base/api/vault/entries/$ENTRY")
check "PUT /api/vault/entries/{id} stores an entry ($code)" test "$code" = 200
check "GET /api/vault lists it" bash -c "curl -sS -H 'authorization: Bearer $session' '$base/api/vault' | grep -q '$ENTRY'"

echo "== stop"
docker stop -t 15 "$NAME" >/dev/null
check "exit code 0 after SIGTERM" test "$(docker inspect -f '{{.State.ExitCode}}' "$NAME")" = 0
check "/data/vault.db created" docker run --rm -v "$VOLUME:/data" busybox test -f /data/vault.db
check "new-epoch" bash -c "docker run --rm -v '$VOLUME:/data' '$IMAGE' new-epoch | grep -q '^new epoch: [0-9a-f]\{32\}$'"
docker rm "$NAME" >/dev/null

echo "== dev image"
docker run -d --name "$NAME" -p "$(publish)" -v "$VOLUME:/data" "$IMAGE-dev" >/dev/null
base=http://127.0.0.1:$(host_port)
for _ in $(seq 1 50); do curl -fsS "$base/healthz" >/dev/null 2>&1 && break; sleep 0.2; done
check "dev image sends X-Api-Id: API-SYS-HEALTH" bash -c "curl -sSI '$base/healthz' | grep -qi '^x-api-id: API-SYS-HEALTH'"
check "no setup token after the restart: the admin is in the volume" bash -c "! docker logs '$NAME' 2>&1 | grep -q 'setup_token='"
check "the session from before the restart still works" test "$(curl -sS -o /dev/null -w '%{http_code}' -H "authorization: Bearer $session" "$base/api/vault")" = 200
code=$(sign_in "$ADMIN_PASSWORD")
session=$(field token)
check "the admin signs in again after the restart ($code)" test "$code" = 200 -a -n "$session"
check "the entry is still in the vault after the restart" bash -c "curl -sS -H 'authorization: Bearer $session' '$base/api/vault' | grep -q '$ENTRY'"

if [ "$fails" -gt 0 ]; then echo "$fails check(s) failed"; exit 1; fi
echo "all checks passed"
