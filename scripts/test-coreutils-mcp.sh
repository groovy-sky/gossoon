#!/usr/bin/env bash
set -euo pipefail

image=${1:?model image required}
model=${2:-qwen}

case "$model" in
  nemotron|qwen) ;;
  *) echo "::error::unknown model $model (expected qwen or nemotron)" >&2; exit 1 ;;
esac

endpoint=${GOSSOON_TEST_ENDPOINT:-http://127.0.0.1:8080}
max_turns=${GOSSOON_COREUTILS_MAX_TURNS:-8}
request_timeout=${GOSSOON_COREUTILS_REQUEST_TIMEOUT:-300}

workspace=${GOSSOON_TEST_WORKSPACE:-}
created_workspace=false
if [ -z "$workspace" ]; then
  workspace=$(mktemp -d)
  created_workspace=true
fi

container=""
cleanup() {
  if [ -n "$container" ]; then
    docker logs "$container" || true
    docker stop "$container" >/dev/null 2>&1 || true
  fi
  if [ "$created_workspace" = true ]; then
    rm -rf "$workspace"
  fi
}
trap cleanup EXIT

# Seed fixture files in the mounted workspace.
mkdir -p "$workspace/src"
cat > "$workspace/src/secret.txt" <<'EOF'
HEADER=ignore
TOKEN=GOS-4242
FOOTER=ignore
EOF
cat > "$workspace/items.txt" <<'EOF'
cherry
apple
banana
EOF

if [ -z "${GOSSOON_TEST_ENDPOINT:-}" ]; then
  container=$(docker run -d --rm \
    --user "$(id -u):$(id -g)" \
    -p 127.0.0.1:8080:8080 \
    -v "$workspace:/workspace:rw" \
    "$image")
  bash "$(dirname "$0")/wait-for-model.sh" "$container"
fi

echo "::group::Discover coreutils MCP tools from $endpoint/tools"
raw_tools=$(curl --fail --silent --show-error "$endpoint/tools")
tools_json=$(jq -c '
  [
    .[]
    | (
        if (.definition.type? == "function" and .definition.function.name?) then
          .definition
        elif (.type? == "function" and .function.name?) then
          {type: "function", function: .function}
        elif (.tool? // .name?) then
          {
            type: "function",
            function: {
              name: (.tool // .name),
              description: (.description // ""),
              parameters: (.parameters // .input_schema // .inputSchema // {type: "object", properties: {}, additionalProperties: true})
            }
          }
        else
          empty
        end
      )
    | select(.function.name | startswith("coreutils_"))
  ]
' <<<"$raw_tools")

tool_count=$(jq 'length' <<<"$tools_json")
echo "Discovered $tool_count coreutils MCP tools:"
jq -r '.[].function.name' <<<"$tools_json"
jq -e '
  [.[].function.name] as $names |
  ($names | index("coreutils_cat")) != null and
  ($names | index("coreutils_grep")) != null and
  ($names | index("coreutils_write_file")) != null and
  ($names | index("coreutils_coreutils_run")) != null and
  ($names | index("coreutils_pwd")) != null
' <<<"$tools_json" >/dev/null
echo "::endgroup::"

system_prompt="You are a concise tool-using assistant. You have access to coreutils_* workspace tools confined to /workspace. Always use the provided tools to inspect files, transform text, and write files. Do not guess file contents."
user_prompt="Perform these steps in order in the workspace using your coreutils_* tools:
1. Search src/secret.txt for the line starting with TOKEN= using coreutils_grep.
2. Read the contents of items.txt using coreutils_cat. Then sort those lines alphabetically using coreutils_coreutils_run with command \"sort\", passing the file's text contents (NOT the filename \"items.txt\") in stdin with real newline characters separating each item (do not double-escape newlines).
3. Write result.txt using coreutils_write_file (set overwrite: true if needed) containing:
   - First line: the exact TOKEN=... line found in src/secret.txt
   - Following lines: the sorted lines from items.txt, one per line, ending with a newline.
After writing result.txt, reply briefly confirming completion."

messages=$(jq -n \
  --arg sys "$system_prompt" \
  --arg usr "$user_prompt" \
  '[
    {role: "system", content: $sys},
    {role: "user", content: $usr}
  ]')

thinking=true
if [ "$model" = qwen ]; then
  thinking=false
fi
tool_calls_made=()
final_content=""
completed=false

echo "::group::Run model tool-calling conversation"
for turn in $(seq 1 "$max_turns"); do
  echo "--- Turn $turn/$max_turns ---"
  request_body=$(jq -n \
    --argjson messages "$messages" \
    --argjson tools "$tools_json" \
    --argjson thinking "$thinking" \
    '{
      messages: $messages,
      tools: $tools,
      tool_choice: "auto",
      temperature: 0.1,
      top_p: 0.95,
      max_tokens: 2048,
      stream: false,
      chat_template_kwargs: {enable_thinking: $thinking}
    }')

  completion=$(curl --fail --silent --show-error \
    -H 'Content-Type: application/json' \
    --data-binary "$request_body" \
    --max-time "$request_timeout" \
    "$endpoint/v1/chat/completions")

  finish_reason=$(jq -er '.choices[0].finish_reason' <<<"$completion")
  assistant_msg=$(jq -c '.choices[0].message' <<<"$completion")
  echo "finish_reason=$finish_reason"

  if [ "$finish_reason" = "tool_calls" ]; then
    messages=$(jq -c --argjson msg "$assistant_msg" '. + [$msg]' <<<"$messages")
    call_count=$(jq '.tool_calls | length' <<<"$assistant_msg")
    if [ "$call_count" -eq 0 ]; then
      echo "::error::finish_reason was tool_calls but no tool_calls were returned" >&2
      exit 1
    fi

    for i in $(seq 0 $((call_count - 1))); do
      call_id=$(jq -r ".tool_calls[$i].id // \"call_${turn}_${i}\"" <<<"$assistant_msg")
      tool_name=$(jq -er ".tool_calls[$i].function.name" <<<"$assistant_msg")
      raw_args=$(jq -r ".tool_calls[$i].function.arguments // \"{}\"" <<<"$assistant_msg")
      if ! params_json=$(jq -c '.' <<<"$raw_args" 2>/dev/null); then
        params_json='{}'
      fi

      echo "Executing tool: $tool_name params=$params_json"
      tool_calls_made+=("$tool_name")

      tool_req=$(jq -n --arg tool "$tool_name" --argjson params "$params_json" '{tool: $tool, params: $params}')
      tool_resp=$(curl --fail --silent --show-error \
        -H 'Content-Type: application/json' \
        --data-binary "$tool_req" \
        --max-time 60 \
        "$endpoint/tools")

      tool_content=$(jq -r '
        if (.plain_text_response | type) == "string" then .plain_text_response
        elif (.result | type) == "string" then .result
        elif (.content | type) == "string" then .content
        else tojson
        end
      ' <<<"$tool_resp")
      echo "Tool result ($tool_name): $tool_content"

      messages=$(jq -c \
        --arg id "$call_id" \
        --arg content "$tool_content" \
        '. + [{role: "tool", tool_call_id: $id, content: $content}]' <<<"$messages")
    done
  elif [ "$finish_reason" = "stop" ]; then
    final_content=$(jq -r '.content // ""' <<<"$assistant_msg")
    echo "Assistant final response: $final_content"
    completed=true
    break
  else
    echo "::error::unexpected finish_reason: $finish_reason" >&2
    exit 1
  fi
done
echo "::endgroup::"

echo "::group::Evaluate coreutils results with bash"
if [ "$completed" != true ]; then
  echo "::error::model did not finish within $max_turns turns" >&2
  exit 1
fi

if [ "${#tool_calls_made[@]}" -eq 0 ]; then
  echo "::error::model did not invoke any coreutils_* MCP tools" >&2
  exit 1
fi
echo "Tools invoked (${#tool_calls_made[@]}): ${tool_calls_made[*]}"

called_write=false
for called in "${tool_calls_made[@]}"; do
  if [ "$called" = "coreutils_write_file" ]; then
    called_write=true
  fi
done
if [ "$called_write" != true ]; then
  echo "::error::model did not invoke coreutils_write_file" >&2
  exit 1
fi

result_file="$workspace/result.txt"
if [ ! -f "$result_file" ]; then
  echo "::error::expected $result_file to be created in mounted workspace" >&2
  ls -la "$workspace" >&2
  exit 1
fi

echo "Contents of result.txt:"
cat "$result_file"
echo ""

if ! grep -qx 'TOKEN=GOS-4242' "$result_file"; then
  echo "::error::result.txt is missing expected line TOKEN=GOS-4242" >&2
  exit 1
fi

sorted_lines=$(grep -E '^(apple|banana|cherry)$' "$result_file" || true)
expected_sorted=$(printf 'apple\nbanana\ncherry')
if [ "$sorted_lines" != "$expected_sorted" ]; then
  echo "::error::result.txt does not contain sorted items (apple, banana, cherry) in order" >&2
  echo "Got:" >&2
  printf '%s\n' "$sorted_lines" >&2
  exit 1
fi

# Verify workspace confinement rejects path traversal.
escape_resp=$(curl --silent --show-error \
  -H 'Content-Type: application/json' \
  -d '{"tool":"coreutils_cat","params":{"path":"../etc/passwd"}}' \
  --max-time 60 \
  "$endpoint/tools")
if ! grep -q 'workspace_violation' <<<"$escape_resp"; then
  echo "::error::expected workspace_violation for ../etc/passwd, got: $escape_resp" >&2
  exit 1
fi

echo "All coreutils MCP functional and confinement evaluations passed."
echo "::endgroup::"
