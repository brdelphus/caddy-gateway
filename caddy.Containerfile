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

FROM docker.io/library/caddy:${CADDY_VERSION}-builder@${CADDY_BUILDER_HASH} AS builder

ARG CADDY_L4_VERSION
ARG CORAZA_VERSION
ARG MIRROR_VERSION

RUN set -eux; \
    set -- --with github.com/mholt/caddy-l4@${CADDY_L4_VERSION}; \
    if [ -n "${CORAZA_VERSION}" ]; then \
        set -- "$@" --with github.com/corazawaf/coraza-caddy/v2@${CORAZA_VERSION}; \
    fi; \
    if [ -n "${MIRROR_VERSION}" ]; then \
        set -- "$@" --with github.com/brdelphus/caddy-request-mirror@${MIRROR_VERSION}; \
    fi; \
    XCADDY_SETCAP=0 \
    XCADDY_SUDO=0 \
    xcaddy build "$@"; \
    ./caddy list-modules | grep -q layer4; \
    if [ -n "${CORAZA_VERSION}" ]; then ./caddy list-modules | grep -q http.handlers.waf; fi; \
    if [ -n "${MIRROR_VERSION}" ]; then ./caddy list-modules | grep -q http.handlers.request_mirror; fi

FROM docker.io/library/caddy:${CADDY_VERSION}@${CADDY_HASH}

COPY --from=builder /usr/bin/caddy /usr/bin/caddy

# A imagem oficial do Caddy define a linha de comando só em CMD (shell form), sem
# ENTRYPOINT. Qualquer `args:` no Pod (o exemplo usa `args: ["run"]`) substitui o CMD
# inteiro e o container morre com `exec: "run": executable file not found in $PATH`.
# Fixar ENTRYPOINT + CMD exec-form deixa a imagem compatível com o exemplo.
ENTRYPOINT ["/usr/bin/caddy"]
CMD ["run", "--config", "/etc/caddy/Caddyfile", "--adapter", "caddyfile"]
