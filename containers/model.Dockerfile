ARG RUNTIME_IMAGE
FROM ${RUNTIME_IMAGE}

ARG RUNTIME_IMAGE
ARG MODEL_REPOSITORY
ARG MODEL_REVISION
ARG MODEL_FILENAME
ARG MODEL_SHA256
ARG MODEL_SIZE
ARG DRAFT_MODEL_REPOSITORY=""
ARG DRAFT_MODEL_REVISION=""
ARG DRAFT_MODEL_FILENAME=""
ARG DRAFT_MODEL_SHA256=""
ARG DRAFT_MODEL_SIZE=""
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
    && if [ -n "${DRAFT_MODEL_REPOSITORY}" ]; then \
         test -n "${DRAFT_MODEL_REVISION}" \
         && test -n "${DRAFT_MODEL_FILENAME}" \
         && test -n "${DRAFT_MODEL_SHA256}" \
         && test -n "${DRAFT_MODEL_SIZE}" \
         && curl --fail --location --retry 3 \
            "https://huggingface.co/${DRAFT_MODEL_REPOSITORY}/resolve/${DRAFT_MODEL_REVISION}/${DRAFT_MODEL_FILENAME}?download=true" \
            --output /models/draft.gguf \
         && test "$(stat -c %s /models/draft.gguf)" = "${DRAFT_MODEL_SIZE}" \
         && echo "${DRAFT_MODEL_SHA256}  /models/draft.gguf" | sha256sum --check - \
         && chmod 0444 /models/draft.gguf; \
       fi \
    && curl --fail --location --retry 3 \
       "https://huggingface.co/${MODEL_REPOSITORY}/resolve/${MODEL_REVISION}/README.md?download=true" \
       --output /models/MODEL_CARD.md \
    && chmod 0444 /models/model.gguf \
    && apt-get purge -y --auto-remove curl \
    && test -x /usr/local/bin/coreutils-mcp \
    && test -r /etc/gossoon/mcp-servers.json

COPY ${MODEL_LOCK} /models/model.lock.json
RUN cat <<'EOF' > /usr/local/bin/start-model.sh
#!/usr/bin/env bash
set -euo pipefail
args=(
  "--model" "/models/model.gguf"
  "--host" "0.0.0.0"
  "--port" "8080"
  "--ctx-size" "16384"
  # llama.cpp defaults to an 8 GiB prompt cache, which does not fit beside the model on a 16 GB runner.
  "--cache-ram" "1024"
  "--jinja"
  "--threads" "4"
  "--parallel" "1"
  "--flash-attn" "on"
  "--cache-type-k" "q8_0"
  "--cache-type-v" "q8_0"
  "--batch-size" "1024"
  "--ubatch-size" "512"
  "--cache-reuse" "256"
  # Caps thinking, which only retries turn on, so a CPU run cannot ramble.
  "--reasoning-budget" "2048"
  "--reasoning-budget-message" "I have thought enough. I will answer now."
  "--mcp-servers-config" "/etc/gossoon/mcp-servers.json"
  "--allow-unauthenticated-tools"
)
if [ -r /models/draft.gguf ]; then
  args+=(
    "--spec-draft-model" "/models/draft.gguf"
    "--spec-draft-n-max" "8"
    "--spec-draft-n-min" "1"
    "--spec-draft-p-min" "0.75"
    "--spec-draft-threads" "4"
    "--spec-draft-type-k" "q8_0"
    "--spec-draft-type-v" "q8_0"
  )
fi
exec /usr/local/bin/llama-server "${args[@]}" "$@"
EOF
RUN chmod 0755 /usr/local/bin/start-model.sh
ENV MODEL_PATH=/models/model.gguf
VOLUME ["/workspace"]
LABEL org.opencontainers.image.source="https://github.com/groovy-sky/gossoon"
LABEL org.opencontainers.image.description="Checksum-pinned ${MODEL_NAME} GGUF model"
LABEL io.gossoon.model.revision="${MODEL_REVISION}"
LABEL io.gossoon.model.sha256="${MODEL_SHA256}"
LABEL io.gossoon.draft.revision="${DRAFT_MODEL_REVISION}"
LABEL io.gossoon.draft.sha256="${DRAFT_MODEL_SHA256}"
LABEL io.gossoon.chat-template.sha256="${CHAT_TEMPLATE_SHA256}"
ENTRYPOINT ["/usr/local/bin/start-model.sh"]
