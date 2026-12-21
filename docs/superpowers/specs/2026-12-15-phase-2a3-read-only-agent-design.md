# Phase 2A.3 · Read-only AI agent

15 December 2026 · Approved design · [Implementation plan](../plans/2026-12-15-phase-2a3-read-only-agent.md)

**21 December 2026 update.** The [walkthrough follow-up](../plans/2026-12-21-sift-walkthrough.md#follow-up-after-the-packaged-retest) supersedes the optional message preview and oversized-batch behavior below. [Send](../../ux/workflows.html#ai-unified) keeps required reviews. The [current investigation limits](../../architecture/ai/agent.html#limits) allow one bounded correction before action.

## Outcome

An engineer can select a Pod and ask “Why is this restarting?” or ask “What is failing in this namespace?” without selecting anything. The configured model chooses the next read and explains the evidence. KubeSift supplies the tools, enforces the approved scope and shows what happened. A question about using KubeSift still works without a cluster.

[Scope](../../product/requirements.html#ai-scope) · [Interaction](../../ux/workflows.html#ai-investigations) · [Safeguards](../../security/security-model.html#ai-investigation) · [Architecture](../../architecture/overview.html#ai-agent) · [Sequence](../../roadmap/roadmap.html#phase-2a3)

## Approach

Use the existing Ask AI thread, native Kubernetes services and provider adapters. A model-directed sequence of structured calls supports new resource types without building a troubleshooting playbook for each one. A single fixed snapshot is simpler but cannot follow new leads. Giving a model an unrestricted shell would lose the existing target binding and operation reviews. The [approved-action increment](../../roadmap/roadmap.html#phase-2a4) follows read-only investigation. Reviewed container commands and local CLIs remain part of the long-term direction.

## Model and context

Use the existing provider profile and conversation model. Apply the [capability checks](../../architecture/overview.html#ai-capabilities) without sending a test prompt during setup or review. Show unverified capabilities as unknown. Allow a reviewed attempt for an unknown model, explain known incompatibilities and keep text chat available where supported. Do not require multiple calls in one turn or structured final output for serial investigation.

Bind the approved namespace or explicit cluster scope and optional selection to the live connection. Include only reviewed, validated context hints in the initial request. Ignore stale UI hints, ask when “this” is ambiguous and never widen access from a view or time range. Keep model, connection and target pinned while the engineer navigates.

## Investigation depth

Use these provisional ceilings for evaluation. Quick preserves the initial default. Choose Standard or Deep explicitly before submission. Each run can finish early. Depth changes neither permissions nor evidence fields.

| Depth | Requested tool calls | Provider submissions | Total time including approval pauses |
| --- | ---: | ---: | ---: |
| Quick | 8 | 9 | 2 minutes |
| Standard | 25 | 26 | 5 minutes |
| Deep | 60 | 61 | 10 minutes |

Allow at most one initial submission plus one per tool call. Count every call in a batch, including denials. Send the remaining read allowance with each submission. Reject a batch that will not fit in full. If results already exist, mark coverage partial and use one remaining submission to summarize them with tools disabled. After the final allowed read, request only an answer. Never increase the selected limits. Stop before exceeding any request, session or time limit, even when calls remain. Show partial findings and the exhausted limit. Compare quality, latency and cost in the [qualification suite](../../roadmap/roadmap.html#ai-evaluation) before fixing release defaults.

## One interaction

1. Keep the existing composer. Follow the [application text entry rules](../../ux/workflows.html#text-entry). Open Chat settings from the model button in the toolbar. Show history on demand. Follow the [conversation layout](../../ux/mocks/index.html#ask-ai) in both views. For connected clusters with an assigned or inherited AI profile, **Investigate** and Enter start an in-scope read-only run directly. Keep **Text only** explicit and never fall back to it. General chat retains Enter to send. Investigate works with either a selected object or a plain question. Show the target and an optional removable resource reference. General, disabled, disconnected and stale targets cannot start a run. Explain how to connect or select a valid target.
2. In Chat settings, offer **Preview investigation** for the question, scope, selection, provider, model, destination, context hints, depth, permitted evidence and usage. Explain possible billable requests. **Cancel** makes no model or cluster calls and preserves the draft. Confirm a custom gateway for investigations once per chat and exact profile binding. Validate each submission independently of whether the preview was opened.
3. Show compact activity in the thread, for example “Inspecting Deployment · Reading Pod status · Events denied”. Keep Stop, coverage gaps and unverified answers visible. Show each failure once with Retry for the latest failed question. Put the model, full activity, final budget and sent steps under Investigation details for successful and stopped runs. Reads inside the reviewed scope proceed automatically. Pause before broader access. Show the requested scope and reason, with Allow once or Decline. Declining returns a scoped refusal to the model and preserves earlier evidence. Do not retry the denied request.
4. Show observations with clickable source references, likely causes, unknowns and next checks. Each reference opens the local snapshot with target, capture time, source and any truncation. Render only references issued for this run as citations. An unknown reference cannot support a claim. State when evidence is insufficient. Never report a change as performed.
5. Keep the result in the session thread. A follow-up that needs more reads starts a new independently validated investigation. Ordinary chat keeps the 2A.2 data boundary. Never include tool results or evidence-bearing responses in ordinary history replay.

## Approved defaults for scope and follow-ups

- **Allow once** covers exactly the displayed extra read, including its operation, object or list filter, namespace and bounds. It expires after that call. A Node lookup cannot enable a cluster scan. A wider investigation requested up front can cover multiple reads within the explicitly selected scope. Omit out-of-scope resource names from results. Provide only a kind and opaque reference for a possible next read. Show the resolved target locally when requesting approval.
- **Helm status** may use a status summary already captured through the [explicit Helm view](../../security/security-model.html#helm-inspection) in the same live connection and namespace. Show its capture time. If unavailable, ask the engineer to open Helm. Investigation approval cannot authorize reading Secret-backed release records. Never pass the release payload to the model.
- **Follow-ups** may offer the prior selected resource as a visible local shortcut when the thread, model, connection and scope still match. Revalidate its UID and collect fresh evidence after validation. Do not silently include prior findings, tool calls or citations in a new request. Ask for clarification when the reference is ambiguous. Scope or model changes start without that shortcut.

## Small shared tool set

The model selects a capability and arguments. KubeSift resolves them against the existing connection and discovered descriptors. Tool arguments cannot supply a cluster connection, credentials, arbitrary URL, shell command or raw API path.

| Capability | Local behavior | Eligible provider result |
| --- | --- | --- |
| Discover | Resolve supported resources and scope using cached groups and versions, refreshing expired descriptors safely. | Group, version, resource kind, scope and supported read operations. |
| List | Fetch one bounded page for an eligible kind and scope. Allow a validated filter and a local continuation reference. | Resource references, basic state and whether more results exist. |
| Inspect | Use the dedicated detail reader where available, otherwise the guarded generic reader. Include known owner and related links, relevant event summaries or Helm release status when requested. | Identity, creation and container start times, state, conditions, reason codes, replica and restart counts, resource requests and limits, HPA targets and current values, backend ports, endpoint readiness and verified links where supported. |
| Logs | Read a bounded snapshot for an explicit container and current or previous instance. Never follow a live stream. | Availability, time window, line count and truncation. The engineer can inspect the excerpt locally. |
| Metrics | Reuse existing current or historical readers for supported targets and time windows. | Bounded CPU and memory observations, units, source, freshness and gaps. |

Apply the same contract to all [resource families](../../product/feature-matrix.html#ai-investigation), including OpenShift and installed custom resources. Discovery is not authorization. Support the advertised safe read operations the user can perform. A generic resource without reviewed status fields returns identity and creation time only. Never route a protected resource through the generic reader. For Secrets use metadata-only requests without full-object fallback. Keep Helm values, manifests and notes local. Report unsupported operations precisely.

Use one local evidence ID per snapshot, scoped to the run. Never serialize native descriptor handles, kubeconfig paths, cluster credentials or connection IDs into provider requests. Keep clickable evidence references local and release them with the thread.

## Execution and sharing

- Pin thread, profile revision, model, destination, source identity, connection generation, scope and optional resource UID. Revalidate before each read and provider submission. Distinguish same-name replacements. Never follow tab changes. A namespace investigation requires additional review for cluster-scoped objects, broader scans or another namespace. Cluster switching starts separately.
- Use a dedicated investigation instruction and structured tool events in compatible Claude Messages and OpenAI or OpenRouter Chat Completions adapters. Prioritize the live OpenAI path. Keep ordinary chat text-only. Assemble arguments fully before validating them. Execute valid calls serially and correlate every result with the originating call ID. Ignore prose as an execution request. Reject duplicate IDs, malformed calls and unknown tools. Distinguish invalid calls, refusals, early stops and incomplete streams from explicit rejection of a feature. If tool calling is unsupported, explain and offer ordinary chat without automatic fallback.
- Share only the fields above under the [evidence rules](../../security/security-model.html#ai-investigation). Offer examples of permitted fields and the first sanitized payload in the optional preview. Keep exact sanitized requests inspectable in memory afterward. Never claim future results were already previewed. Check every outgoing request and streamed response with the existing sensitive-text checks. Unknown fields, event messages, raw objects, arbitrary text, credentials and Secret values stay out. Identify names and namespaces in the preview as potentially identifying. Label supplied evidence as untrusted.
- Use one run per thread and the existing session limits. Apply the [selected depth](#investigation-depth), 50 entries per page and 8 KiB per projected result. Use the smaller of these limits and each underlying reader's caps. Keep each serialized request within 64 KiB and the run's visible answer within 32 KiB. Reserve session space before dispatch. Show gaps and stop on exhaustion. Never imply full coverage after a partial scan.
- On Stop, deletion, loss of the target or route, timeout or quit, cancel outstanding operations, release listeners, discard late events and preserve only safe partial findings in a surviving thread. Hiding chat or browsing elsewhere preserves a valid run. No automatic retries. A manual retry performs fresh validation.

## Acceptance before merge

- With controlled responses, vary the evidence for the same question. Verify that a rollout can lead to checks of termination reasons, metrics, HPA state or scheduling without enforcing a fixed path. Include an Ingress or Route with missing backends and monitoring with unverified scrape status. Exercise each depth at and beyond its limits. Preserve [2A.3 evidence restrictions](../../security/security-model.html#ai-investigation). [Excerpt consent](../../security/security-model.html#ai-excerpts) and MCP belong to later phases.

- Use deterministic transports across all three adapters for split tool arguments, multiple calls, unsupported models, refusals, malformed replies, cancellation, sensitive content, forged references, incomplete discovery and bounded loops. Prove both launch paths, one-read approval and denial, out-of-scope references, absent Helm captures, follow-up isolation, stale identities, thread isolation and zero execution in ordinary chat. Exercise every resource family and a synthetic custom API, including unavailable readers.
- Use only [existing development clusters](../../engineering/local-development.html) and the configured OpenAI profile with a compatible selected model. Use synthetic fixtures only. On kind-dev-local-a, inspect the selected shop/web-frontend Deployment and compare the cited status with an independent read. On kind-dev-local-b, ask a namespace-level question in billing and compare the invoice-api result. Verify that neither request includes the other's data. Exercise a known failing synthetic Pod in the approved explorer fixtures. If missing, record the gap and use the documented fixture workflow on the existing contexts. Never use corporate data or print the key.
- In both direct and sandbox packages verify direct submission, optional preview, scope refusal, activity, Stop, citations, sent payloads, navigation and ordinary chat with controlled responses. Record real OpenAI results separately from simulated checks. If the profile or fixtures are unavailable, report that gap. Keep keys in Keychain and raw requests out of tracked evidence. Live model quality and distribution signing remain separate from fixture coverage.

## Implementation choices left open

The implementation plan owns method names, adapter parsing details, panel integration and task boundaries. No new cluster components, persistent history, specialist diagnosis engine or per-kind AI tool catalog.
