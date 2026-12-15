# Phase 2A.3 · Read-only AI agent

15 December 2026 · Proposed design for review

## Outcome

An engineer can select a Pod and ask “Why is this restarting?” or ask “What is failing in this namespace?” without selecting anything. The configured model chooses the next read and explains the evidence. KubeSift supplies the tools, enforces the approved scope and shows what happened. A question about using KubeSift still works without a cluster.

[Scope](../../product/requirements.html#ai-scope) · [Interaction](../../ux/workflows.html#ai-investigations) · [Safeguards](../../security/security-model.html#ai-investigation) · [Architecture](../../architecture/overview.html#ai-agent) · [Sequence](../../roadmap/roadmap.html#phase-2a3)

## Approach

Use the existing Ask AI thread, native Kubernetes services and provider adapters. A model-directed sequence of structured calls supports new resource types without building a troubleshooting playbook for each one. A single fixed snapshot is simpler but cannot follow new leads. Giving a model an unrestricted shell would lose the existing target binding and operation reviews. The [approved-action increment](../../roadmap/roadmap.html#phase-2a4) follows read-only investigation. Reviewed container commands and local CLIs remain part of the long-term direction.

## One interaction

1. Keep the existing composer. Add **Investigate** beside Send in a cluster thread. Enter sends ordinary chat by default. Investigate works with either a selected object or a plain question. Show the target and an optional removable resource reference. General, disabled, disconnected and stale targets cannot start a run. Explain how to connect or select a valid target.
2. Show one review of the question, cluster, namespace or explicit cluster scope, resource if selected, provider, model, destination, evidence categories and usage. Explain that one investigation can make multiple billable requests. Provide **Investigate once** and **Cancel**. Cancellation makes no model or cluster calls. Preserve the draft.
3. Show compact activity in the thread, for example “Inspecting Deployment · Reading Pod status · Events denied”. Keep Stop visible. Reads inside the reviewed scope proceed automatically. Pause before broader access. Show the requested scope and reason, with Allow once or Decline. Declining returns a scoped refusal to the model and preserves earlier evidence. Do not retry the denied request.
4. Show observations with clickable source references, likely causes, unknowns and next checks. Each reference opens the local snapshot with target, capture time, source and any truncation. Render only references issued for this run as citations. An unknown reference cannot support a claim. State when evidence is insufficient. Never report a change as performed.
5. Keep the result in the session thread. A follow-up that needs more reads starts a new reviewed investigation. Ordinary chat keeps the 2A.2 data boundary. Never include tool results or evidence-bearing responses in ordinary history replay.

## Proposed defaults for scope and follow-ups

- **Allow once** covers exactly the displayed extra read, including its operation, object or list filter, namespace and bounds. It expires after that call. A Node lookup cannot enable a cluster scan. A wider investigation requested up front can cover multiple reads within the explicitly reviewed scope. Omit out-of-scope resource names from results. Provide only a kind and opaque reference for a possible next read. Show the resolved target locally when requesting approval.
- **Helm status** may use a status summary already captured through the [explicit Helm view](../../security/security-model.html#helm-inspection) in the same live connection and namespace. Show its capture time. If unavailable, ask the engineer to open Helm. Investigation approval cannot authorize reading Secret-backed release records. Never pass the release payload to the model.
- **Follow-ups** may offer the prior selected resource as a visible local shortcut when the thread, model, connection and scope still match. Revalidate its UID and collect fresh evidence after review. Do not silently include prior findings, tool calls or citations in a new request. Ask for clarification when the reference is ambiguous. Scope or model changes start without that shortcut.

## Small shared tool set

The model selects a capability and arguments. KubeSift resolves them against the existing connection and discovered descriptors. Tool arguments cannot supply a cluster connection, credentials, arbitrary URL, shell command or raw API path.

| Capability | Local behavior | Eligible provider result |
| --- | --- | --- |
| Discover | Resolve supported resources and scope using cached groups and versions, refreshing expired descriptors safely. | Group, version, resource kind, scope and supported read operations. |
| List | Fetch one bounded page for an eligible kind and scope. Allow a validated filter and a local continuation reference. | Resource references, basic state and whether more results exist. |
| Inspect | Use the dedicated detail reader where available, otherwise the guarded generic reader. Include known owner and related links, relevant event summaries or Helm release status when requested. | Resource identity, creation time, state, conditions, reason codes, counts and verified relationship references. |
| Logs | Read a bounded snapshot for an explicit container and current or previous instance. Never follow a live stream. | Availability, time window, line count and truncation. The engineer can inspect the excerpt locally. |
| Metrics | Reuse existing current or historical readers for supported targets and time windows. | Bounded CPU and memory observations, units, source, freshness and gaps. |

Apply the same contract to all [resource families](../../product/feature-matrix.html#ai-investigation), including OpenShift and installed custom resources. Discovery is not authorization. Support the advertised safe read operations the user can perform. A generic resource without reviewed status fields returns identity and creation time only. Never route a protected resource through the generic reader. For Secrets use metadata-only requests without full-object fallback. Keep Helm values, manifests and notes local. Report unsupported operations precisely.

Use one local evidence ID per snapshot, scoped to the run. Never serialize native descriptor handles, kubeconfig paths, cluster credentials or connection IDs into provider requests. Keep clickable evidence references local and release them with the thread.

## Execution and sharing

- Pin thread, profile revision, model, destination, source identity, connection generation, scope and optional resource UID. Revalidate before each read and provider submission. Distinguish same-name replacements. Never follow tab changes. A namespace investigation requires additional review for cluster-scoped objects, broader scans or another namespace. Cluster switching starts separately.
- Use a dedicated investigation instruction and structured tool events in compatible Claude Messages and OpenAI or OpenRouter Chat Completions adapters. Prioritize the live OpenAI path. Keep ordinary chat text-only. Assemble arguments fully before validating them. Execute valid calls serially and correlate every result with the originating call ID. Ignore prose as an execution request. Reject duplicate IDs, malformed calls and unknown tools. If tool calling is unsupported, explain and offer ordinary chat without automatic fallback.
- Share only the fields above under the [evidence rules](../../security/security-model.html#ai-investigation). Show examples of the permitted fields and the first sanitized payload before approval. Keep exact sanitized requests inspectable in memory afterward. Never claim future results were already previewed. Check every outgoing request and streamed response with the existing sensitive-text checks. Unknown fields, event messages, raw objects, arbitrary text, credentials and Secret values stay out. Expose names and namespaces in the review as potentially identifying. Label supplied evidence as untrusted.
- Use one run per thread and the existing session limits. Proposed starting limits are eight tool calls, at most nine provider submissions, two minutes total, 50 entries per page and 8 KiB per projected result. Use the smaller of these limits and each underlying reader's caps. Keep each serialized request within 64 KiB and the run's visible answer within 32 KiB. Reserve session space before dispatch. Show gaps and stop on exhaustion. Never imply full coverage after a partial scan.
- On Stop, deletion, loss of the target or route, timeout or quit, cancel outstanding operations, release listeners, discard late events and preserve only safe partial findings in a surviving thread. Hiding chat or browsing elsewhere preserves a valid run. No automatic retries. A retry starts a fresh review.

## Acceptance before merge

- Use deterministic transports across all three adapters for split tool arguments, multiple calls, unsupported models, refusals, malformed replies, cancellation, sensitive content, forged references, incomplete discovery and bounded loops. Prove both launch paths, one-read approval and denial, out-of-scope references, absent Helm captures, follow-up isolation, stale identities, thread isolation and zero execution in ordinary chat. Exercise every resource family and a synthetic custom API, including unavailable readers.
- Use only [existing development clusters](../../engineering/local-development.html) and the configured OpenAI profile with a compatible selected model. Use synthetic fixtures only. On kind-dev-local-a, inspect the selected shop/web-frontend Deployment and compare the cited status with an independent read. On kind-dev-local-b, ask a namespace-level question in billing and compare the invoice-api result. Verify that neither request includes the other's data. Exercise a known failing synthetic Pod in the approved explorer fixtures. If missing, record the gap and use the documented fixture workflow on the existing contexts. Never use corporate data or print the key.
- In both direct and sandbox packages verify review, scope refusal, activity, Stop, citations, sent payloads, navigation and ordinary chat with controlled responses. Record real OpenAI results separately from simulated checks. If the profile or fixtures are unavailable, report that gap. Keep keys in Keychain and raw requests out of tracked evidence. Live model quality and distribution signing remain separate from fixture coverage.

## Implementation choices left open

Choose internal method names, adapter parsing details, layout within the existing panel and task boundaries during planning. The proposed Investigate action, first-pass field limits and run budgets are design choices for review. No new cluster components, persistent history, specialist diagnosis engine or per-kind AI tool catalog.
