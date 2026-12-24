# Operations

## Accounts

Use a high-entropy API_TOKEN from a secret manager for the bootstrap admin. It remains valid until replaced on every API replica. The studio holds the entered token in memory for the lifetime of the page. Create a scoped account over HTTPS from an admin session.

```sh
curl -fsS -X PUT -H "Authorization: Bearer $API_TOKEN" \
  -d '{"role":"operator"}' "$BASE_URL/users/dispatcher"
```

Capture the token response privately. It is returned once and stored as a SHA-256 digest of a random 256-bit token. Repeating PUT rotates it. DELETE on the same path revokes it. Roles are viewer, operator and admin. The database is shared across replicas.

## Providers

Edit compose-flows.json for Compose or flows.json for native processes. Replace the providers list. Example URLs below need your model IDs, credentials and contracted rates. The example prices are synthetic USD per million tokens. Use approved endpoints only.

```json
[
  {"Name":"groq","Kind":"groq","URL":"https://api.groq.com/openai/v1/chat/completions","Model":"YOUR_MODEL","KeyEnv":"GROQ_KEY","InputUSD":0.2,"OutputUSD":0.4},
  {"Name":"gemini","Kind":"gemini","URL":"https://generativelanguage.googleapis.com/v1beta/models/YOUR_MODEL:generateContent","Model":"YOUR_MODEL","KeyEnv":"GEMINI_KEY","InputUSD":0.5,"OutputUSD":1.0},
  {"Name":"claude","Kind":"claude","URL":"https://api.anthropic.com/v1/messages","Model":"YOUR_MODEL","KeyEnv":"CLAUDE_KEY","Premium":true,"InputUSD":2,"OutputUSD":5},
  {"Name":"openai","Kind":"openai","URL":"https://api.openai.com/v1/chat/completions","Model":"YOUR_MODEL","KeyEnv":"OPENAI_KEY","InputUSD":1,"OutputUSD":2}
]
```

Omit unwanted entries. Set the named environment variables on all processes. Restart all roles together. A local chat-completions server can omit KeyEnv. The supplied demo has no real model weights. Provider terms and costs are separate from the software license.

The router ranks providers using an estimate of input characters divided by four plus one token, and 512 output tokens. Long inputs (600+ Unicode characters) and prompts containing debug, architecture, step by step, compare or analyze prioritize Premium entries. With no premium setting the first two ranks swap for these requests. This heuristic can be wrong, especially across languages. Ties keep configuration order. Each provider has a 20-second timeout. Failures and malformed outputs advance to the next provider. The direct route has a 90-second deadline.

GET /usage aggregates the current UTC day and preceding 29 days. Usage is grouped by provider name. Assign unique names. Estimates use returned token counts and configured rates. Missing usage, failed responses and fixture tokens can give zero cost. Caching discounts, tiers and other charges are excluded. A failed usage write is logged and cannot undo a completed request. Set vendor quotas and compare with invoices.

## Delivery

Use trim, uppercase and llm for processing. For slack or notify set NOTIFY_URL to a trusted HTTPS incoming webhook accepting a JSON text field. Both steps use that destination. For whatsapp set WHATSAPP_URL to the complete https://graph.facebook.com/VERSION/PHONE_NUMBER_ID/messages endpoint, WHATSAPP_TOKEN to the access token and WHATSAPP_TO to an authorized recipient. Only outbound text messages are supported. Account setup, approved templates when required and recipient consent are the operator's responsibility. Never use real destinations in automated tests.

## Storage and scheduling

DATABASE_URL is required. On startup the service executes schema.sql under a PostgreSQL advisory lock. The runtime database role needs creation rights in a dedicated schema. The seed file only inserts missing workflows. Modify saved workflows through PUT or the studio. The scheduler checks the current UTC minute every ten seconds. A deterministic task ID handles competing ticks while Redis retains the job. No missed-minute backfill. Redis stores job payloads and results. PostgreSQL stores accounts, scheduled input, steps and aggregated usage. Use Redis persistence and noeviction. Back up both stores, encrypt snapshots, test restoration and establish a retention policy for archives and usage.

Set REDIS_ADDR, REDIS_PASSWORD, CONCURRENCY (1–512, default 8), CONFIG, ADDR and METRICS_ADDR as needed. Workers may retry three times with a two-minute attempt timeout. A retry repeats the whole workflow. A notification or billable provider request may already have succeeded. Incoming deduplication cannot guarantee exactly-once side effects. Use an idempotent delivery service or review failures before replaying. Drain v0.1 jobs before upgrade. Roll back only after draining newer jobs and restoring compatible data and configuration.

## Observability

```sh
OTEL_EXPORTER_OTLP_ENDPOINT=http://jaeger:4318 docker compose --profile observe up -d --build --scale worker=2
```

Open Grafana on localhost port 3000 as admin using GRAFANA_PASSWORD (demo default local-grafana-demo), Prometheus on 9090 and Jaeger on 16686. Prometheus discovers workers via Docker DNS. The dashboard displays worker attempt rates and errors. API /metrics requires bearer auth and must be scraped separately if desired. The worker metrics port 9091 is unauthenticated and internal. OTLP/HTTP spans link API submissions to workers and model calls using W3C trace context. Local trace storage is ephemeral. Use persistent monitoring in production.

## Kubernetes

Use a dedicated namespace, an existing private Redis service, PostgreSQL, a secret manager, a registry and a cluster with metrics-server. The resource file defines a ClusterIP API Service, three Deployments, two PodDisruptionBudgets and CPU autoscaling from two to eight API and worker replicas. CPU may miss backlogs dominated by I/O. Watch queue age separately.

1. Build the Dockerfile, scan the image and push it to your registry. Set IMAGE to its immutable registry digest.
2. Create a Secret called flowspool-runtime via your secret manager for DATABASE_URL, REDIS_ADDR, REDIS_PASSWORD, API_TOKEN and the required provider variables. The template shares one Secret across roles. Split it by role before deploying in a restricted environment.
3. Prepare a config file with reachable providers. The local demo addresses will not work in the cluster. Set NAMESPACE and CONFIG_FILE, then run the following.

```sh
kubectl -n "$NAMESPACE" create configmap flowspool-config --from-file=flows.json="$CONFIG_FILE" --dry-run=client -o yaml | kubectl -n "$NAMESPACE" apply -f -
sed "s|flowspool:local|$IMAGE|g" ops/k8s/resources.yaml | kubectl -n "$NAMESPACE" apply -f -
for role in api worker scheduler; do kubectl -n "$NAMESPACE" rollout status deployment/flowspool-$role; done
kubectl -n "$NAMESPACE" port-forward svc/flowspool 8080:80
```

Test readiness and a non-delivery workflow privately first. Add ingress TLS, network policies and rate limits appropriate to your cluster. Restart workloads after config or secret changes. For rollback use rollout undo for each deployment with the corresponding prior Secret and ConfigMap. Check queue compatibility before allowing workers to resume.
