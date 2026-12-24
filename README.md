# FlowSpool

**Self-hosted text automation in Go** · MIT · v1.0.0-rc.1

Turn a webhook or a UTC schedule into a sequence of text transformations, AI inference and message delivery. Build a workflow in the browser and run it across a pool of Go workers. The included offline providers demonstrate an outage and a successful fallback without sending data to an AI vendor.

## Run locally

Install Docker with Compose v2. In the repository root run

```sh
docker compose up -d --build --scale worker=2
```

Open [the studio](http://127.0.0.1:8080) and connect using the demo token `local-example-token`. Choose **support** and click **Run saved flow**. The first fixture returns 503. The second echoes your text. Try **New**, drag **Trim spaces** and **Uppercase** onto the canvas, enter a unique name and save. Use a five-field cron like `0 9 * * 1-5` and a scheduled input to run at 09:00 UTC on weekdays.

**Keep the demo on localhost.** It uses public credentials, local storage and simulated inference. Read [operations](OPERATIONS.md) and [security](SECURITY.md) before deployment.

```sh
export API_TOKEN=local-example-token
bash smoke.sh
bash tests/roles.sh
go run ./cmd/loadtest -n 100 -c 10
docker compose down
```

The scripts need Bash, curl and jq. The load client needs Go 1.24.4 or later. Only run these checks against a disposable demo with the original support workflow. The volumes persist after shutdown.

## Architecture

```mermaid
flowchart TD
  UI[Studio or webhook] --> API[Go API]
  API -->|Accounts and workflows| DB[(PostgreSQL)]
  DB -->|Schedules| S[UTC scheduler]
  S --> Q[(Redis and Asynq)]
  API -->|Job snapshot| Q
  Q --> W[Go workers]
  API -->|Direct request| R[Model router]
  W --> R
  R --> P[AI providers]
  R -->|Daily usage| DB
  W --> N[Slack or WhatsApp]
  W -->|Results| Q
```

The backend uses Go, Asynq, Redis, PostgreSQL and OpenTelemetry. The embedded UI uses HTML, CSS and vanilla JavaScript. The editor builds ordered text workflows. It supports drag, reorder, remove, save, test and schedules. Each step consumes the previous output. A delivery step must be last. Saved changes affect future submissions. A queued job retains its steps, while the worker uses its current provider settings.

## Examples

```sh
base=http://127.0.0.1:8080
auth="Authorization: Bearer $API_TOKEN"
curl -fsS -H "$auth" -X PUT "$base/flows/triage" \
  -d '{"Steps":["trim","llm"],"Cron":"","Text":""}'
id=$(curl -fsS -H "$auth" -H 'Idempotency-Key: demo-ticket-1' \
  -d '{"text":"  Hello  "}' "$base/hooks/triage" | jq -r .id)
curl -fsS -H "$auth" "$base/jobs/$id"
curl -fsS -H "$auth" -d '{"text":"compare two plans"}' "$base/route"
curl -fsS -H "$auth" "$base/usage"
```

The async route returns HTTP 202. Poll the job until completed, retry or archived. A repeated idempotency key with identical flow name and text reuses the task ID while Redis retains it. Keys must be at most 128 bytes. Successful results expire after one hour. The direct route returns 502 if no provider succeeds.

| Access | Endpoints |
|---|---|
| Public | GET /, /healthz, /readyz and static assets |
| Viewer | GET /me, /flows, /jobs/{id}, /usage, /metrics |
| Operator | Viewer plus POST /hooks/{flow} and /route |
| Admin | Operator plus PUT /flows/{name}, GET /users, PUT or DELETE /users/{name} |

Each deployment is one trusted workspace. Supply the bearer token on every authenticated request. Input bodies are JSON up to 64 KiB. Flow names and account names use 1–64 letters, digits, hyphens or underscores. A workflow has 1–24 steps. PUT replaces the named workflow. Saving a blank cron disables its schedule. Never put secrets into scheduled text.

## From source

Start dedicated PostgreSQL and Redis instances. Set DATABASE_URL and API_TOKEN and export them to each terminal. Redis defaults to localhost:6379. Run these commands in separate terminals from the root.

```sh
go run ./cmd/demo
ROLE=worker go run .
ROLE=scheduler go run .
ROLE=api go run .
```

For local validation use a disposable Redis instance for TEST_REDIS_ADDR, with no other workers attached. Without the variable, the Redis tests skip.

```sh
go mod verify
go vet ./...
TEST_REDIS_ADDR=127.0.0.1:6379 go test -race -count=1 ./...
go test -bench=. -benchmem ./...
python -m pip install playwright
python -m playwright install chromium
python tests/e2e.py
```

The browser test requires the running demo and exported API_TOKEN. See [validation](VALIDATION.md) for measured results, [contributing](CONTRIBUTING.md) for changes and [LICENSE](LICENSE) for the MIT terms.
