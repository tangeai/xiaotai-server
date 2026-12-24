FROM --platform=$BUILDPLATFORM node:22-bookworm-slim AS web-builder
WORKDIR /src
ARG npm_config_registry
COPY thing-connect-client/package*.json thing-connect-client/
RUN npm --prefix thing-connect-client ci --no-audit --no-fund
COPY thing-connect/admin/admin-web/package*.json thing-connect/admin/admin-web/
RUN npm --prefix thing-connect/admin/admin-web ci --no-audit --no-fund
COPY thing-connect-client/ thing-connect-client/
COPY thing-connect/user-server/user-i18n.json thing-connect/user-server/
COPY thing-connect/call-server/handler/call-i18n.json thing-connect/call-server/handler/
COPY thing-connect/ai-server/ai-i18n.json thing-connect/ai-server/
RUN cd thing-connect-client && npm run build:player && npm run build:h5 && \
    dest=/stage/user-server/static && mkdir -p "$dest/js" && \
    cp -a src/assets/web/. "$dest/" && cp -a player/sdk/. "$dest/js/" && \
    cp ../thing-connect/user-server/user-i18n.json "$dest/" && \
    cp -a src/legal "$dest/legal" && cp -a dist/player "$dest/player" && cp -a dist/h5 "$dest/console"
COPY thing-connect/www/templates/ thing-connect/www/templates/
COPY thing-connect/www/assets/ thing-connect/www/assets/
COPY thing-connect/admin/admin-web/ thing-connect/admin/admin-web/
RUN cd thing-connect/admin/admin-web && npm run build && \
    mkdir -p /stage/admin-server/static && cp -a dist/. /stage/admin-server/static/

FROM --platform=$BUILDPLATFORM golang:1.23-bookworm AS go-builder
WORKDIR /src
COPY thing-connect/go.mod thing-connect/go.sum ./
ARG GOPROXY
RUN go mod download
COPY thing-connect/internal/ internal/
COPY thing-connect/admin/admin-server/ admin/admin-server/
COPY thing-connect/admin/publicsite/ admin/publicsite/
COPY thing-connect/device-server/ device-server/
COPY thing-connect/user-server/ user-server/
COPY thing-connect/voip-server/ voip-server/
COPY thing-connect/ai-server/ ai-server/
COPY thing-connect/call-server/ call-server/
COPY thing-connect/recognition-server/ recognition-server/
COPY thing-connect/push-server/ push-server/
ARG TARGETOS=linux
ARG TARGETARCH
ARG BUILD_VERSION=dev
ARG BUILD_COMMIT=unknown
RUN set -eu; while read -r svc port kind rest; do \
    case "$svc" in '#'*|'') continue ;; esac; \
    pkg="./$svc"; if [ "$kind" = admin ]; then pkg="./admin/$svc"; fi; \
    CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -trimpath \
    -ldflags "-s -w -X thing-connect/internal/servicestatus.BuildVersion=${BUILD_VERSION} -X thing-connect/internal/servicestatus.BuildCommit=${BUILD_COMMIT}" \
    -o "/stage/$svc/$svc" "$pkg"; \
    done < internal/installer/service_catalog.tsv
COPY thing-connect/scripts/local-presence-ready/ scripts/local-presence-ready/
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -trimpath -ldflags "-s -w" \
    -o /usr/local/libexec/presence-ready ./scripts/local-presence-ready

FROM debian:bookworm-slim
LABEL org.opencontainers.image.source="https://github.com/tangeai/xiaotai-server"
ENV TZ=Asia/Shanghai GIN_MODE=release RECOGNITION_FONT_TTF=/usr/share/fonts/truetype/wqy/wqy-zenhei.ttc
RUN apt-get update && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends ca-certificates tzdata fonts-wqy-zenhei curl && \
    rm -rf /var/lib/apt/lists/* && groupadd -g 10001 thingconnect && \
    useradd -m -u 10001 -g 10001 -s /usr/sbin/nologin thingconnect && \
    mkdir -p /data/var/board-images /data/admin-jobs && chown -R 10001:10001 /data /tmp
WORKDIR /opt/thing-connect
COPY --from=go-builder /stage/ ./
COPY --from=go-builder /usr/local/libexec/presence-ready /usr/local/libexec/
COPY --from=web-builder /stage/ ./
COPY --chmod=755 deploy/docker/entrypoint.sh /usr/local/bin/
USER 10001:10001
ENTRYPOINT ["/usr/local/bin/entrypoint.sh"]
