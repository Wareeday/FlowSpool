# Release candidate validation

Scope of v1.0.0-rc.1

| Milestone | Delivered |
|---|---|
| 0.2 | OpenAI-compatible and Groq chat, Claude Messages, Gemini generateContent, outbound Slack and WhatsApp text |
| 0.3 | Embedded drag-and-drop linear workflow editor, schedules and test runs |
| 0.4 | Prometheus metrics, Grafana provisioning, OpenTelemetry HTTP export and trace propagation |
| 0.5 | PostgreSQL persistence, role-based access, token rotation and revocation |
| 0.6 | Kubernetes workload manifests, probes, disruption budgets and CPU autoscaling |
| 0.7 | Price-based routing, preference for premium models and 30-day usage estimates |
| 1.0 candidate | Request limits, workflow snapshots, idempotency, regression checks, load driver and operational documentation |

These entries describe a single candidate build. They do not represent separate published tags.

## Local checks

Linux amd64, Go 1.24.4, PostgreSQL 16.2, Redis 7.2.5, two worker processes with eight execution slots each. The API, scheduler and fixture server ran as native processes. No external API keys were used.

- Go module verification, vet, race-enabled unit tests and Redis integration tests passed. Tests cover native request formats, pricing order, status handling, scheduled processing and duplicate schedule suppression.
- Smoke and account checks passed for fallback, role restrictions, revocation, usage and repeat submission with the same idempotency key.
- The Chromium test connected, dragged a step, added a second step, saved a new workflow and received the uppercase result.
- Compose configuration including the observe profile passed parsing. Kubeconform validated all eight Kubernetes resources in strict mode.
- In the final local run the load client verified all 100 jobs at concurrency 10 in 6.56 seconds. Median observed completion was 672 ms and p95 was 913 ms. Polls occur every 250 ms. Across three comparable successful runs p95 ranged from 0.91 to 1.86 seconds. These are short fixture runs. They do not establish sustained capacity, model latency or an availability target.

## Still required before a production release

Run container builds and the full observability profile, inspect real traces, verify dashboards, exercise the cluster rollout and HPA under representative load, test approved vendor sandbox accounts and confirm billing data. Complete a dependency and image scan, independent security review, staging recovery drill and sustained load test. Automated CI is provided. A passing hosted run has not been verified.
