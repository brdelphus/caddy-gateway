# This Containerfile is used to build Caddy with the additional modules required by Caddy Gateway
# to function properly.

ARG CADDY_VERSION=2.11.9

# Digest pins are for the multi-arch index, so the same file builds amd64 and
# arm64 (`$TARGETARCH` picks the right base layer).
ARG CADDY_BUILDER_HASH=sha256:8e55b867a920d1aa86d7889e73a4e06740443d6d8d7c85580f648af860c6169c
ARG CADDY_HASH=sha256:ba5419d52b77fc3e52d78418342ed27f009d9d36dbae790d12a5dfbbde1b4ab7

# Extra modules. caddy-l4 is required for TCPRoute/UDPRoute/TLSRoute; the Coraza
# WAF (github.com/corazawaf/coraza-caddy/v2) and the RequestMirror handler are
# optional and only linked in when their version is set, which keeps this file
# usable for a plain data plane.
ARG CADDY_L4_VERSION=v0.1.3
ARG CORAZA_VERSION=
ARG MIRROR_VERSION=

# Transitive modules that the pinned plugins resolve too old and that carry a
# published fix (govulncheck on the previous data plane image: x/net 0.62.0
# HTTP/2 trailer memory exhaustion, otel 1.46.0, klauspost/compress 1.20.1,
# go-chi/chi 5.4.0, x/crypto 0.58.0). `--replace` keeps them out of the blank
# imports — `--with` on a module with no root package fails the build.
ARG X_NET_VERSION=v0.65.0
ARG X_CRYPTO_VERSION=v0.62.0
ARG OTEL_VERSION=v1.47.0
ARG COMPRESS_VERSION=v1.20.2
ARG CHI_VERSION=v5.5.0

# go-jose v3 is EOL: the last tag upstream is v3.0.5 and the three advisories
# (CVE-2026-116585/116586/116587) were only fixed on the v4 line. Caddy 2.11.9
# still pulls v3 in through caddypki -> smallstep/certificates v0.30.2 ->
# go.step.sm/crypto. Upstream's v3 branch already carries the RSA JWK DoS
# backport; the others are backported in our fork, tagged v3.0.6:
#   https://github.com/brdelphus/go-jose/releases/tag/v3.0.6
ARG JOSE_VERSION=v3.0.6

FROM mirror.gcr.io/library/caddy:${CADDY_VERSION}-builder@${CADDY_BUILDER_HASH} AS builder

ARG CADDY_L4_VERSION
ARG CORAZA_VERSION
ARG MIRROR_VERSION
ARG X_NET_VERSION
ARG X_CRYPTO_VERSION
ARG OTEL_VERSION
ARG COMPRESS_VERSION
ARG CHI_VERSION
ARG JOSE_VERSION

RUN set -eux; \
    set -- --with github.com/mholt/caddy-l4@${CADDY_L4_VERSION}; \
    if [ -n "${CORAZA_VERSION}" ]; then \
        set -- "$@" --with github.com/corazawaf/coraza-caddy/v2@${CORAZA_VERSION}; \
    fi; \
    if [ -n "${MIRROR_VERSION}" ]; then \
        set -- "$@" --with github.com/brdelphus/caddy-request-mirror@${MIRROR_VERSION}; \
    fi; \
    set -- "$@" \
        --replace golang.org/x/net=golang.org/x/net@${X_NET_VERSION} \
        --replace golang.org/x/crypto=golang.org/x/crypto@${X_CRYPTO_VERSION} \
        --replace go.opentelemetry.io/otel=go.opentelemetry.io/otel@${OTEL_VERSION} \
        --replace go.opentelemetry.io/otel/sdk=go.opentelemetry.io/otel/sdk@${OTEL_VERSION} \
        --replace go.opentelemetry.io/otel/trace=go.opentelemetry.io/otel/trace@${OTEL_VERSION} \
        --replace go.opentelemetry.io/otel/sdk/log=go.opentelemetry.io/otel/sdk/log@${OTEL_VERSION} \
        --replace github.com/klauspost/compress=github.com/klauspost/compress@${COMPRESS_VERSION} \
        --replace github.com/go-chi/chi/v5=github.com/go-chi/chi/v5@${CHI_VERSION} \
        --replace github.com/go-jose/go-jose/v3=github.com/brdelphus/go-jose/v3@${JOSE_VERSION}; \
    XCADDY_SETCAP=0 \
    XCADDY_SUDO=0 \
    xcaddy build "$@"; \
    ./caddy list-modules | grep -q layer4; \
    if [ -n "${CORAZA_VERSION}" ]; then ./caddy list-modules | grep -q http.handlers.waf; fi; \
    if [ -n "${MIRROR_VERSION}" ]; then ./caddy list-modules | grep -q http.handlers.request_mirror; fi

FROM mirror.gcr.io/library/caddy:${CADDY_VERSION}@${CADDY_HASH}

# The pinned Caddy base image is not rebuilt when Alpine ships advisories, so a
# stale pin carries them: at this pin it had openssl (libcrypto3/libssl3
# 3.5.9-r0), busybox/ssl_client and zlib fixes already published. Upgrading the
# base packages here keeps the data plane off them without waiting for upstream.
RUN apk upgrade --no-cache

COPY --from=builder /usr/bin/caddy /usr/bin/caddy

# A imagem oficial do Caddy define a linha de comando só em CMD (shell form), sem
# ENTRYPOINT. Qualquer `args:` no Pod (o exemplo usa `args: ["run"]`) substitui o CMD
# inteiro e o container morre com `exec: "run": executable file not found in $PATH`.
# Fixar ENTRYPOINT + CMD exec-form deixa a imagem compatível com o exemplo.
ENTRYPOINT ["/usr/bin/caddy"]
CMD ["run", "--config", "/etc/caddy/Caddyfile", "--adapter", "caddyfile"]
