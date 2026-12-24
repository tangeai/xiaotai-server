#!/bin/sh
set -eu
service=${1:-}
case "$service" in
    admin-server|device-server|user-server|voip-server|ai-server|call-server|recognition-server|push-server) shift ;;
    migrate|init-admin)
        shift
        if [ "$service" = migrate ]; then set -- -migrate-only "$@"; else set -- -init-admin "$@"; fi
        service=admin-server ;;
    *) echo "Unknown service" >&2; exit 64 ;;
esac
cd "/opt/thing-connect/$service"
exec "./$service" "$@"
