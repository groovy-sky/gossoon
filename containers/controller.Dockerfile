FROM ubuntu:24.04@sha256:562111b88caa79c71391c0c4d3c2114a7d5c35915c20561fd893cb1e07929e6b

RUN apt-get update \
    && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends ca-certificates git \
    && rm -rf /var/lib/apt/lists/*

COPY dist/gossoon /usr/local/bin/gossoon
RUN gossoon --help >/dev/null 2>&1 || gossoon list-checks >/dev/null

LABEL org.opencontainers.image.source="https://github.com/groovy-sky/gossoon"
ENTRYPOINT ["/usr/local/bin/gossoon"]
