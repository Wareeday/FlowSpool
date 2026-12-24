#!/usr/bin/env bash
set -euo pipefail
base=http://127.0.0.1:8080
auth="Authorization: Bearer ${API_TOKEN:-local-example-token}"
curl --retry 15 --retry-connrefused --retry-delay 1 -fsS "$base/healthz" >/dev/null
id=$(curl -fsS -H "$auth" -d '{"text":" hello "}' "$base/hooks/support" | jq -er .id)
for i in {1..40}; do
  job=$(curl -fsS -H "$auth" "$base/jobs/$id")
  if jq -e '.state=="completed" and .result.attempts==2 and .result.text=="Demo reply: hello"' <<< "$job" >/dev/null; then
    echo "$job"
    exit 0
  fi
  sleep 1
done
echo "$job"
exit 1
