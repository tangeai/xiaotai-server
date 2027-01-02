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
cp -R docker-compose.yml init-configs.sh templates emqx "$stack/"
mkdir -p "$stack/nginx/wechat-verify/"{bind,device-share}/qr
cp nginx/default.conf "$stack/nginx/"
echo synthetic > "$stack/nginx/wechat-verify/bind/qr/MP_verify_test.txt"
echo synthetic-share > "$stack/nginx/wechat-verify/device-share/qr/MP_verify_share.txt"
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
path=/v1/internal/devices/force-unbind
post() { curl --max-time 3 -sS -X POST -o /dev/null -w '%{http_code}' "http://$1$path"; }
direct=$(post user-server:9002)
gateway=$(post nginx)
echo "force-unbind direct=$direct gateway=$gateway"
test "$direct" = 403 && test "$gateway" = 404 || exit 1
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
    connections=$(dc exec -T mysql sh -ec 'MYSQL_PWD="$MYSQL_ROOT_PASSWORD" mysql -uroot -NBe "SELECT @@GLOBAL.max_connections"')
    echo "MySQL max_connections=$connections"
    test "$connections" = 500
    deadline=$((SECONDS + 15))
    until dc logs nginx 2>&1 | grep 'recognition-server could not be resolved' >/dev/null; do
        (( SECONDS < deadline )) || exit 1
    done
    dc exec -T user-server curl -fsS -o /dev/null http://nginx/login
    dc exec -T user-server sh -ec 'test "$(grep -Ec "^(ai|voip|call):" /etc/thing-connect/user-server.yaml)" = 0'
    dc exec -T user-server sh -es <<'SH'
check_qr() {
    headers=$(curl --max-time 5 -sS -D - -o /dev/null "$@" | tr -d '\r')
    echo "$headers" | grep -Fxi 'Cache-Control: no-store'
    echo "$headers" | grep -Fxi 'Referrer-Policy: no-referrer'
    echo "$headers" | grep -Fxi 'X-Robots-Tag: noindex, nofollow'
}
for host in nginx user-server:9002; do
    entry=http://$host/bind/qr/open
    check_qr -I "$entry"
    echo "$headers" | grep ' 204 '
    echo "$headers" | grep -Fxi 'X-ThingConnect-Bind-QR: 1'
    redirect() {
        check_qr "$entry$1"
        echo "$headers" | grep ' 302 '
        echo "$headers" | grep -Fx "Location: /bind$2"
    }
    redirect '' ''
    redirect '?code=123456&utm=x' '?code=123456'
    redirect '?device_id=tirz00000001&x=1' '?device_id=TIRZ00000001'
    redirect '?device_id=TIRZ00000001' '?device_id=TIRZ00000001'
    redirect '?device_id=abCdEfGhIjKl' '?device_id=ABCDEFGHIJKL'
    redirect '?device_id=TIRZ00000001&code=123456' '?code=123456'
    for args in 'code=bad&device_id=TIRZ00000001' 'code&code=123456' 'code=123456&a&code' \
        'device_id=TIRZ00000001&device_id' 'device_id=sn_TIRZ00000001' 'code=%31%32%33%34%35%36'; do
        redirect "?$args" ''
    done
    redirect "?code=123456&$(printf '%02050d' 0)" ''
    test "$(curl -sS -X POST -o /dev/null -w '%{http_code}' "$entry")" = 404
    test "$(curl -sS -o /dev/null -w '%{http_code}' "http://$host/bind/qr/other")" = 404
    curl -fsS -D - -o /dev/null "http://$host/bind" | grep -Fi 'Referrer-Policy: no-referrer'
    check_qr -I "http://$host/device-share/qr/open"
    echo "$headers" | grep ' 204 '
    echo "$headers" | grep -Fxi 'X-ThingConnect-Share-QR: 1'
    check_qr "http://$host/device-share/qr/open?code=123456"
    echo "$headers" | grep ' 302 '
    echo "$headers" | grep -Fx 'Location: /device-share'
done
verify=http://nginx/bind/qr/MP_verify_test.txt
test "$(curl -fsS "$verify")" = synthetic
test "$(curl -sS -o /dev/null -w '%{http_code} %{content_type}' "$verify")" = '200 text/plain'
test "$(curl -sS -o /dev/null -w '%{http_code}' http://nginx/bind/qr/missing.txt)" = 404
verify=http://nginx/device-share/qr/MP_verify_share.txt
test "$(curl -fsS "$verify")" = synthetic-share
test "$(curl -sS -o /dev/null -w '%{http_code} %{content_type}' "$verify")" = '200 text/plain'
test "$(curl -sS -o /dev/null -w '%{http_code}' http://nginx/device-share/qr/missing.txt)" = 404
SH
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
