# Phase 2A.3 · Read-Only AI Agent Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Let an engineer investigate the selected resource or a question about a cluster, inspect the evidence behind the answer and stop at any time.

**Architecture:** Extend the existing Go chat service with one reviewed, cancellable investigation per thread. A small native reader layer routes five capabilities to existing Kubernetes and Helm services. The provider chooses the next read, while React presents scope, decisions, progress and citations through Wails.

**Tech Stack:** Existing Go, client-go, Wails, React, TypeScript, Vitest and happy-dom versions. No new runtime dependency or cluster component.

**Spec:** [Approved 2A.3 design](../specs/2026-12-15-phase-2a3-read-only-agent-design.md) · [Scope](../../product/feature-matrix.html#ai-investigation) · [UX](../../ux/workflows.html#ai-investigations) · [Evidence rules](../../security/security-model.html#ai-investigation)

## Global Constraints

- Use `superpowers:executing-plans` in a separate implementation session. Start from current clean `origin/develop` containing this plan. Use `feature/phase-2a3-read-only-agent` in the existing checkout. No worktree without explicit user approval. One integrated PR with one fresh independent review under the [Git workflow](../../engineering/gitworkflow.md).
- Read `AGENTS.md`, the [checkpoint](../../../.superpowers/sdd/status.md), [source layout](../../engineering/engineering.html#source-layout) and [Kubernetes development skill](../../../.agents/skills/kubesift-kubernetes-development/SKILL.md). Use root-relative commands and existing file headers. Prepare missing dependencies and embedded assets per [local development](../../engineering/local-development.html). Update checkboxes after verification. Commit only task paths. Detailed notes belong in ignored `.superpowers/sdd/`.
- Preserve 2A.2 text chat, gateway confirmation, session-only storage, model choice and target isolation. No tool execution from text, General chat or a disabled, disconnected or stale route. No writes, shell, container exec, arbitrary URL, raw query, new credential path or provider fallback.
- One active request per thread. Use the [reviewed depth ceilings](../specs/2026-12-15-phase-2a3-read-only-agent-design.md#investigation-depth), 50 entries per page, 8 KiB per projected result, 64 KiB per serialized request and 32 KiB of visible answer. Honor smaller existing caps and the shared 16 MiB session limit. Never silently imply full coverage.
- Synthetic transports for automated and packaged fixture checks. Real inference only for the authorized OpenAI checks in Task 8 with synthetic evidence on `kind-dev-local-a` and `kind-dev-local-b`. No corporate data. Keep credentials in Keychain. Do not inspect keys, persist raw evidence or alter system trust.

## Review Focus

- A same-name replacement or reconnect during approval must stop the old run before any further transfer (Tasks 1, 5).
- A cross-namespace link or cursor must reveal no outside name and a single approval must never authorize a second read (Tasks 1–2, 5).
- Private fields can occur inside custom objects, Helm records, log fragments, error text or streamed arguments (Tasks 2–4).
- A partial multi-call stream, duplicate ID or exhausted budget must never cause speculative reads or silent retries (Tasks 4–5).
- A late event, citation or ordinary retry must never move evidence into another turn or resurrect a deleted thread (Tasks 5–7).

---

## File map and execution order

`internal/investigation/` owns validated reads, scope and projections. It imports existing domain services, with no desktop or provider dependencies. `internal/ai/` owns tool protocols, approvals and run lifetime. `internal/desktop/` injects services and exposes narrow operations. `frontend/src/ai/` extends the mounted panel. Use the signatures below as contracts. Fixture variable names in assertions denote local test data. Begin each task with the named failing cases, then rerun the same tests after implementation.

### Task 1 · Bind scope and authorize exact reads

**Files** · Create `internal/investigation/{scope.go,tools.go,scope_test.go,README.md}`. Use existing `internal/model/types.go` and `internal/kube/workload_types.go`.

**Interfaces** · Define `Scope{Connection model.ConnectionRef, Namespace, ProjectUID, SelectionPlural string, ClusterWide bool, Selection *kube.ResourceRef}`, `Call{ID, Name string, Arguments json.RawMessage}` and `Parse(c Call) (Read, error)`. A typed `Read` holds validated action, resource or reference, filter and bounds. Define `NewRun(scope Scope) *Run`, `(*Run).Check(r Read) (Decision, error)` and `(*Run).Decide(id string, allow bool) (Read, error)`. For a generic selection validate SelectionPlural against the selected API version and kind. A Decision has a local ID, exact display target, operation, reason and `NeedsApproval`.

- [x] Write `TestScope` and `TestToolArguments`. Cover explicit namespace versus cluster, selected UID, mismatched connections, empty scope, invalid names, duplicate JSON keys, hidden extra fields and replay of an expired or declined decision.

```go
d, err := run.Check(nodeLookup)
if err != nil || !d.NeedsApproval { t.Fatal("scope escaped") }
if _, err := run.Decide(d.ID, true); err != nil { t.Fatal(err) }
if _, err := run.Decide(d.ID, true); err == nil { t.Fatal("reused approval") }
```

- [x] Run `go test ./internal/investigation -run 'Scope|ToolArguments'`. Expect RED for missing validation.
- [x] Give each tool a closed argument schema shared by local validation and provider declarations. Use `discover(group, version)`, `list(resource, namespace, namePrefix, page)`, `inspect(ref, section, resource, namespace, name)`, `logs(ref, container, previous, lines)` and `metrics(ref, preset)`. Parameters are optional only when the reviewed scope or a native reference supplies them. Use run-local resource tokens issued by discovery, list or selection. Inspect requires either a known ref or a discovered resource token and a validated named address for get-only APIs. Limit sections to overview, events, relationships and captured Helm status. Issue opaque container references so Logs can select an exact container without exporting environment data. Use opaque tokens for cursors and references. Never accept connection IDs, URLs, arbitrary paths or executable instructions as arguments.
- [x] Resolve each request to one canonical read before authorization. Treat API discovery as capability metadata. Require an explicit namespace, a selected cluster-scoped object or an explicit cluster-wide review. A review for one cluster-scoped object grants only that object. In namespace mode require a separate decision for cluster-scoped objects, other namespaces or broader scans. Bind Allow once to the pending call and its exact parameters. Decline suppresses identical reads for that run. Use a native reason label. Keep external names local until allowed. Invalidate handles on generation, run or UID change.
- [x] Rerun the Task 1 command for PASS. Commit **feat: phase2a3-task1 bind investigation reads to explicit scopes**.

### Task 2 · Discover, list and inspect across resource families

**Files** · Create `internal/investigation/{reader.go,inventory.go,inspect.go,projection.go,reader_test.go,projection_test.go}`. Reuse `internal/kube/{discovery.go,generic_resources.go,details.go,events.go,secret_metadata.go,openshift.go}` and the dedicated inventory readers.

**Interfaces** · `NewReader(k *kube.Service, h *helmreader.Service) *Reader` and `(*Reader).Read(ctx context.Context, run *Run, r Read) (Snapshot, error)` consume Task 1. Define `Snapshot` with local ID, source, acquired time, exact target, partial flags, local detail and a separate `Result` containing only approved fields. `Project(s Snapshot) ([]byte, error)` encodes Result, evidence ID, time and gaps.

- [x] Write `TestAgentInventory`, `TestAgentInspect` and `TestAgentProjection` against controlled read transports. Exercise workloads, networking, storage, configuration, access, availability, namespaces, nodes, events, OpenShift APIs and a custom Widget. Include duplicate names, UID replacement, discovery expiry, get-only and list-only APIs, partial discovery and RBAC denial. Check both sides of the page and byte limits.

```go
if len(rows) != 50 || next == "" || second[0].Name != "item-051" { t.Fatal("lost page boundary") }
if len(body) > 8<<10 || bytes.Contains(body, []byte(privateMarker)) { t.Fatal("unsafe projection") }
```

- [x] Run `go test ./internal/investigation -run 'AgentInventory|AgentInspect|AgentProjection'` and confirm RED.
- [x] Resolve descriptors with `ReadAPIGroups` and `ReadAPIResources`. Use dedicated readers for protected kinds. Reuse `ReadGenericResources` and `ReadGenericDetail` only where permitted. Refresh a stale descriptor once and require the same canonical resource and scope. Distinguish forbidden, stale, unsupported, missing, truncated and empty. Keep discovery partial if a group fails.
- [x] Map dedicated families to existing `ReadWorkloads`, `ReadNetworking`, `ReadStorage`, `ReadConfiguration`, `ReadAccessControl`, `ReadAvailability`, `ReadClusterResources`, `ReadEventInventory` and OpenShift workflow or project readers. Use overview and UID-scoped event reads for detail. Expose `(*Reader).ValidateSelection(ctx context.Context, scope Scope) error` for the approved initial identity check. A nil selection needs no API read. Retain discovered address and verified owner/reference semantics. A matching label alone never proves ownership. Never fall back to full Secret reads.
- [x] Page bounded reader results locally. Some existing readers return 100 rows. Keep only bounded eligible overflow and the upstream cursor under a run-local continuation tied to query, scope and generation. Apply the validated name prefix and stop before row 51 or the next whole item exceeding 8 KiB. Preserve continuation even for an empty filtered page. Show truncation if continuation is unavailable.
- [x] Construct projections field by field per the design table. Include safe type, identity, creation time, status codes, numeric counts, conditions and verified links. Unknown custom kinds provide identity and creation time only. Omit free text, arbitrary labels and annotations, raw errors, object JSON, YAML, configuration, messages and credentials. Out-of-scope references contain only kind and an opaque token. Test nested private markers, misleading event text and same-name replacements.
- [x] Cover rollout and Pod start times, restarts, resource limits, HPA targets and observations, Route admission, Ingress backends, Service ports and ready endpoints with synthetic fixtures. Project only reviewed typed fields from supported readers. Record missing inputs explicitly. A monitor object alone cannot establish scrape health.
- [x] Run `go test -race ./internal/investigation ./internal/kube` for PASS. Commit **feat: phase2a3-task2 project bounded Kubernetes evidence**.

### Task 3 · Local log snapshots, metrics and captured Helm status

**Files** · Create `internal/investigation/{observations.go,observations_test.go}`, `internal/kube/{log_snapshot.go,log_snapshot_test.go}` and `internal/helmreader/{captured_status.go,captured_status_test.go}`. Modify `internal/investigation/reader.go`, `internal/kube/logs.go` and `internal/helmreader/inventory.go`.

**Interfaces** · Extend Task 2's reader. Add `(*kube.Service).LogSnapshot(ctx context.Context, req LogRequest) (LogExcerpt, error)` and `(*helmreader.Service).CapturedStatus(scope Scope) (CapturedRelease, bool)`. LogExcerpt includes local text, line count, time bounds and truncation. CapturedRelease holds name, revision, status and capture time only.

- [x] Write `TestAgentObservations`, `TestLogSnapshot` and `TestCapturedStatus` for multi-container selection, previous logs, cancellation, stale UID, absent metrics, forbidden history, stale Helm scopes and private data. Assert `if bytes.Contains(body, []byte(logMarker)) || storageReads != 0 { t.Fatal("unexpected disclosure or Helm read") }` after the captured-status query.
- [x] Run `go test ./internal/investigation ./internal/kube ./internal/helmreader -run 'AgentObservations|LogSnapshot|CapturedStatus'` for RED.
- [x] Reuse `validateLog` and the bounded native transport. Require an explicit Pod container, no Follow, at most 100 lines and 16 KiB of local excerpt. Close on cancellation. Recheck UID after reading and discard changed targets. Keep text in the local snapshot only. Send availability, time window, count and truncation. Never allocate a visible terminal or log session.
- [x] Reuse `ReadCurrentMetrics` and `ReadHistoricalMetrics` with supported targets and configured source presets. Keep units and freshness, distinguish zero from gaps and stop if the selected source changes. No model-defined expressions or endpoints.
- [x] Retain only the summarized statuses already produced by a successful explicit Helm page read under its native snapshot. Match connection generation, namespace, driver and release name. Clear with CloseScope, refresh or disconnect. A missing capture asks the user to open Helm. Never call `ListReleases` or access release storage on behalf of an investigation.
- [x] Rerun the Task 3 command with `-race` for PASS. Commit **feat: phase2a3-task3 add local observations and captured Helm status**.

### Task 4 · Add structured provider turns without changing text chat

**Files** · Create `internal/ai/{agent_wire.go,agent_stream.go,agent_wire_test.go,agent_stream_test.go}`. Modify `internal/ai/{chat_transport.go,chat_stream.go}` only to share transport and framing helpers. Retain ordinary text decoder tests.

**Interfaces** · Import `internal/investigation` as `inv`. Define `agentReply{Text string, Calls []inv.Call}`, `agentStep{Reply agentReply, Results []inv.Result}`, `agentRequest(b binding, q Investigation, steps []agentStep, remaining int) (prepared, error)` and `(*Service).agentTurn(ctx context.Context, b binding, p prepared, key string) (agentReply, error)`. Define `Investigation{ThreadID, Model, Question string, Depth Depth, Context ContextHints, Scope inv.Scope, ConfirmedEndpoint *Endpoint}`. Use complete validated turns before dispatching any call.

- [x] Write `TestAgentWire` and `TestAgentStream` with synthetic OpenAI, OpenRouter and Claude event streams, including a prefixed gateway. Split JSON, UTF-8 and call IDs across frames. Exercise interleaved calls, missing terminators, only text, bad types, injected prose, unknown tools, duplicate IDs, limits, credential sentinels and unsupported models.

```go
if len(reply.Calls) != 2 || reply.Calls[1].ID != "second" { t.Fatal("call ordering") }
if !bytes.Contains(next.body, []byte("second")) || bytes.Contains(next.body, []byte(localOnly)) { t.Fatal("result binding") }
```

- [x] Run `go test ./internal/ai -run 'AgentWire|AgentStream'` for RED.
- [x] Test and implement [model capabilities](../../architecture/overview.html#ai-capabilities) in `internal/ai/agent_wire.go` and its tests. Keep session evidence per binding and operation. Cover manual IDs, unknown models, single-call-only support, unsupported tools and changed gateways. Never infer tool support from a catalog entry or probe during review.
- [x] Define `ContextHints` for verified platform, known view, container reference and bounded time window. Accept only allowlisted values and run-local references tied to the selection. Verify container identity before any dependent read. Resolve relative times once and pin them for approval. Define `Depth` as a closed choice and reject unknown values.
- [x] Build the first request with the selected model, fixed investigation instruction, question, reviewed scope description, optional safe selection, validated context hints and Task 1 schemas. Exclude native IDs, historical messages and all snapshots. Instruct the model to treat evidence as data, cite issued IDs as `[E1]`, name gaps, distinguish observation from hypothesis, request clarification when needed and never claim execution.
- [x] Use the existing verified HTTPS destination, auth and timeout policy. For [OpenAI](https://developers.openai.com/api/docs/guides/function-calling/) and [OpenRouter](https://openrouter.ai/docs/guides/features/tool-calling), assemble Chat Completions tool deltas by index. Append the validated assistant call batch and a tool response per corresponding `tool_call_id`. For [Claude](https://platform.claude.com/docs/en/agents-and-tools/tool-use/implement-tool-use), assemble tool-use blocks by index and return matching tool-result blocks together. Preserve required protocol ordering. Never copy unsupported provider fields or arbitrary prose into the next request.
- [x] Limit decoded argument bytes to 8 KiB per call and reuse framing limits. Validate the entire batch and terminal event before returning calls. Check decoded strings, including nested argument JSON and IDs, against `checkText` and the stored key. Keep the existing `outputGate` for visible responses. A malformed batch yields zero reads. Return an actionable unsupported state with no automatic provider, protocol or text fallback.
- [x] Run `go test -race ./internal/ai -run 'AgentWire|AgentStream|Chat'` for PASS. Commit **feat: phase2a3-task4 support structured investigation turns**.

### Task 5 · Run one reviewed investigation inside Chats

**Files** · Create `internal/ai/{agent.go,agent_run.go,agent_test.go,agent_run_test.go}`. Update `internal/ai/{chat.go,chat_request.go,chat_run.go,chat_request_test.go,README.md}`.

**Interfaces** · Inject `AgentAccess` with `Lifetime(target ChatTarget, scope inv.Scope) (context.Context, error)`, `ValidateSelection(ctx context.Context, scope inv.Scope) error` and Task 2's `Read` signature. Use `(*Chats).SetAgentAccess(a AgentAccess)` once at construction. Add these native methods. `Review` contains the review ID, sanitized first payload, pinned scope and sharing summary. `EvidenceView` holds one local display snapshot. `RunView` holds activity, pending decision, evidence IDs and payload count for one request.

```go
ReviewInvestigation(q Investigation) (Review, error)
StartInvestigation(q Investigation, reviewID string) (ChatView, error)
DecideRead(threadID, requestID, decisionID string, allow bool) error
Evidence(threadID, requestID, evidenceID string) (EvidenceView, error)
SentStep(threadID, requestID string, index int) (Payload, error)
```

- [x] Write `TestAgentReview`, `TestAgentLoop`, `TestAgentIsolation` and `TestAgentLimits` with a blocked transport, controllable clock and fake reader. Test no I/O during review, double start, modified scope, stale UID, cancellation during a prompt, late response after delete, multi-call ordering and refusal of a repeated denied read. Table-test each depth at and one beyond the call, submission and deadline limits. Include approval pauses, a batch that exceeds the remaining budget, a changed depth or hint after review and early exhaustion of the request or session byte limit.

```go
if callsBeforeApprove != 0 || readsBeforeApprove != 0 { t.Fatal("premature dispatch") }
if reads != tc.wantReads || posts > tc.maxSubmissions { t.Fatal("budget") }
if bytes.Contains(ordinary.body, []byte(evidenceMarker)) { t.Fatal("chat replay") }
```

- [x] Run `go test ./internal/ai -run 'Agent|Investigation'` for RED.
- [x] Bind a five-minute, single-use review to exact initial bytes, depth, normalized hints, scope including optional UID, model, endpoint and auth, thread and profile revisions. Rebuild and compare on start. Check local connection identity without Kubernetes or provider calls during review. Only after confirmation obtain the credential through `savedCredential` and validate the selected UID before using it. Discard any initial identity check content. Require a fresh UID check whenever the selection is read. Stop on a missing or replaced target. Never treat selection as proof an object still exists.
- [x] Share `ActiveRequestID`, `withRoutes`, Stop, deletion, invalidation, session accounting and worker cleanup. Respect configuration → source registry → conversation lock order. Call connection checks outside these locks. Link cancellation to the native connection lifetime. Revalidate the binding before each tool read and provider call and after each wait. Reject stale completion before publishing.
- [x] Resolve the selected depth to native ceilings in `internal/ai/agent_run.go`. Drive a serial loop under one deadline from confirmation. Include pauses in elapsed time. Publish remaining calls, submissions, deadline and stop reason in RunView. Count requested calls including denials. Preflight each complete batch against remaining slots. On exhaustion stop with partial coverage. For an extra read pause on Task 1's one-use decision and cancel the wait on Stop or deadline. A declined result carries no target data. Store one local snapshot and one scoped evidence ID for each permitted result. Pass only projected results into Task 4. Recheck the encoded payload and decoded strings on every submission. Keep the run transcript independent of the ordinary `message` string decoder in `containsKey`, which cannot decode nested tool content. Preserve sanitized, actually dispatched request bodies separately by step. Never dispatch a body above 64 KiB.
- [x] Reserve bytes before retaining each request, answer, snapshot, pending page and local excerpt. Update `finishLocked` for agent turns so only unused bytes return to the budget. Do not rely on the ordinary single `sent[requestID]` case. Release transient state at completion and retained evidence on deletion or quit. Keep safe partial results on Stop. Test at each limit, cancellation before first dispatch and no double release.
- [x] Add `Investigation bool` and `Run *RunView` to `Turn` using named constructors. Deep-copy nested views on publication. Exclude all investigation turns from ordinary `buildRequest` replay and reject their IDs in `prepare` retry. Reinvestigation starts with fresh review and evidence. Allow only issued references in the current run to act as citations. Mark unsupported or missing citations as unverified. Never represent a provider assertion as a completed operation.
- [x] With deterministic turns vary the evidence for the same rollout question and verify different follow-up reads. Test a denied Node read, missing historical metrics, unavailable Route backends and an unverified scrape. Assert citation and gap handling. Keep the sequence in test fixtures only.
- [x] Run `go test -race ./internal/ai ./internal/investigation` for PASS. Commit **feat: phase2a3-task5 orchestrate scoped read-only investigations**.

- [x] Send the remaining read allowance, reject oversized batches intact and request a summary of prior evidence within the selected limits. Distinguish invalid calls and interrupted replies from explicit feature rejection. Test all depths and provider formats with controlled responses.

### Task 6 · Bind desktop requests to live connections

**Files** · Create `internal/desktop/{ai_agent.go,ai_agent_test.go}`. Update `internal/desktop/ai_chat.go` and regenerate `frontend/bindings/internal/` including `ai`, `desktop` and `investigation`.

**Interfaces** · Implement `ai.AgentAccess` using a private adapter over `ExplorerService`. Add `AIService` wrappers for Task 5's five methods with unchanged signatures. Continue using `ViewChat`, `StopChat` and `ai-chat-changed`. Keep `frontend/src/ai/api.ts` as the generated service boundary.

- [x] Write `TestAgentDesktop` for mismatched thread/source, same label across contexts, changed generation, revoked assignment, tab switch, disconnect and stale decision after thread deletion. Assert `if reads != 0 || posts != 0 { t.Fatal("invalid target issued work") }` for invalid starts. Inspect generated JSON for private handles, credentials and raw objects.
- [x] Run `go test ./internal/desktop -run AgentDesktop` for RED.
- [x] Delegate selection validation to Task 2’s exact-target method. Construct one reader from `explorer.core.kube` and `explorer.core.helm` in `chatStore`. Use `Coordinator.GetConnection` for the captured ref and compare source and context to the pinned target. Validate generation and use `connections.Lifetime` for cancellation. Respect restricted connections and existing project identity guards. Do not change the user's tab, namespace or active inventory. Reject mismatched views, disconnected states and blank scope.
- [x] Run `wails3 task bindings` and inspect the diff. No export of a generic execute/read operation or direct mutable state. Run `go test -race ./internal/desktop ./internal/ai ./internal/investigation` and `npm run typecheck` for PASS. Update affected typed fixtures where new fields require them.
- [x] Commit **feat: phase2a3-task6 bind agent reviews to the desktop connection**.

### Task 7 · Review, follow and inspect an investigation

**Files** · Modify `frontend/src/{App.tsx,styles.css}` and `frontend/src/ai/{useChat.ts,InvestigationPanel.tsx,ChatMessage.tsx,ChatWorkspace.test.tsx,useChat.test.tsx}`. Create `frontend/src/ai/{InvestigationReview.tsx,RunActivity.tsx,Investigation.test.tsx}`. Connect visible selection in `frontend/src/{discovery/APIResourceBrowser.tsx,workspace/Workspace.tsx,openshift/WorkflowWorkspace.tsx}` where the existing workspace state lacks it.

**Interfaces** · Extend `useChat(settings, target, hints, scope?: Scope)` using generated models. Expose `investigate()`, `startInvestigation()`, `decideRead(id: string, allow: boolean)`, `showEvidence(requestID: string, evidenceID: string)` and `showStep(requestID: string, index: number)` as async controller actions. Reuse existing refresh, version checks, Stop and focus handling.

- [x] Mount the real panel with a fake bridge. Write `Enter keeps General text chat`, `optional preview makes no request`, `dismiss keeps draft`, `selection removal keeps namespace`, `one decision per call` and `late citation stays with its turn`. Include General, missing connection, conflicting selection, stale modal, unsupported model and expanded view.

```ts
expect(api.StartInvestigation).not.toHaveBeenCalled() // optional preview
expect(api.DecideRead).toHaveBeenCalledWith(threadID, requestID, decisionID, false)
expect(api.Evidence).not.toHaveBeenCalled() // forged citation
```

- [x] Run `npm test -- Investigation useChat ChatWorkspace` for RED.
- [x] Derive scope from the matching live tab and visible resource, including project UID when applicable. Keep identity and validated Task 4 hints only. Remove dependent hints with their selection and ask for clarification on ambiguous targets. Use an exact object scope for a selected cluster-scoped resource unless wider access is explicitly reviewed. For a custom resource include its canonical group, version and plural from discovery. Never send a capture or tab's stale selection. Allow a removable target, plain namespace question or explicitly chosen cluster scope. Do not infer cluster-wide access from an empty namespace.
- [x] Exercise model status, removable hints and depth in the mounted panel. Default to Quick. Display each option's ceilings and possible cost. Invalidate any earlier preview after changing an option. Verify budget exhaustion and unavailable tool handling without switching models.
- [x] Place **Investigate** beside **Text only**. Enter starts the investigation after local validation in enabled cluster chats. Retain multiline and IME behavior. Replace the unconditional no-access label with accurate text and investigation states. Offer an optional preview of the exact question, scope, selected object, context hints, depth, model capabilities, provider, URL, identifying fields, limits, multiple billable requests, permitted categories and initial sanitized payload. Preserve separate custom endpoint confirmation. List example permitted fields and explain that names and namespaces can identify infrastructure. Show the initial payload only and explain that later requests depend on tool results. **Investigate once** starts the reviewed run. **Cancel** or Escape keeps the draft and restores focus. Invalidate review on changes.
- [x] Present compact read activity, limits, Stop and a local pending scope card showing exact target, operation, filter, bounds, reason, **Allow once** and **Decline**. Never approve on selection, navigation or keyboard focus. Show partial or denied coverage. Keep hidden and background runs pinned. Disable duplicate actions. Retry validates the current binding again. Offer a prior resource shortcut only on matching thread, model, connection and scope.
- [x] Make known references clickable outside code spans and fences. Show immutable local evidence, source, capture time and truncation. Keep raw log excerpts local and escaped. Offer per-step sent inspection. Invalid citations stay inert and unverified. Test switched threads, Stop while waiting, close and restore, delayed reads, deletion, partial output, unknown IDs and ordinary chat isolation.
- [x] Run `npm test -- Investigation useChat ChatMessage ChatHistory ChatWorkspace`, `npm run lint` and `npm run typecheck` for PASS. Commit **feat: phase2a3-task7 review investigations and inspect cited evidence**.

- [x] Start scoped read-only investigations directly for configured clusters. Check inherited and pinned profiles, optional preview, custom gateway confirmation, repeated questions, disabled routes, stale preparation, explicit retry and separate wider-read decisions.

- [x] Check the [conversation layout](../../ux/mocks/index.html#ask-ai) in a narrow sidebar and expanded workspace with synthetic replies. Keep settings outside the transcript, show warnings and broader-read decisions directly, and make evidence and sent steps available on demand.

- [x] Apply the [text entry rules](../../ux/workflows.html#text-entry) across the application and verify the Model field in an isolated macOS build.

- [x] Check the compact toolbar, on-demand history, growing question field and single failure notice with Retry in both layouts.

### Task 8 · Prove both launch paths and integrate

**Files** · Create `docs/superpowers/validation/phase-2a3.html`. Update `docs/superpowers/validation/index.html`, `docs/product/feature-matrix.html`, this plan and `.superpowers/sdd/status.md`. Update owning UX references with verified behavior. Keep detailed test output and overlays local.

**Interfaces** · Follow [agent acceptance](../../engineering/engineering.html#agent-verification), [fixture ownership](../../../tests/fixtures/explorer/README.html), [2A.2 package evidence](../validation/phase-2a2-2.html) and the [independent review gate](../../engineering/gitworkflow.md#independent-pr-review).

- [x] Run `wails3 task bindings`, `npm run build`, `scripts/check.sh`, `go test -race ./internal/ai ./internal/investigation ./internal/desktop ./internal/kube ./internal/helmreader ./internal/explorer ./internal/sources` and `go test -tags macappstore ./internal/ai ./internal/investigation ./internal/desktop`. Expect PASS and stable bindings.
- [x] Run `wails3 task package` and `codesign --verify --deep --strict bin/kubesift.app`. Verify direct and sandbox fixture bundles with isolated metadata, synthetic `aitest` Keychain items and controlled HTTPS responses. Inspect applied entitlements. Use test-only trust in isolated builds. Never copy real keys into fixture builds.
- [ ] Exercise both packaged apps via desktop computer use. Verify depth selection and budget stops with controlled responses, changed context hints and text-only model handling. Check direct start, optional preview and cancel, Text only versus Investigate, selection and no selection, broader access refusal, Stop, citations, truncation, per-step payloads, two threads, tab switches, stale targets, narrow and expanded layouts, both themes and quit. Confirm no fixture markers in logs, saved settings or diagnostics. Remove only created fixtures and verify cleanup.
- [x] Verify both contexts and the failing Pod with the read-only commands below. If the owned explorer fixture is absent, follow `scripts/dev-clusters.sh --explorer` after its collision checks on the two existing clusters. Never recreate missing clusters or touch unrelated resources. Compare current status immediately before or after each run. Do not assume a hardcoded count or failure reason.

```sh
kubectl --context kind-dev-local-a -n shop get deployment web-frontend
kubectl --context kind-dev-local-b -n billing get deployment invoice-api
kubectl --context kind-dev-local-a -n kubesift-explorer get pod missing-image
```

- [ ] In a normal direct build using the configured OpenAI profile and compatible selected model, perform the three live checks below through the actual UI using Quick. Review each destination and permitted projection before starting. Limit live traffic to these synthetic investigations. Never use a company gateway, another provider or external data. If the profile is unavailable, preserve the gap, ask for profile setup through Settings and finish independent checks. Do not mark live acceptance passed from mocks.

| Explicit target | Input | Required observation |
| --- | --- | --- |
| A · shop · selected web-frontend Deployment | How many replicas are ready and what shows that? | Cited counts match the observed Deployment. |
| B · billing · no selection | Which Deployments are unhealthy? Include invoice-api. | Cited inventory covers invoice-api. Any incomplete coverage is explicit. |
| A · kubesift-explorer · selected missing-image Pod | Why is this Pod failing to start? | Cited observed reason agrees with the independent read. No fabricated log detail or action. |

- [ ] Inspect every sent step for isolation, whole result bounds, absence of raw text and the approved model and route. Record build, query type, evidence agreement, calls, denials and limitations in aggregate. Distinguish simulated provider support, real OpenAI behavior, actual kind coverage and unverified distribution builds. Treat missing required checks as open.
- [x] Run `python3 scripts/check-docs.py`, `python3 scripts/source-descriptions.py check` and `git diff --check` for PASS. Commit **docs: phase2a3-task8 record investigation validation**.
- [x] Dispatch one fresh reviewer with the repository code-review skill for the entire verified candidate. Resolve findings, rerun affected checks and obtain targeted follow-ups from the same reviewer covering all subsequent changes and the final head.
- [x] Follow the ready PR and squash-merge workflow into `develop` once required checks and review pass. Verify the actual merge and update the checkpoint with the PR, reviewed head, merge SHA and outstanding limitations. Stop before 2A.4. No release or main merge.
