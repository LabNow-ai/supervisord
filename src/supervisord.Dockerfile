# Distributed under the terms of the Modified BSD License.

ARG BASE_NAMESPACE
ARG BUILD_IMG="golang:latest"
ARG BASE_IMG="ubuntu:latest"

FROM ${BASE_NAMESPACE:+$BASE_NAMESPACE/}${BUILD_IMG} AS builder

# UPX shrinks the binary at the cost of a few tens of ms per start.
# Build with --build-arg ENABLE_UPX=false to skip it.
ARG ENABLE_UPX="true"
RUN set -eu; [ "$ENABLE_UPX" = "true" ] || exit 0 ; \
    case "$(uname -m)" in \
      x86_64)  ARCH=amd64; SHA=3db5d3294707439db97866feab8d75d800f028f48481a40547411824da4288a1 ;; \
      aarch64) ARCH=arm64; SHA=55d48a61e8ffd17152db871c855376cba7f08e830b37799d0947a16dff8ec36c ;; \
      *) echo "no UPX for $(uname -m), use --build-arg ENABLE_UPX=false" ; exit 1 ;; \
    esac ; \
    command -v xz >/dev/null 2>&1 || { apt-get update && apt-get install -y xz-utils ; } ; \
    URL="https://github.com/upx/upx/releases/download/v5.2.0/upx-5.2.0-${ARCH}_linux.tar.xz" ; \
    if command -v curl >/dev/null 2>&1 ; then curl -fsSL -o /tmp/upx.txz "$URL" ; else wget -q -O /tmp/upx.txz "$URL" ; fi ; \
    echo "${SHA}  /tmp/upx.txz" | sha256sum -c - ; \
    tar -xJf /tmp/upx.txz -C /tmp ; \
    mv "/tmp/upx-5.2.0-${ARCH}_linux/upx" /usr/local/bin/upx ; \
    rm -rf /tmp/upx.txz "/tmp/upx-5.2.0-${ARCH}_linux"

COPY    ./src /tmp/src
WORKDIR       /tmp/src
RUN set -eux && pwd && ls -alh \
 && mkdir -pv /opt/supervisord && mv webgui etc /opt/supervisord/ \
 && cd supervisord \
 && go mod tidy \
 && CGO_ENABLED=0 go build -tags release,nethttpomithttp2 -trimpath -ldflags "-s -w" -o /opt/supervisord/ \
 && if [ "$ENABLE_UPX" = "true" ]; then upx --best /opt/supervisord/supervisord && upx -t /opt/supervisord/supervisord ; fi \
 && /opt/supervisord/supervisord version


ARG BASE_IMG="atom"
FROM ${BASE_IMG}
LABEL maintainer="postmaster@labnow.ai"
COPY --from=builder /opt/supervisord /opt/supervisord
WORKDIR /opt/supervisord/
EXPOSE 9001
ENV STATIC_DIR=/opt/supervisord/webgui
VOLUME ["/var/log/supervisord/"]
CMD ["/opt/supervisord/supervisord", "-c", "/opt/supervisord/etc/supervisord.conf"]
