#!/usr/bin/env bash
# Runs the e2e suite in Docker. Arguments go to `playwright test`.
# Needs the built frontend in ../dist (see README.md). KEEP=1 keeps the stack.
set -euo pipefail
cd "$(dirname "$0")"

mkdir -p results
cleanup() {
	docker compose logs --no-color --timestamps >results/compose.log 2>&1 || true
	if [ -z "${KEEP:-}" ]; then
		docker compose --profile test down --volumes --remove-orphans
		rm -f .env
	fi
}
trap cleanup EXIT

# Compose reads variables from .env: a docker CLI that runs elsewhere (a
# Flatpak shim, a remote context) may not see this shell's environment.
printf 'HOST_UID=%s\nHOST_GID=%s\nCI=%s\n' "$(id -u)" "$(id -g)" "${CI:-}" >.env

docker compose --profile test build
docker compose up --detach --wait caddy

hs() { docker compose exec -T headscale headscale "$@"; }
user_id=$(hs users create e2e -o json | jq -r .id)
# Reusable: the target and every browser context log in with it.
printf 'TS_AUTHKEY=%s\nHEADSCALE_API_KEY=%s\n' \
	"$(hs preauthkeys create --user "$user_id" --reusable --expiration 2h -o json | jq -r .key)" \
	"$(hs apikeys create --expiration 2h)" >>.env

docker compose up --detach --wait bench vnc
docker compose run --rm playwright "$@"
