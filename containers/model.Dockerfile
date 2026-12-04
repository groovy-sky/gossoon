ARG RUNTIME_IMAGE

FROM golang:1.24-bookworm@sha256:1a6d4452c65dea36aac2e2d606b01b4a029ec90cc1ae53890540ce6173ea77ac AS coreutils-builder
WORKDIR /src
ARG TARGETOS=linux
ARG TARGETARCH=amd64
COPY go.mod ./
COPY cmd/coreutils-mcp ./cmd/coreutils-mcp
COPY internal/coreutils ./internal/coreutils
COPY internal/jsonschema ./internal/jsonschema
COPY internal/mcpproto ./internal/mcpproto
COPY internal/mcpserver ./internal/mcpserver
RUN CGO_ENABLED=0 GOOS="${TARGETOS}" GOARCH="${TARGETARCH}" GOTOOLCHAIN=local \
    go build -trimpath -ldflags='-s -w' -o /out/coreutils-mcp ./cmd/coreutils-mcp

FROM ${RUNTIME_IMAGE}

ARG RUNTIME_IMAGE
ARG MODEL_REPOSITORY
ARG MODEL_REVISION
ARG MODEL_FILENAME
ARG MODEL_SHA256
ARG MODEL_NAME
ARG MODEL_LOCK

RUN test -n "${RUNTIME_IMAGE}" \
    && test -n "${MODEL_REPOSITORY}" \
    && test -n "${MODEL_REVISION}" \
    && test -n "${MODEL_FILENAME}" \
    && test -n "${MODEL_SHA256}" \
    && apt-get update \
    && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends curl \
    && rm -rf /var/lib/apt/lists/* \
    && mkdir -p /models \
    && curl --fail --location --retry 3 \
       "https://huggingface.co/${MODEL_REPOSITORY}/resolve/${MODEL_REVISION}/${MODEL_FILENAME}?download=true" \
       --output /models/model.gguf \
    && echo "${MODEL_SHA256}  /models/model.gguf" | sha256sum --check - \
    && curl --fail --location --retry 3 \
       "https://huggingface.co/${MODEL_REPOSITORY}/resolve/${MODEL_REVISION}/README.md?download=true" \
       --output /models/MODEL_CARD.md \
    && chmod 0444 /models/model.gguf \
    && apt-get purge -y --auto-remove curl

COPY --from=coreutils-builder /out/coreutils-mcp /usr/local/bin/coreutils-mcp
COPY containers/mcp-servers.json /etc/gossoon/mcp-servers.json
RUN mkdir -p /workspace \
    && chmod 0444 /etc/gossoon/mcp-servers.json \
    && test -x /usr/local/bin/coreutils-mcp \
    && printf '{"jsonrpc":"2.0","id":1,"method":"initialize"}\n' \
       | /usr/local/bin/coreutils-mcp --workspace /workspace \
       | grep -q '"coreutils-mcp"'

COPY ${MODEL_LOCK} /models/model.lock.json
ENV MODEL_PATH=/models/model.gguf
VOLUME ["/workspace"]
LABEL org.opencontainers.image.source="https://github.com/groovy-sky/gossoon"
LABEL org.opencontainers.image.description="Checksum-pinned ${MODEL_NAME} GGUF model"
ENTRYPOINT ["/usr/local/bin/llama-server", "--model", "/models/model.gguf", "--host", "0.0.0.0", "--port", "8080", "--ctx-size", "16384", "--jinja", "--threads", "4", "--parallel", "1", "--mcp-servers-config", "/etc/gossoon/mcp-servers.json", "--allow-unauthenticated-tools"]
