# syntax=docker/dockerfile:1
# 易家看服务端镜像（docs/07 §7）。在仓库根目录构建：
#   docker build -f deploy/Dockerfile -t easyeye:dev .

FROM node:24-slim AS web
WORKDIR /src/web
RUN corepack enable
COPY web/package.json web/pnpm-lock.yaml ./
RUN pnpm install --frozen-lockfile
COPY web ./
# vite 的输出目录是 ../server/internal/webui/dist
RUN mkdir -p /src/server/internal/webui/dist && pnpm build

FROM golang:1.27 AS server
# 国内构建时可以用 --build-arg GOPROXY=https://goproxy.cn,direct
ARG GOPROXY=https://proxy.golang.org,direct
WORKDIR /src/server
COPY server/go.mod server/go.sum ./
RUN go mod download
COPY server ./
COPY --from=web /src/server/internal/webui/dist ./internal/webui/dist
ARG VERSION=0.0.0-dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X easyeye/internal/version.Version=${VERSION}" -o /out/easyeye ./cmd/easyeye

FROM debian:trixie-slim AS mediamtx
ARG MEDIAMTX_VERSION=v1.22.1
# 国内构建时可以用 --build-arg DEBIAN_MIRROR=http://mirrors.ustc.edu.cn/debian。
# 用 http：基础镜像里还没有 CA 证书，https 的源连不上；软件包有 GPG 签名校验，http 不影响安全
ARG DEBIAN_MIRROR=
RUN if [ -n "$DEBIAN_MIRROR" ]; then sed -i "s|http://deb.debian.org/debian|$DEBIAN_MIRROR|g" /etc/apt/sources.list.d/debian.sources; fi
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates curl && rm -rf /var/lib/apt/lists/*
WORKDIR /tmp/mtx
RUN set -eux; \
    file="mediamtx_${MEDIAMTX_VERSION}_linux_amd64.tar.gz"; \
    base="https://github.com/bluenviron/mediamtx/releases/download/${MEDIAMTX_VERSION}"; \
    curl -fsSLO "$base/$file"; curl -fsSLO "$base/checksums.sha256"; \
    grep -E " \*?${file}\$" checksums.sha256 | sha256sum -c -; \
    tar -xzf "$file" mediamtx; install -m 0755 mediamtx /usr/local/bin/mediamtx

FROM debian:trixie-slim
ARG DEBIAN_MIRROR=
RUN if [ -n "$DEBIAN_MIRROR" ]; then sed -i "s|http://deb.debian.org/debian|$DEBIAN_MIRROR|g" /etc/apt/sources.list.d/debian.sources; fi
# upgrade：基础镜像发布后的安全更新（glibc 等）也装上，Trivy 发现可修复的高危漏洞时会中止发布（docs/07 §6）
RUN apt-get update \
    && apt-get upgrade -y --no-install-recommends \
    && apt-get install -y --no-install-recommends ffmpeg tini ca-certificates tzdata \
    && rm -rf /var/lib/apt/lists/*
COPY --from=mediamtx /usr/local/bin/mediamtx /usr/local/bin/mediamtx
COPY --from=server /out/easyeye /usr/local/bin/easyeye
# 内置的 Android App，供 /download/android 下载（deploy/apk/README.md）。没有 APK 时这个目录里只有说明文件
COPY deploy/apk/ /usr/share/easyeye/
ENV EASYEYE_DATA_DIR=/data EASYEYE_RECORDINGS_DIR=/recordings
VOLUME ["/data", "/recordings"]
# 默认以非 root 运行；compose 中用 PUID/PGID 覆盖（docs/04 §9）
USER 1000:1000
EXPOSE 8800/tcp 8189/udp 8189/tcp
HEALTHCHECK --interval=30s --timeout=5s --start-period=20s CMD ["easyeye", "healthcheck"]
ENTRYPOINT ["tini", "--", "easyeye"]
CMD ["serve"]
