# M0 实验台镜像（M0-6 压力测试用，不是正式产品）。
# 构建上下文里要有 linux/amd64 的 easyeye-lab 和 hls.min.js，见 deploy/lab/README.md。
FROM debian:trixie-slim

ARG APT_MIRROR=mirrors.ustc.edu.cn
ARG MEDIAMTX_VERSION=v1.22.1

RUN sed -i "s/deb.debian.org/${APT_MIRROR}/g" /etc/apt/sources.list.d/debian.sources \
    && apt-get update \
    && apt-get install -y --no-install-recommends ffmpeg tini ca-certificates curl tzdata procps \
    && rm -rf /var/lib/apt/lists/*

RUN set -eux; \
    file="mediamtx_${MEDIAMTX_VERSION}_linux_amd64.tar.gz"; \
    base="https://github.com/bluenviron/mediamtx/releases/download/${MEDIAMTX_VERSION}"; \
    cd /tmp; curl -fsSLO "$base/$file"; curl -fsSLO "$base/checksums.sha256"; \
    grep -E " \*?${file}\$" checksums.sha256 | sha256sum -c -; \
    tar -xzf "$file" mediamtx; install -m 0755 mediamtx /usr/local/bin/mediamtx; rm -f /tmp/*

# 不用 COPY：飞牛 fnOS 用户目录下的文件带有 POSIX ACL，COPY 会把 ACL 一起带进镜像，
# 即使加了 --chmod，以非 root 运行的容器仍然读不了（M0-6 发现）。用 install 重新创建文件就没有 ACL。
RUN --mount=type=bind,target=/ctx \
    install -m 0755 /ctx/easyeye-lab /usr/local/bin/easyeye-lab \
    && install -d -m 0755 /usr/share/easyeye \
    && install -m 0644 /ctx/hls.min.js /usr/share/easyeye/hls.min.js

ENV LAB_HLSJS=/usr/share/easyeye/hls.min.js TZ=Asia/Shanghai
WORKDIR /data
ENTRYPOINT ["tini", "--"]
CMD ["easyeye-lab", "serve", "-config", "/etc/easyeye/lab.json"]
