#!/bin/bash
set -euo pipefail
url=http://127.0.0.1:8080
admin="Authorization: Bearer ${API_TOKEN:?}"
call(){ curl -sS -o /dev/null -w '%{http_code}' -H "Authorization: Bearer $key" "$@"; }
for role in viewer operator; do
 key=$(curl -fsS -H "$admin" -X PUT -d "{\"role\":\"$role\"}" "$url/users/test-$role" | jq -er .token)
 test "$(call "$url/users")" = 403
 test "$(call "$url/flows")" = 200
 test "$(call -X PUT "$url/flows/bad")" = 403
 status=$(call -d '{"text":"hi"}' "$url/route")
 if [ "$role" = viewer ];then test "$status" = 403;else test "$status" = 200;fi
 curl -fsS -H "$admin" -X DELETE "$url/users/test-$role"
 test "$(call "$url/flows")" = 401
done
curl -fsS -H "$admin" "$url/usage" | jq -e 'any(.[]; .Provider=="backup" and .Calls>0)'
submit(){ curl -fsS -H "$admin" -H "Idempotency-Key: test-$$" -d '{"text":"same"}' "$url/hooks/clean" | jq -er .id; }
first=$(submit)
test "$first" = "$(submit)"
