FROM golang:1.27 AS service
ARG SERVICE_COMMIT
RUN CGO_ENABLED=0 go install "github.com/gringolito/unbound-manager@${SERVICE_COMMIT:?}"

FROM ubuntu:24.04 AS packaged
RUN apt-get update \
    && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends unbound dns-root-data \
    && rm -rf /var/lib/apt/lists/* \
    && useradd --system --user-group --groups unbound unbound-manager \
    && install -o unbound -g unbound -m 644 /usr/share/dns/root.key /var/lib/unbound/root.key \
    && install -d -o unbound-manager -g unbound -m 755 /etc/unbound/unbound-manager.d \
    && echo 'include-toplevel: "/etc/unbound/unbound-manager.d/*.conf"' >>/etc/unbound/unbound.conf \
    && printf 'server:\n  use-syslog: no\n' >/etc/unbound/unbound.conf.d/container.conf
COPY --from=service /go/bin/unbound-manager /usr/local/bin/
COPY --chmod=755 start.sh /usr/local/bin/start.sh
# A test run that is killed can't remove its containers, so each one stops by itself.
CMD ["timeout", "30m", "start.sh"]

FROM ubuntu:24.04 AS build-unbound
ARG UNBOUND_VERSION
ARG UNBOUND_SHA256
RUN apt-get update \
    && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
        bison build-essential ca-certificates flex libexpat1-dev libssl-dev
ADD https://nlnetlabs.nl/downloads/unbound/unbound-${UNBOUND_VERSION}.tar.gz /unbound.tar.gz
RUN echo "${UNBOUND_SHA256:?}  /unbound.tar.gz" | sha256sum -c \
    && tar -xzf /unbound.tar.gz \
    && cd "unbound-${UNBOUND_VERSION}" \
    && ./configure --prefix=/usr/local --sysconfdir=/etc --disable-shared --with-username=unbound \
        --with-chroot-dir= --with-pidfile=/run/unbound.pid --with-rootkey-file=/var/lib/unbound/root.key \
    && make -j"$(nproc)" \
    && make install DESTDIR=/out

# /usr/local comes before /usr in PATH.
FROM packaged AS latest
COPY --from=build-unbound /out/usr/local/ /usr/local/
