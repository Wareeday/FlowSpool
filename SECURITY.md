# Security and release checklist

Please report security concerns privately to the repository maintainer. Avoid public issues containing credentials, customer text or live endpoints.

The deployment boundary is one trusted organization. A viewer can read scheduled input and any job result given its ID. Operators can run any saved workflow, including external deliveries. Admin users can change workflows and issue access keys. There is no tenant boundary or MFA. Restrict admin credentials, rotate bearer keys and put the editor behind an identity-aware gateway as appropriate.

Review before release

- Replace all local credentials. Require TLS at ingress, private database access and verified PostgreSQL certificates. The included Redis client uses TCP. Use a private authenticated encrypted tunnel or service mesh across hosts.
- Limit ingress by client, role and concurrency. The local rate limiter is shared per API process and cannot enforce distributed budgets. Set external spend caps. Never permit anonymous traffic to control paid destinations.
- Treat provider URLs and secrets as operator configuration. Redirects are disabled. HTTP payloads and replies are bounded. Restrict egress to approved providers. Every fallback may see the same input. Do not forward untrusted model output into privileged automation.
- Keep job stores and metrics private. Review retention and backups. Notification retries can produce duplicates. Monitor queue age, errors and database health. Avoid collecting authorization headers and payloads in proxies.
- Test worker crashes, restore, overload and dependency outages in staging. Review dependency and image scans on a supported toolchain. Have an independent reviewer check access control and integration boundaries before production approval.
