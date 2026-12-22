#!/usr/bin/env bash
set -euo pipefail

image=${1:?digest-pinned image required}
model=${2:?model role required}

case "$image" in
  *@sha256:*) ;;
  *) echo "image must be digest pinned" >&2; exit 1 ;;
esac
case "$model" in
  nemotron|qwen) ;;
  *) echo "unknown model $model" >&2; exit 1 ;;
esac

pull_ok=false
for attempt in 1 2 3 4 5; do
  if docker pull "$image"; then
    pull_ok=true
    break
  fi
  if [ "$attempt" -lt 5 ]; then
    delay=$(( attempt * 5 ))
    echo "docker pull attempt $attempt failed; retrying in ${delay}s..." >&2
    sleep "$delay"
  fi
done
if [ "$pull_ok" != true ]; then
  echo "failed to pull $image after 5 attempts" >&2
  exit 1
fi

container=$(docker run -d -p 127.0.0.1:8080:8080 "$image")
cleanup() {
  docker logs "$container" || true
  docker stop "$container" >/dev/null 2>&1 || true
  docker rm -f "$container" >/dev/null 2>&1 || true
}
trap cleanup EXIT

bash "$(dirname "$0")/wait-for-model.sh" "$container"

rendered=$(curl --fail --silent --show-error \
  -H 'Content-Type: application/json' \
  -d '{"messages":[{"role":"system","content":"Return structured JSON."},{"role":"user","content":"Reply with an integer."}],"add_generation_prompt":true}' \
  http://127.0.0.1:8080/apply-template)
prompt=$(jq -er .prompt <<<"$rendered")
curl --fail --silent --show-error \
  -H 'Content-Type: application/json' \
  --data-binary "$(jq -n --arg content "$prompt" '{content:$content}')" \
  http://127.0.0.1:8080/tokenize |
  jq -e '.tokens | length > 0' >/dev/null

thinking=true
if [ "$model" = qwen ]; then
  thinking=false
fi
completion=$(jq -n \
  --argjson thinking "$thinking" \
  '{
    messages: [
      {role:"system", content:"Return only schema-conforming JSON."},
      {role:"user", content:"Return {\"value\":7}."}
    ],
    temperature: 0.1,
    top_p: 0.95,
    max_tokens: 256,
    stream: false,
    chat_template_kwargs: {enable_thinking: $thinking},
    response_format: {
      type:"json_schema",
      json_schema: {
        name:"acceptance",
        strict:true,
        schema:{
          type:"object",
          additionalProperties:false,
          required:["value"],
          properties:{value:{type:"integer"}}
        }
      }
    }
  }' |
  curl --fail --silent --show-error \
    -H 'Content-Type: application/json' \
    --data-binary @- \
    --max-time 300 \
    http://127.0.0.1:8080/v1/chat/completions)

finish_reason=$(jq -er '.choices[0].finish_reason' <<<"$completion")
if [ "$finish_reason" != stop ] || ! jq -e -r '.choices[0].message.content | fromjson | .value == 7' <<<"$completion" >/dev/null; then
  echo "structured JSON acceptance failed: $completion" >&2
  exit 1
fi

tool_completion=$(jq -n '{
  messages: [
    {role:"system", content:"Use the required tool once. Do not answer in prose."},
    {role:"user", content:"Record the value 7."}
  ],
  tools: [{
    type:"function",
    function:{
      name:"record_value",
      description:"Record an integer value.",
      parameters:{
        type:"object",
        additionalProperties:false,
        required:["value"],
        properties:{value:{type:"integer"}}
      }
    }
  }],
  tool_choice:{type:"function",function:{name:"record_value"}},
  parallel_tool_calls:false,
  temperature:0.1,
  top_p:0.95,
  repeat_penalty:1.1,
  max_tokens:256,
  stream:false,
  chat_template_kwargs:{enable_thinking:false}
}' |
  curl --fail --silent --show-error \
    -H 'Content-Type: application/json' \
    --data-binary @- \
    --max-time 300 \
    http://127.0.0.1:8080/v1/chat/completions)

if ! jq -e '
  .choices[0].finish_reason == "tool_calls" and
  .choices[0].message.tool_calls[0].function.name == "record_value" and
  (.choices[0].message.tool_calls[0].function.arguments | fromjson | .value == 7)
' <<<"$tool_completion" >/dev/null; then
  echo "tool-calling acceptance failed: $tool_completion" >&2
  exit 1
fi

mcp_tools=$(curl --fail --silent --show-error http://127.0.0.1:8080/tools)
jq -e '
  [.[ ] | (.tool // .definition.function.name // "")] as $names |
  ($names | index("coreutils_pwd")) != null and
  ($names | index("coreutils_coreutils_run")) != null
' <<<"$mcp_tools" >/dev/null

mcp_call=$(curl --fail --silent --show-error \
  -H 'Content-Type: application/json' \
  -d '{"tool":"coreutils_coreutils_run","params":{"command":"sort","stdin":"b\na\n"}}' \
  http://127.0.0.1:8080/tools)
jq -e '
  (has("error") | not) and
  ([.. | strings | select(contains("a\nb\n") or contains("a\\nb\\n"))] | length > 0)
' <<<"$mcp_call" >/dev/null
