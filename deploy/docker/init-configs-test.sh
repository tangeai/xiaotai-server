#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
[[ ! -L .verify ]]
mkdir -p .verify
tmp=$(mktemp -d "$PWD/.verify/configs.XXXXXXXX")
trap 'cd / && find "$tmp" -depth -delete' EXIT
cp -R init-configs.sh templates emqx "$tmp/"
cd "$tmp"
./init-configs.sh
user=configs/user-server.yaml
recognition=configs/recognition-server.yaml
core() {
    if grep -Eq '^(ai|voip|call):' "$user"; then exit 1; fi
}
stable() {
    sha256sum .env configs/* > hashes
    ./init-configs.sh "$@"
    sha256sum --status -c hashes
}
core
stable
for name in device user call ai voip recognition push admin admin-migrate; do
    file=configs/$name-server.yaml
    case "$name" in
        device|user|call) opened=25; idle=8 ;;
        *) opened=15; idle=5 ;;
    esac
    if [[ $name == admin-migrate ]]; then file=configs/admin-migrate.yaml; fi
    grep -Fxq "  max_open_conns: $opened" "$file"
    grep -Fxq "  max_idle_conns: $idle" "$file"
done
admin=configs/admin-server.yaml
migrate=configs/admin-migrate.yaml
for file in "$admin" "$migrate"; do
    grep -Fxq 'user_internal_url: http://user-server:9002' "$file"
    chmod u+w "$file"
    sed -i '/^user_internal_url:/d' "$file"
done
./init-configs.sh
for file in "$admin" "$migrate"; do
    grep -Fxq 'user_internal_url: http://user-server:9002' "$file"
    test "$(stat -c %a "$file")" = 444
done
chmod u+w "$admin"
sed -i 's|^user_internal_url:.*|"user_internal_url" : http://custom:9102|' "$admin"
./init-configs.sh --full
stable --full
./init-configs.sh
stable
grep -Fxq '"user_internal_url" : http://custom:9102' "$admin"
grep -v '^USER_LINKS_MODE=' .env >original
# Simulate an older generated bundle plus operator comments and whitespace.
cp original .env
printf '   \n\t\n   # operator\nHTTP_PORT=8123\n' >>.env
chmod u+w "$user" "$recognition"
sed -i '/^push:/d' "$recognition"
cat >>"$user" <<'YAML'
# retained
voip: {server_url: "http://voip-server:9003"}
ai: {server_url: "http://ai-server:9004"}
call: {server_url: "http://call-server:9005"}
YAML
./init-configs.sh
core
grep -qx 'push: {server_url: "http://push-server:9007"}' "$recognition"
./init-configs.sh --full
stable --full
for target in voip:9003 ai:9004 call:9005; do
    grep -Fxq "${target%:*}: {server_url: \"http://${target%:*}-server:${target#*:}\"}" "$user"
done
./init-configs.sh
core
stable
grep -qx '# retained' "$user"
grep -qx 'HTTP_PORT=8123' .env
head -n "$(wc -l <original)" .env | cmp -s original -
chmod u+w "$user"
printf 'ai: {server_url: "http://custom:9004"}\n' >>"$user"
./init-configs.sh --full
./init-configs.sh
grep -Fxq 'ai: {server_url: "http://custom:9004"}' "$user"
sed -i 's/^JWT_SECRET=.*/JWT_SECRET=invalid value/' .env
if ./init-configs.sh 2>/dev/null; then exit 1; fi
echo "Configuration tests passed"
