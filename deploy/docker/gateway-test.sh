#!/usr/bin/env bash
# Exercise the real Compose topology without publishing ports or reading deployment credentials.
set -euo pipefail
cd "$(dirname "$0")"
: "${APP_IMAGE:?set APP_IMAGE to a locally built image}"
export APP_IMAGE
[[ ! -L .verify ]]
mkdir -p .verify
scratch=$(mktemp -d "$PWD/.verify/gateway.XXXXXXXX")
project="tcgw${scratch##*.}"
project=${project,,}
compose=(docker compose)
if [[ -n ${COMPOSE_BIN:-} ]]; then compose=("$COMPOSE_BIN"); fi
stack="$scratch/deploy/docker"
mkdir -p "$stack" "$scratch/thing-connect/deploy/emqx"
cp ../../thing-connect/deploy/emqx/acl.conf "$scratch/thing-connect/deploy/emqx/"
cp -R docker-compose.yml init-configs.sh nginx templates emqx "$stack/"
cd "$stack"
cat > isolated.yml <<'YAML'
services:
  nginx:
    ports: !reset []
networks:
  default:
    internal: true
    ipam: !override
      config:
        - subnet: ${TEST_SUBNET:-172.29.93.0/24}
YAML
dc() { "${compose[@]}" -p "$project" -f docker-compose.yml -f isolated.yml "$@"; }
holders=()
release_addresses() {
    for id in "${holders[@]}"; do docker rm -fv "$id" >/dev/null; done
    holders=()
}
cleanup() {
    release_addresses
    dc --profile full down -v
    cd /
    find "$scratch" -depth -delete
}
./init-configs.sh
trap cleanup EXIT
dc --profile full config -q
optional=(recognition-server voip-server ai-server call-server push-server)
up() { date -u +%T.%3N; dc --profile full up -d --pull never --wait --wait-timeout 240; }
# Use a single exec and no HTTP retries. The very first gateway response must match.
compare() {
    date -u +%T.%3N
    dc exec -T user-server sh -es <<'SH'
for route in recognition:9006/requests voip:9003/user/contacts ai:9004/roles call:9005/user/contacts push:9007/user/capabilities; do
    service=${route%:*}
    port=${route#*:}
    path=/v1/$service/${route#*/}
    code() { curl --max-time 3 -sS -o /dev/null -w '%{http_code}' "http://$1$path"; }
    direct=$(code "$service-server:${port%%/*}")
    gateway=$(code nginx)
    echo "$service direct=$direct gateway=$gateway"
    test "$direct" = 401 && test "$gateway" = "$direct" || exit 1
done
for path in /v1/internal/test /v1/ai/internal/test /v1/push/internal/auth; do
    test "$(code nginx)" = 404
done
# A missing slug is also 404. Compare the response type and body to distinguish
# an Admin response from the gateway's HTML internal-route rejection.
response() { curl --max-time 3 -sS -w '%{http_code} %{content_type}' "http://$1$path"; }
for path in /v1/boards/internal /v1/board-images/internal; do
    direct=$(response admin-server:9000)
    gateway=$(response nginx)
    test "$direct" = "$gateway"
done
SH
}
for round in 1 2; do
    echo "Core to full, round $round"
    ./init-configs.sh
    dc up -d --pull never --wait --wait-timeout 240
    deadline=$((SECONDS + 15))
    until dc logs nginx 2>&1 | grep 'recognition-server could not be resolved' >/dev/null; do
        (( SECONDS < deadline )) || exit 1
    done
    dc exec -T user-server curl -fsS -o /dev/null http://nginx/login
    dc exec -T user-server sh -ec 'test "$(grep -Ec "^(ai|voip|call):" /etc/thing-connect/user-server.yaml)" = 0'
    previous=$(dc ps -q user-server)
    ./init-configs.sh --full
    up
    compare
    [[ $(dc ps -q user-server) != "$previous" ]]
    dc exec -T user-server sh -ec 'test "$(grep -Ec "^(ai|voip|call):" /etc/thing-connect/user-server.yaml)" = 3'
    dc --profile full stop "${optional[@]}"
    up
    compare
    if (( round == 1 )); then
        dc --profile full rm -sf nginx "${optional[@]}"
    fi
done
# Reserve every old IP so a recreated service cannot reuse it.
for service in "${optional[@]}"; do
    id=$(dc --profile full ps -q "$service")
    old=$(docker inspect -f '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' "$id")
    dc --profile full rm -sf "$service"
    holder=$(docker run -d --network "${project}_default" --ip "$old" --entrypoint sleep "$APP_IMAGE" infinity)
    holders+=("$holder")
    echo "$service reserved $old"
done
up
compare
release_addresses
dc --profile full down -v
echo "Full from an empty database"
up
compare
