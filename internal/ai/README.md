# Sift conversations and providers

This native package owns profile policy, local metadata, Keychain, catalog requests and assignment resolution. Desktop supplies immutable source identities, never Kubernetes clients. Text conversations pin an explicit target to its reviewed profile and endpoint. No environment credential import.

[Sift](../../docs/architecture/ai/agent.html) checks readiness, prepares an immutable review and starts a single turn. General and reads-off turns use text. With reads enabled, the model can answer directly or request a reviewed batch. Sift Investigator identifies a turn after the first approved read starts. Completed exchanges replay automatically within the same thread and compatible binding. The bounded window excludes local snapshots, earlier citation links and one-use grants.

Investigations bind a single review to the conversation and live connection. The agent worker validates complete tool batches, waits for one-use decisions and projects evidence through the investigation reader. Local evidence and dispatched steps belong to the request and are excluded from text history. Stop releases transient reservations. Deleting the thread removes its retained evidence.

The worker reports the remaining read allowance on each submission. A batch must fit in full. After an oversized batch, only earlier results may be summarized, within the original limits. Provider adapters control the wire format. Model eligibility follows observed capabilities for the exact route.

The [AI architecture](../../docs/architecture/ai/index.html) describes adapter and registry boundaries. Provider codecs translate checked rounds and assemble complete events. The per-turn registry validates each whole batch and binds the five capabilities to native readers. Tests substitute a second source with a restricted status projection. No external server is contacted.
