ARG RUNTIME_IMAGE
FROM ${RUNTIME_IMAGE}

ARG RUNTIME_IMAGE
ARG MODEL_REPOSITORY
ARG MODEL_REVISION
ARG MODEL_FILENAME
ARG MODEL_SHA256
ARG MODEL_SIZE
ARG CHAT_TEMPLATE_SHA256
ARG MODEL_NAME
ARG MODEL_LOCK

RUN test -n "${RUNTIME_IMAGE}" \
    && test -n "${MODEL_REPOSITORY}" \
    && test -n "${MODEL_REVISION}" \
    && test -n "${MODEL_FILENAME}" \
    && test -n "${MODEL_SHA256}" \
    && test -n "${MODEL_SIZE}" \
    && test -n "${CHAT_TEMPLATE_SHA256}" \
    && apt-get update \
    && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends curl \
    && rm -rf /var/lib/apt/lists/* \
    && mkdir -p /models \
    && curl --fail --location --retry 3 \
       "https://huggingface.co/${MODEL_REPOSITORY}/resolve/${MODEL_REVISION}/${MODEL_FILENAME}?download=true" \
       --output /models/model.gguf \
    && test "$(stat -c %s /models/model.gguf)" = "${MODEL_SIZE}" \
    && echo "${MODEL_SHA256}  /models/model.gguf" | sha256sum --check - \
    && curl --fail --location --retry 3 \
       "https://huggingface.co/${MODEL_REPOSITORY}/resolve/${MODEL_REVISION}/README.md?download=true" \
       --output /models/MODEL_CARD.md \
    && chmod 0444 /models/model.gguf \
    && apt-get purge -y --auto-remove curl \
    && test -x /usr/local/bin/coreutils-mcp \
    && test -r /etc/gossoon/mcp-servers.json

COPY ${MODEL_LOCK} /models/model.lock.json
ENV MODEL_PATH=/models/model.gguf
VOLUME ["/workspace"]
LABEL org.opencontainers.image.source="https://github.com/groovy-sky/gossoon"
LABEL org.opencontainers.image.description="Checksum-pinned ${MODEL_NAME} GGUF model"
LABEL io.gossoon.model.revision="${MODEL_REVISION}"
LABEL io.gossoon.model.sha256="${MODEL_SHA256}"
LABEL io.gossoon.chat-template.sha256="${CHAT_TEMPLATE_SHA256}"
ENTRYPOINT ["/usr/local/bin/llama-server", "--model", "/models/model.gguf", "--host", "0.0.0.0", "--port", "8080", "--ctx-size", "16384", "--jinja", "--threads", "4", "--parallel", "1", "--flash-attn", "on", "--cache-type-k", "q8_0", "--cache-type-v", "q8_0", "--batch-size", "1024", "--ubatch-size", "512", "--cache-reuse", "256", "--mcp-servers-config", "/etc/gossoon/mcp-servers.json", "--allow-unauthenticated-tools"]
