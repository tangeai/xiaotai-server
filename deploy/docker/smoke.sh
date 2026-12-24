#!/usr/bin/env bash
set -euo pipefail
image=${1:?image required}
docker run --rm --network none --entrypoint sh "$image" -ec '
    test "$(id -u):$(id -g)" = 10001:10001
    test "$TZ" = Asia/Shanghai
    test "$(date +%z)" = +0800
    test -s "$RECOGNITION_FONT_TTF"
    test -x /usr/local/libexec/presence-ready
    test -s /etc/ssl/certs/ca-certificates.crt
    for path in /tmp /data /data/admin-jobs /data/var/board-images; do test -w "$path"; done
    test -s admin-server/static/index.html
    test -s admin-server/static/website/assets/favicon.png
    test -s user-server/static/js/librender.wasm
    test -s user-server/static/console/index.html
    test -s user-server/static/player/index.html
    test -s user-server/static/user-i18n.json
    test -d user-server/static/legal
    for svc in admin device user voip ai call recognition push; do
        test -x "$svc-server/$svc-server"
    done
'
container=$(docker create "$image" admin-server)
trap 'docker rm -v "$container" >/dev/null' EXIT
for svc in admin device user voip ai call recognition push; do
    docker cp "$container:/opt/thing-connect/$svc-server/$svc-server" - | tar -xO | file - | grep 'statically linked'
done
