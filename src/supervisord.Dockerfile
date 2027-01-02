# Distributed under the terms of the Modified BSD License.

ARG BASE_NAMESPACE
ARG BUILD_IMG="golang:latest"
ARG BASE_IMG="ubuntu:latest"

FROM ${BASE_NAMESPACE:+$BASE_NAMESPACE/}${BUILD_IMG} AS builder

COPY    ./src /tmp/src
WORKDIR       /tmp/src
RUN set -eux && pwd && ls -alh \
 && mkdir -pv /opt/supervisord && mv webgui etc /opt/supervisord/ \
 && cd supervisord \
 && go mod tidy \
 && CGO_ENABLED=0 go build -tags release,nethttpomithttp2 -trimpath -ldflags "-s -w" -o /opt/supervisord/ \
 && /opt/supervisord/supervisord version


ARG BASE_IMG="atom"
FROM ${BASE_IMG}
LABEL maintainer="postmaster@labnow.ai"
COPY --from=builder /opt/supervisord /opt/supervisord
WORKDIR /opt/supervisord/
EXPOSE 9001
ENV STATIC_DIR=/opt/supervisord/webgui
VOLUME ["/var/log/supervisord/"]
CMD ["/opt/supervisord/supervisord", "-c", "/opt/etc/supervisord.conf"]
