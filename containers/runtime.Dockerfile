FROM golang:1.24-bookworm@sha256:1a6d4452c65dea36aac2e2d606b01b4a029ec90cc1ae53890540ce6173ea77ac AS coreutils-builder
WORKDIR /src
ARG TARGETOS=linux
ARG TARGETARCH=amd64
COPY go.mod ./
COPY cmd/coreutils-mcp ./cmd/coreutils-mcp
COPY internal/coreutils ./internal/coreutils
COPY internal/goquality ./internal/goquality
COPY internal/jsonschema ./internal/jsonschema
COPY internal/mcpproto ./internal/mcpproto
COPY internal/mcpserver ./internal/mcpserver
RUN CGO_ENABLED=0 GOOS="${TARGETOS}" GOARCH="${TARGETARCH}" GOTOOLCHAIN=local \
    go build -trimpath -ldflags='-s -w' -o /out/coreutils-mcp ./cmd/coreutils-mcp

FROM ubuntu:24.04@sha256:562111b88caa79c71391c0c4d3c2114a7d5c35915c20561fd893cb1e07929e6b AS build

ARG LLAMA_COMMIT=caea914e9d05153aa32b96a846dca543e7cb16be

RUN apt-get update \
    && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
       ca-certificates cmake g++ git make \
    && rm -rf /var/lib/apt/lists/* \
    && git init /src \
    && git -C /src fetch --depth=1 https://github.com/ggml-org/llama.cpp.git "${LLAMA_COMMIT}" \
    && git -C /src checkout --detach "${LLAMA_COMMIT}" \
    && test "$(git -C /src rev-parse HEAD)" = "${LLAMA_COMMIT}" \
    && cmake -S /src -B /src/build \
       -DCMAKE_BUILD_TYPE=Release \
       -DGGML_NATIVE=OFF \
       -DGGML_CPU=ON \
       -DGGML_CPU_ALL_VARIANTS=ON \
       -DGGML_BACKEND_DL=ON \
       -DGGML_CUDA=OFF \
       -DGGML_METAL=OFF \
       -DGGML_RPC=OFF \
       -DLLAMA_BUILD_SERVER=ON \
       -DLLAMA_BUILD_TESTS=OFF \
       -DLLAMA_BUILD_EXAMPLES=OFF \
       -DBUILD_SHARED_LIBS=ON \
    && cpu_targets=$(cmake --build /src/build --target help | awk '$2 ~ /^ggml-cpu/ {print $2}') \
    && test -n "$cpu_targets" \
    && cmake --build /src/build --target llama-server $cpu_targets --parallel 4 \
    && ls /src/build/bin/libggml-cpu-*.so >/dev/null \
    && /src/build/bin/llama-server --help >/dev/null

FROM ubuntu:24.04@sha256:562111b88caa79c71391c0c4d3c2114a7d5c35915c20561fd893cb1e07929e6b

RUN apt-get update \
    && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
       ca-certificates libgomp1 \
    && rm -rf /var/lib/apt/lists/*

COPY --from=build /src/build/bin/llama-server /usr/local/bin/llama-server
COPY --from=build /src/build/bin/*.so* /usr/local/bin/
COPY --from=coreutils-builder /out/coreutils-mcp /usr/local/bin/coreutils-mcp
COPY containers/mcp-servers.json /etc/gossoon/mcp-servers.json
RUN echo /usr/local/bin > /etc/ld.so.conf.d/llama.conf \
    && ldconfig \
    && /usr/local/bin/llama-server --help >/dev/null \
    && /usr/local/bin/llama-server --list-devices >/dev/null \
    && ls /usr/local/bin/libggml-cpu-*.so >/dev/null \
    && mkdir -p /workspace \
    && chmod 0444 /etc/gossoon/mcp-servers.json \
    && test -x /usr/local/bin/coreutils-mcp \
    && printf '{"jsonrpc":"2.0","id":1,"method":"initialize"}\n' \
       | /usr/local/bin/coreutils-mcp --workspace /workspace \
       | grep -q '"coreutils-mcp"'

VOLUME ["/workspace"]
LABEL org.opencontainers.image.source="https://github.com/groovy-sky/gossoon"
LABEL org.opencontainers.image.description="Pinned CPU-only llama.cpp server runtime with coreutils MCP"
ENTRYPOINT ["/usr/local/bin/llama-server"]
