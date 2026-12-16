# Phase 2A.3.1 · Sift Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task in a separate session. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Give engineers one conversation with Sift for help, read-only investigation and follow-ups, with automatic memory isolated to each thread.

**Architecture:** Keep React and Wails thin. Sift uses one Go controller to manage a turn from local preparation to the final answer. A provider adapter translates a checked conversation, and a registry dispatches approved calls to an explicitly bound source. Only the controller connects them.

**Tech Stack:** Existing Go 1.26 module, Wails 3.1.0, React 18.3.1, TypeScript 5.9.3, Vitest 4.1.12 and happy-dom. Keep the current module and lockfile pins. No new runtime dependencies.

**Spec:** [Approved design](../specs/2026-12-16-phase-2a3-1-unified-agent-design.md) · [System map](../../architecture/ai/index.html) · [Composer](../../ux/mocks/index.html#ai-unified) · [Thread memory](../../security/security-model.html#ai-memory) · [Evidence](../../security/security-model.html#ai-investigation)

## Global Constraints

- Start with `AGENTS.md`, [index](../../index.html), [checkpoint](../../../.superpowers/sdd/status.md), this plan and the approved design. Use the [Kubernetes development skill](../../../.agents/skills/kubesift-kubernetes-development/SKILL.md) and [testing references](../../engineering/kubernetes-development.html#testing). Use the existing checkout. No worktrees without the user's explicit approval. Preserve unrelated work and concurrent sessions.
- Use two sequential PRs into `develop`. **2A.3.1-1** extracts contracts behind today's UI. **2A.3.1-2** unifies the controller and composer. Each goes through its own acceptance, independent review and squash merge. Resume from verified checkboxes. No per-task reviews. No release or work on `main`.
- Keep the [current specialist scope](../../product/requirements.html#ai-scope), bundled help, thread isolation, explicit cluster identity, Keychain and credential helpers. Run no classifier, probe, automatic fallback or silent retry. No writes, real MCP clients or servers, host commands, watches, extra evidence sharing, subscriptions, summaries or persistent chat history.
- Follow the [Sift role map](../../architecture/ai/index.html#roles) and [reply labels](../../ux/workflows.html#ai-unified). Keep **Ask AI** as the entry point and panel title. **Sift** and **Sift Investigator** identify one agent in PR 2. Reserve Sift Operator, Sift Watcher and Sift Researcher for later work. No new agent processes, role selector, routing prompt, provider IDs or extra model calls.
- Keep up to six recent eligible exchanges in chronological order, isolated by session thread. Require fresh evidence for live claims and display omitted history. A different binding, access mode or scope starts a fresh context. Never replay raw evidence or old citation IDs.
- Preserve [depth limits](../specs/2026-12-15-phase-2a3-read-only-agent-design.md#investigation-depth). Quick 8 calls / 9 submissions / 2 minutes, Standard 25 / 26 / 5, Deep 60 / 61 / 10. One active turn per thread. Keep 256 turns per thread, 16 MiB per session, 64 KiB per encoded request, 32 KiB per answer, 8 KiB per projected result, 50 entries per page and smaller reader caps. Charge all sources together.
- Direct macOS is the primary acceptance target. Exercise the sandbox where feasible and identify any package-specific gap separately. App Store submission, approval and distribution signing are outside these PRs. Do not weaken entitlements, redirect protections or credential checks.
- Use synthetic transports and isolated test profiles only. No corporate gateway traffic, personal credentials, production contexts or live inference. Keep the [three deferred OpenAI checks and previous limitations](../validation/phase-2a3.html#investigation-budget) open unless the maintainer separately resumes them. Simulations cannot establish live qualification.

## Review Focus

1. A provider sends one valid call and then a broken or repeated call. No read runs and no text fragment executes (Tasks 1–3).
2. A same-name replacement or route change occurs during preview, credential lookup or an access decision. Old content never reaches the next destination (Tasks 5–6).
3. A complete reply with denied metrics, a truncated answer and a one-time grant require different replay choices. Old citations never resolve to new snapshots (Task 4).
4. A nonempty draft outlives navigation, an input-method composition or a slow readiness response. It stays in the correct thread and can be sent at most once (Tasks 6–7).
5. The last call, an oversized batch or a late result after Stop can exhaust or double-charge a run. Preserve safe partial findings and release reservations once (Tasks 3, 5 and 8).

---

## File map and execution order

All commands run from the repository root. In file lists, **AI** means `internal/ai/`, **Reads** means `internal/investigation/`, **Bridge** means `internal/desktop/` and **UI** means `frontend/src/ai/`. The Go alias `inv` refers to Reads.

| Files | Responsibility |
| --- | --- |
| Reads `tools.go`, new `schema.go`, existing `scope.go`, `reader.go`, `projection.go` | Contract, strict parsing, trusted references, bounded source results |
| AI new `provider.go`, `registry.go`, existing `agent_wire.go`, `agent_stream.go`, `chat_request.go`, `chat_stream.go`, `chat_transport.go` | Provider-neutral rounds, encoders, stream decoding and tool routing |
| AI new `memory.go`, `turn.go`, `readiness.go`, existing `chat.go`, `chat_run.go`, `agent.go`, `agent_run.go` | Replay, pinned preparation, authoritative state, decisions, execution and cleanup |
| Bridge `ai_chat.go`, `ai_agent.go`, new `ai_turn.go` and generated `frontend/bindings/internal/` | Desktop entry points and connection lifetime checks |
| UI `useChat.ts`, new `turn.ts`, `InvestigationPanel.tsx`, `InvestigationReview.tsx`, `ChatMessage.tsx`, `RunActivity.tsx`, `frontend/src/App.tsx`, `frontend/src/styles.css` | Drafts, navigation, one composer and accessible feedback |

Read the [source layout](../../engineering/engineering.html#source-layout) before adding files. Use existing source headers. Add focused tests beside their owners. Code snippets below are assertions inside the named tests using local synthetic fixture values. Build them with the existing `chatFixture`, `agentFixture`, `transport`, `settled` and mounted Vitest fixtures. First verify the intended failure. After each green task, check its boxes, stage only its named changes and this plan, inspect `git diff --cached --check` and commit. Keep detailed output under ignored `.superpowers/sdd/2026-12-16-phase-2a3-1-unified-agent/`.

Before each PR, verify the local author, repository URL, authenticated account and clean working tree per [Git workflow](../../engineering/gitworkflow.md). Fast-forward local `develop` from `origin/develop`. Start the named branch in place, or resume its verified existing branch. Prepare dependencies per [toolchain](../../engineering/toolchain.html#package-pins) and run `sh scripts/build-helm-renderer.sh`. Baseline `go test ./internal/ai ./internal/investigation ./internal/desktop` and `npm test -- src/ai` must be accounted for before editing.

## PR 2A.3.1-1 · Extract provider and tool boundaries

Branch `feature/phase-2a3-1-contracts`. Preserve both existing launch paths and existing history behavior until PR 2. No new bridge or user-facing controls in this PR.

### Task 1 · Give each read one reviewed schema

**Files** · Reads `tools.go`, new `schema.go`, `schema_test.go`. AI `agent_wire.go`, `agent_wire_test.go`.

**Interfaces** · Add `inv.Definitions() []inv.Definition` where `Definition` carries `Name, Description string` and `Schema json.RawMessage`. Keep `inv.Parse(c inv.Call) (inv.Read, error)` authoritative for cross-field rules and reference syntax.

- [x] Write `TestDefinitions` in package `investigation_test` with independent copies of the returned slice. Decode the schemas and compare their required fields with parsing behavior. Check core group `""`, valid sections, presets, required booleans, unknown properties and log line bounds.

```go
if strings.Join(names, ",") != "discover,list,inspect,logs,metrics" { t.Fatal(names) }
if additionalProperties || minLines != 1 || maxLines != 100 { t.Fatal("schema drift") }
if _, err := inv.Parse(unknownFieldCall); err == nil { t.Fatal("open input") }
```

- [x] Run `go test ./internal/investigation ./internal/ai -run 'Test(Definitions|AgentWire|AgentLastRead)' -count=1`. Expect missing definitions or a schema mismatch.
- [x] Move input constraints now assembled by `agentRequest` into Reads. Derive the five closed schemas from the same tool definitions as the parser. Keep `overview/events/relationships/helm` and `current/1h/6h/24h`. Replace inline schema assembly in AI with translation of the returned definitions. Preserve wire shape and protect callers from mutating shared definitions.
- [x] Repeat the focused command and run `go test ./internal/investigation ./internal/ai`. Expect PASS, including malformed input, dynamic resources, metadata-only Secrets and log limits.
- [x] Commit `refactor: phase2a3.1-task1 centralize reviewed read schemas`.

### Task 2 · Translate provider rounds independently of readers

**Files** · AI new `provider.go`, `provider_test.go`, existing `agent_wire.go`, `agent_stream.go`, `chat_request.go`, `chat_stream.go`, `chat_transport.go`, `agent_run.go`, `chat_run.go`, `agent_stream_test.go`, `agent_wire_test.go`, `capabilities_test.go`.

**Interfaces** · Add `adapterFor(p Provider) (providerAdapter, error)`. The interface has `encode(endpoint Endpoint, r modelRound) (prepared, error)` and `decode(src io.Reader, mode roundMode, check func(string, bool) (string, error), emit func(string) error) (modelReply, error)`. Keep the existing output gate in the native transport. Use the callback for checked output chunks. Screen complete call IDs, names, raw arguments and decoded nested strings at the transport boundary with the matching credential before any dispatch. Authentication remains in `streamWith`.

- `modelRound` holds model, system text, ordered `[]message`, checked `[]toolSpec` (name, description and closed JSON schema), `[]modelStep`, remaining calls and mode (`text`, `tools`, `final`). `modelReply` holds screened text, ordered calls, finish reason and optional usage. A `modelCall` holds `ID, Name string` and `Arguments json.RawMessage`. A step pairs each accepted call with a checked result body and the same ID. Do not pass a native snapshot, route credential or `inv.Run` to the adapter.
- Use the Claude Messages and OpenAI-compatible Chat Completions implementations, with separate OpenAI and OpenRouter bindings. Reuse the current frame reader, output gate, limits and HTTP transport.

- [x] Write `TestProviderRound` across three profiles, both Claude auth methods and custom HTTPS endpoints. Reuse `agentPair` and `claudeCall`. Test direct answers, byte-split arguments, correlation, refusal, invalid ordering, usage when supplied, truncated streams, rejected controls and synthetic secrets split across chunks.

```go
if len(reply.Calls) != wantCalls || reply.Calls[0].ID != "first" { t.Fatal("lost call order") }
if bytes.Contains(body, []byte("local-only")) || !json.Valid(body) { t.Fatal("unsafe encoding") }
if !errors.Is(err, incompleteAgent) || len(partial.Calls) != 0 { t.Fatal("partial dispatch") }
```

- [x] Run `go test ./internal/ai -run 'Test(ProviderRound|AgentStream|AgentWire|AgentLastRead|ChatStream|RejectedToolControls|ModelCapabilities)' -count=1`. Expect the missing adapter or new assertion to fail.
- [x] Implement the adapter contract. Keep plain text streaming through the output gate. Hold tool-round prose until completion. Preserve single-read controls for the official OpenAI route and final-answer controls per protocol. Treat missing usage as unknown. Translate safe failures without including raw provider bodies.
- [x] Adapt existing builders and workers to use these codecs. Keep argument validation and projection at the caller boundary during migration. Keep the unknown-tool regression at that boundary when moving semantic checks out of stream decoding. Charge no calls or new submissions for translation.
- [x] Rerun the focused command and `go test ./internal/ai -count=1`. Expect PASS for both ordinary chat and investigation.
- [x] Commit `refactor: phase2a3.1-task2 isolate provider request and response formats`.

### Task 3 · Bind the tool registry and exercise a second source

**Files** · AI new `registry.go`, `registry_test.go`, existing `agent.go`, `agent_run.go`, `agent_wire.go`, `agent_stream.go`, `agent_run_test.go`, `agent_stream_test.go`, `README.md`. Reads `README.md`. Keep Bridge `agentAccess` as the native implementation.

**Interfaces** · `readSource` supplies `Read(context.Context, *inv.Run, inv.Read) (inv.Snapshot, error)`. Add `nativeRegistry(access AgentAccess) *toolRegistry`, `(*toolRegistry).definitions() []inv.Definition`, `(*toolRegistry).validate(calls []modelCall, remaining int) ([]inv.Read, error)` and `(*toolRegistry).execute(ctx context.Context, run *inv.Run, read inv.Read) (inv.Snapshot, error)`. `modelCall` is the provider-neutral call from Task 2. Each registry entry binds one definition to a local source ID and reader. Keep seen IDs per run.

- [x] Write `TestRegistryBatch` and `TestRegistrySource` using the same discovery/inspection conversation with the native fixture and a test-only alternate source. Test mixed-validity batches, a reused ID on a later round, unknown names, invalid references, source failure, malformed or oversize results, cancellation and attempted source substitution.

```go
if _, err := registry.validate(mixed, 8); err == nil || reads.Load() != 0 { t.Fatal("partial batch") }
if sourceID != "fixture" || nativeCalls != 0 { t.Fatal("route switched") }
if bytes.Contains(projected, []byte("local-only")) || len(projected) > 8192 { t.Fatal("projection") }
```

- [x] Run `go test ./internal/ai -run 'TestRegistry' -count=1`. Expect the missing registry to fail.
- [x] Bind once per worker. Map definitions to `[]toolSpec` before encoding. Keep `inv` out of the provider interface. Validate the entire batch before dispatch, convert each proposed call to `inv.Call` and call `inv.Parse` once. Enforce ID uniqueness and the remaining allowance. Separate a budget overshoot from malformed input. Remove duplicate semantic parsing in decoding and subsequent encoding.
- [x] Keep `Run.Check` and `Run.Decide` in the serial execution path. Resolve references and one-use grants before calling the bound reader. Accept only the reviewed shape for that capability. Reject extra fields from the alternate fixture before projection. Issue local evidence IDs for this run and preserve source attribution, capture time, gaps and size checks. Ignore external evidence IDs. Keep the 16 KiB local excerpt and 4 KiB target ceilings. Run `inv.Project` and content checks once per result, then reuse the checked bytes with the correct call ID. Preserve validation of each final request. Never accept a source-supplied command, destination or approval.
- [x] Verify a denial costs one call without repeating the prompt. After seven Quick reads, skip a batch of two and allow only the bounded final summary. Run `go test -race ./internal/ai ./internal/investigation ./internal/desktop -count=1` for PASS. Update package descriptions and commit `refactor: phase2a3.1-task3 bind a checked read source per tool`.
- [ ] Complete the **PR 1** checklist in the [integration gate](#integration-gate) and verify its merge before starting Task 4.

## PR 2A.3.1-2 · Unify turns, memory and recovery

Branch `feature/phase-2a3-1-conversation` from updated `develop` containing the first squash merge. Repeat baseline checks. Keep the released bridge usable until the renderer cutover.

### Task 4 · Select automatic context on the Mac

**Files** · AI new `memory.go`, `memory_test.go`, existing `chat.go`, `chat_request.go`, `chat_request_test.go`, `agent_wire.go`, `chat_history_test.go`.

**Interfaces** · Store private per-turn metadata in `thread` keyed by request ID. Add `memoryKeyFor(b binding, model string, scope *inv.Scope, routes string) memoryKey`, `(*thread).replay(key memoryKey, reset bool) replayWindow` and `fitRound(a providerAdapter, ep Endpoint, round modelRound, window replayWindow) (prepared, replayWindow, error)`. A `replayWindow` holds `Pairs [][2]message` in chronological order, `Omitted int` and `Reason string`. A nil scope marks no reads. Use the effective identity and assignment, profile revision, destination, auth, model, read mode, connection generation, project, scope, selection UID and pinned source routes. Exclude unrelated global revisions, depth and cosmetic view changes.

- [ ] Write `TestThreadMemory`, `TestMemoryBarriers` and `TestFitRound`. Interleave A1, A2, B and General. Exercise seven eligible exchanges, incomplete replies, complete replies with missing metrics, user exclusions, a one-use grant and a binding change followed by a switch back. Check actual JSON for both wire formats.

```go
if len(window.Pairs) != 6 || window.Omitted != 1 { t.Fatal("history window") }
if !strings.Contains(body, "OOMKilled") || strings.Contains(body, "[E1]") { t.Fatal("stale citation") }
if strings.Contains(body, "thread-A2") || strings.Contains(body, "one-time-result") { t.Fatal("leak") }
if len(p.body) > 65536 || len(next.Pairs) > len(window.Pairs) { t.Fatal("history grew") }
```

- [ ] Run `go test ./internal/ai -run 'Test(ThreadMemory|MemoryBarriers|FitRound)' -count=1` and observe the missing API or replay failure.
- [ ] Derive replay from retained checked text. Store only local metadata and references to existing turns. At native acceptance commit a changed binding or explicit reset as a new segment, even if no answer arrives. Preview, browsing and cancelled preparation leave memory intact. Skip failed, cancelled or truncated replies. A completed answer with incomplete coverage carries a warning. Exclude any turn using a one-time grant or separately consented content and stop traversal there.
- [ ] Label prior answers historical. Strip old evidence markers from replay only. Recheck both sides for sensitive content and never serialize snapshots, handles, tool messages, permission decisions or private metadata as history. Drop oldest whole pairs until the actual encoded round fits. Do not restore dropped pairs mid-turn. History contains no current question. Append it once and keep accepted tool calls and checked results paired. Recheck the exact outbound bytes including nested strings. Required content that cannot fit stops the request. Account for retained metadata within the session cap and clear it on delete or quit.
- [ ] Rerun the focused command plus `go test ./internal/ai -run 'Test(ChatRequest|ChatHistory|ChatSafety)' -count=1`. Expect PASS including a credential-shaped older answer blocking submission. Commit `feat: phase2a3.1-task4 isolate automatic replay by thread and binding`.

### Task 5 · Prepare and run one native turn

**Files** · AI new `turn.go`, `turn_test.go`, existing `chat.go`, `chat_run.go`, `agent.go`, `agent_run.go`, `agent_wire.go`, `chat_request.go`, `chat_help.md`, `depth.go`, `capabilities.go`, `agent_test.go`, `agent_run_test.go`, `chat_run_test.go`, `chat_request_test.go`.

**Interfaces** · Add `(*Chats).PrepareTurn(q TurnInput) (TurnReview, error)` and `(*Chats).StartTurn(q TurnInput, reviewID string, confirmGateway bool) (TurnStart, error)`. Use the same internal `prepareTurn` validation for both. Define these JSON contracts with JSON field names following the current bindings (`threadID`, `retryID`, `allowReads`, `id`).

| Type | Required fields |
| --- | --- |
| `TurnInput` | `ThreadID, Model, Question, RetryID, Depth string`, `Version uint64`, `Workspace ChatTarget`, `PinnedConnection *model.ConnectionRef`, `AllowReads, ExcludeEarlier bool`, `Scope, DraftScope *inv.Scope`, `Hints Hints`, `Context ContextHints`. No replay strings, tool routes, endpoints or approval tokens supplied as history. |
| `TurnState` | `Code, Message string`, `Actions []string`, `Capabilities Capabilities`, `Included, Omitted int`, `OmissionReason string`. Code `ready` is the only dispatchable state. Refuse empty drafts without a network call. |
| `TurnReview` | `State TurnState`, `ID string`, `Payload Payload`, `Endpoint Endpoint`, `Sharing string`, `NeedsGateway bool`. Blocked preparations have no usable ID or body. |
| `TurnStart` | `State TurnState`, `View ChatView`. Rejections preserve the draft. Successful starts expose the active request ID. |

- [ ] Write `TestTurnPrepare`, `TestTurnDispatch`, `TestTurnLifetime` and `TestTurnReadStarted`. For these flag assertions, use live `RunView` fixtures. Cover the first dispatch, a declined first call with no other reads and a failed reader. Ensure preparation and identity verification never set the read flag. Instrument provider submissions, selected UID checks, reader calls and terminal events with existing fakes. Cover General, reads off, live direct answer, clarification and a multi-step turn. Test changed input, preview expiry, exact gateway consent, simultaneous starts, a blocked key lookup and loss of source or selected UID before first transfer.

```go
if review.ID == "" || checks.Load() != 0 || submissions.Load() != 0 { t.Fatal("preview side effect") }
if accepted != 1 || submissions.Load() != 1 || reads.Load() != 0 { t.Fatal("direct answer") }
if !bytes.Equal(firstBody, []byte(review.Payload.Body)) { t.Fatal("preview drift") }
if staleSubmissions != 0 || pending != nil || reserved != 0 { t.Fatal("stale run") }
if direct.ReadStarted || waiting.ReadStarted || declined.ReadStarted { t.Fatal("investigation announced too early") }
if !dispatched.ReadStarted || !failedRead.ReadStarted { t.Fatal("lost tool activity") }
```

- [ ] Run `go test ./internal/ai -run 'TestTurn(Prepare|Dispatch|Lifetime|ReadStarted)' -count=1`. Expect missing turn operations.
- [ ] Resolve the pinned thread through `withRoutes` and `binding.recheck`. Reuse `depthLimits`, `capabilityCache`, the Task 3 registry and Task 4 replay. Pin applicable history source revision and resolved time window. A missing optional history source is a gap for history reads. A changed pinned source is stale. Include specialist guidance and bundled help in both modes. Remove obsolete “use Investigate” guidance and update its test. No model-selected cluster or duplicate question.
- [ ] Prepare without network or Keychain access. Bind the five-minute, single-use ID to the thread version, exact bytes and destination, access mode, scope, hints, depth, route set, replay selection and reset flag. Freeze relative times through Start. Reject tampering, changed inputs, expiry or a second start. Keep gateway confirmation in Go per thread, profile revision, provider, auth, URL and mode. Require confirmation of that exact review before first use. Never borrow text consent for live access.
- [ ] Atomically reserve the turn under existing lock order. Preserve bounded text cost and Quick/Standard/Deep reservations of 3/6/12 MiB. Fetch the credential and perform I/O outside locks. Revalidate on return. For live turns verify the pinned project and selected UID before any provider submission, even on a direct answer. Identity checks share the deadline and consume no tool calls. No cluster I/O for General or reads off.
- [ ] Use one controller with one cancellation and terminal path. Keep screened incremental text for no-tools requests, hold tool-capable prose until a complete round, and reject unsolicited calls in text/final rounds. Recheck bindings around decisions and dispatch. Run serially, charge batch calls and submissions, and feed only checked results to the next round. Maintain original sent steps, activity, coverage and run-local citations. Distinguish no live evidence from missing citations after reads.
- [ ] In AI `agent.go` add `ReadStarted bool` to `RunView` with tag `json:"readStarted,omitempty"`. Treat an absent flag as false. In `agent_run.go` set it once under the existing request/version guard when dispatching the first authorized model-requested read. Keep it true through completion, Stop and failure. A capability check, selection check, preview, waiting decision, declined or skipped batch alone leaves it false. Keep this flag local to the native view and desktop bindings. Never include it in replay, tool arguments or provider payloads. Regenerate bindings with the Task 6 bridge.
- [ ] Cancel and release exactly once on Stop, timeout, identity loss, deletion or quit. Filter late events by thread, request and version. Keep safe partial output visible. Retry only the latest incomplete turn using native original question, model and matching scope after fresh preparation. Editing creates a new turn. Temporarily make old send methods thin delegates with their original access mode until Task 7. Keep one authority for validation.
- [ ] Rerun the focused command and `go test -race ./internal/ai -count=1`. Confirm old lifecycle, review, history revision, depth, approvals, usage and isolation suites remain green. Commit `feat: phase2a3.1-task5 run chat and investigations through one controller`.

### Task 6 · Return actionable readiness and expose the new bridge

**Files** · AI `readiness.go`, `readiness_test.go` (new), `turn.go`, `chat.go`, `chat_route.go`, `chat_run.go`, `chat_transport.go`. Bridge new `ai_turn.go`, `ai_turn_test.go`, existing `ai_chat.go`, `ai_agent.go` and their tests. Regenerate `frontend/bindings/internal/ai/{models,index}.ts` and `frontend/bindings/internal/desktop/aiservice.ts` plus any generator-owned dependent changes.

**Interfaces** · Add `(*Chats).CheckTurn(q TurnInput) (TurnState, error)`. Expose `CheckTurn`, `PrepareTurn` and `StartTurn` with identical signatures on `*AIService` using AI package types. Use `PinnedConnection` and `DraftScope` only as local hints. Never trust a caller-supplied access flag for General. Reads-off inputs may carry only approved generic hints. Reject live-only scope fields on these paths. Add `(*AIService).CheckChatTarget(target ai.ChatTarget) (ai.TurnState, error)` for discovery of setup issues before a thread exists. Keep `OpenChat`, `NewChat`, `ViewChat`, History, Stop, evidence and decision methods. Return safe typed failures for expected conditions. A transport error must not expose an upstream body.

- [ ] Write `TestReadinessMatrix` and `TestTurnBridge`. Exercise General, disconnected text, stale assignment, disabled context, two sources with the same label, restricted connections, no scope, unavailable project, model overrides and capability changes. Check readiness, preparation and start agree for the same input.

```go
if state.Code != "otherWorkspace" || !slices.Contains(state.Actions, "returnToChat") { t.Fatal(state.Code) }
if off.Code != "ready" || live.Code != "disconnected" { t.Fatal("access mode") }
if providerCalls != 0 || clusterReads != 0 || keyLookups != 0 { t.Fatal("readiness performed I/O") }
```

- [ ] Run `go test ./internal/ai ./internal/desktop -run 'Test(ReadinessMatrix|TurnBridge)' -count=1`. Expect missing readiness operations.
- [ ] Use native source identity plus Bridge `GetConnection` and lifetime matching for any supplied reference. Treat workspace hints as display inputs only. A live draft must match its original scope or be explicitly rebound. A fresh Send after a recovery choice is mandatory. Preview and readiness use local state only. Missing keys discovered at dispatch get their own typed error. Keep asynchronous failures on the versioned `ChatView` as `Failure *TurnState`, cleared on a fresh start. Recheck against authoritative sources at dispatch regardless of what the UI showed.
- [ ] Reuse this mapping for preparation and start. Reserve bridge errors for unexpected failures. Map unrecognized transport failures to a sanitized retryable problem, never generic provider setup advice.

| Native code | Recovery |
| --- | --- |
| `disabled`, `missingProfile`, `missingCredential`, `missingModel` | Cluster Manage, provider settings or model picker as appropriate |
| `otherWorkspace`, `disconnected`, `draftScopeChanged` | `returnToChat` or `newHere`, reconnect, or review original versus visible scope |
| `staleRoute`, `staleSelection`, `missingScope` | Fresh eligible chat, reselect or choose an explicit scope |
| `noTools`, `noStream`, `unsupportedOption` | Compatible model, turn reads off if text works, or explain the rejected option |
| `busy`, `reviewChanged`, `unsafe`, `capacity` | Wait or Stop, preview again, edit privately or manage chat history |
| `timeout`, `rateLimit`, `refused`, `invalidCall`, `interrupted` | Preserve the last safe state and offer the appropriate retry or rephrase action |

- [ ] Run `npm run bindings` and repeat the focused tests plus `go test ./internal/desktop ./internal/ai` and `npm run typecheck` for PASS. Check regeneration is stable, preserving the old entry points through this task. Commit `feat: phase2a3.1-task6 expose native readiness and turn operations`.

### Task 7 · Cut over both layouts to one Send action

**Files** · AI `chat.go`, `agent.go` and test helpers. UI new `turn.ts`, `turn.test.ts`, existing `useChat.ts`, `useChat.test.tsx`, `InvestigationPanel.tsx`, `InvestigationPanel.test.tsx`, `Investigation.test.tsx`, `InvestigationReview.tsx`, `ChatMessage.tsx`, `ChatMessage.test.tsx`, `RunActivity.tsx`, `ChatHistory.test.tsx`, `ChatWorkspace.test.tsx`. `frontend/src/App.tsx`, `frontend/src/styles.css`. Bridge `ai_chat.go`, `ai_agent.go`, `ai_chat_test.go`, `ai_agent_test.go` and generated bindings from Task 6.

**Interfaces** · Use the generated types through the existing UI `api.ts` re-export. In `turn.ts` add `sameScope(a: Scope | null, b: Scope | null): boolean` and `turnKey(q: TurnInput): string` for local comparisons only. In `useChat` expose `submit(action: "send" | "preview" | "retry", retryID?: string): Promise<void>`, `confirmTurn(reviewID: string): Promise<void>`, `setReads(enabled: boolean): void`, `excludeEarlier(exclude: boolean): void` and the current `TurnState`. Keep the same controller mounted across layouts. In `ChatMessage.tsx` use `replyLabel(turn: Turn): "Sift" | "Sift Investigator"` based solely on `turn.run?.readStarted === true`.

- [ ] Update the mounted fixture API for Tasks 5–6. Add Vitest cases “Enter and Send share one start”, “blocked Enter explains and keeps the draft”, “late readiness cannot enable another chat”, “draft survives namespace change” and “new workspace starts empty”. Cover key repeat, IME composition, Shift+Enter, double click, pending preview, explicit retry and restore after hiding.

```ts
expect(api.StartTurn).toHaveBeenCalledTimes(1)
expect(api.StartTurn.mock.calls[0][0].threadID).toBe(threadA)
expect(panel.querySelector("textarea")?.value).toBe("How do I fix it?")
expect(panel.textContent).toContain("Return to")
expect(api.StartTurn).not.toHaveBeenCalled()
```

Use the first two assertions after a valid send and the last three in the blocked case. Use the mounted panel element and clear mocks between cases.

- [ ] Add “Sift labels reflect actual reads” in `ChatMessage.test.tsx`. Mount a direct, waiting, declined, dispatched and failed-read turn and assert the visible author separately from the model. A model reply containing “Sift Operator” cannot set the author. A fresh direct follow-up in the same thread returns to Sift.

```ts
expect(directAuthor.textContent).toBe("Sift")
expect(waitingAuthor.textContent).toBe("Sift")
expect(declinedAuthor.textContent).toBe("Sift")
expect(dispatchedAuthor.textContent).toBe("Sift Investigator")
expect(failedReadAuthor.textContent).toBe("Sift Investigator")
expect(modelLabel.textContent).toBe(turn.model)
```

- [ ] Run `npm test -- src/ai/turn.test.ts src/ai/Investigation src/ai/useChat src/ai/ChatMessage` and confirm failures show the old dispatch or missing recovery path.
- [ ] Build the immutable input from the pinned thread, draft, current scope and workspace. Hold reads, reset choice and draft origin per thread. Match the exact pinned tab by source and context, then validate its connection natively. Ignore old readiness, review and start responses after edits or switches. Check readiness when relevant state changes, coalescing draft changes without opening a preview. Never store or log a key containing question text.
- [ ] Replace both send paths and prefix-based error guessing. A ready Send immediately prepares then starts unless preview, gateway confirmation or recovery intervenes. Guard submission synchronously before awaiting. Validate a matching input/version again at confirmation. Cancel retains the draft. Clear an accepted draft only for its matching request and preserve failed preflight text. Show failures once. Reset depth to Quick after dispatch. In `InvestigationReview.tsx`, treat scope as nullable, display `state.capabilities`, and use `needsGateway` from the native review. A text preview never displays a cluster approval or investigation budget.
- [ ] Implement the [approved composer](../../ux/workflows.html#ai-unified). Preserve focus, History, expansion, growth, byte warning, visible destination, scope, sharing notice, model, preview, depth, hints and Stop. Show included and omitted exchanges with the reason and **Exclude earlier messages**. Put **Allow cluster reads** in Chat settings, default on for eligible cluster chats and off for General. Disable access without changing provider. Preserve one explicit Entire cluster control.
- [ ] Render one accessible author label above each assistant reply in `ChatMessage.tsx`, with the original `turn.model` beside it. Reuse the current model typography and allow wrapping. Avoid a duplicate author in `RunActivity.tsx`. Keep status, evidence and failure indicators independent of the label. Do not derive the name from provider text, activity strings, the active tab or the current model picker.
- [ ] In App reuse tab focus and existing cluster/assignment/settings actions. Empty composers follow the visible selection only within the same cluster. Scope changes clear Entire cluster and invalidate preview. A nonempty draft requires choosing the old selection or adopting the new one. Returning to A restores A’s draft. Starting here uses NewChat on B with no inherited draft or evidence. Neither action submits. Keep active work pinned while browsing.
- [ ] Remove bridge methods `PreviewChat`, `SendChat`, `ReviewInvestigation`, `StartInvestigation` and update their callers and tests. Keep existing evidence and payload inspection. Remove obsolete execution branches in AI `chat.go` and `agent.go`. Move any remaining compatibility helpers required only by old Go fixtures into AI `legacy_test.go` and update affected fixture callers in the same commit. Migrate tests that exercise policy to the new entry points. Regenerate bindings. Check `git grep -nE 'api\.(PreviewChat|SendChat|ReviewInvestigation|StartInvestigation)\(' -- frontend/src` returns no matches.
- [ ] Run `npm run bindings`, `npm test -- src/ai`, `npm run lint`, `npm run typecheck` and `go test ./internal/ai ./internal/desktop`. Expect PASS. Commit `feat: phase2a3.1-task7 unify Ask AI submission and recovery`.

### Task 8 · Prove the conversation across providers and sources

**Files** · AI new `conversation_test.go`, existing `adaptive_test.go`, `depth_test.go`, `README.md`. UI `Investigation.test.tsx`, `ChatWorkspace.test.tsx`, `ChatHistory.test.tsx`, `ChatMessage.test.tsx` and `RunActivity.tsx` for presentation corrections. Keep transport captures synthetic and in memory.

**Interfaces** · Exercise `CheckTurn → PrepareTurn → StartTurn`, current `DecideRead`, `Stop`, `SentStep`, `Evidence`, the text sent-payload path and thread lifecycle. Reuse the existing adaptive reader fixture to change the evidence between questions.

- [ ] Write `TestUnifiedConversation` and `TestTurnBudgetAndStop`. Run the [restart conversation](../specs/2026-12-16-phase-2a3-1-unified-agent-design.md#what-changes-for-the-engineer) through Claude, OpenAI, OpenRouter and a compatible gateway with native and simulated routes. Change the current sample before the follow-up. Add “shows no live evidence for a direct answer” and “late E1 opens only the original snapshot” in the mounted UI.

```go
if strings.Count(followUp, "How do I fix it?") != 1 || !strings.Contains(followUp, "OOMKilled") { t.Fatal("lost context") }
if strings.Contains(followUp, "snapshot-only") || strings.Contains(followUp, "[E1]") { t.Fatal("history leaked") }
if reads != 7 || !summaryOnly || !partial { t.Fatal("oversized final batch") }
if activeID != "" || pending != nil || finalCharge != retainedBytes { t.Fatal("late completion") }
```

- [ ] Run `go test ./internal/ai -run 'Test(UnifiedConversation|TurnBudgetAndStop)' -count=1` and `npm test -- src/ai/Investigation src/ai/ChatWorkspace`. Confirm the new cases exercise the intended paths. For any failure, reproduce it before correcting its owning implementation.
- [ ] Inspect first and subsequent request bodies. Confirm direct answer or clarification uses one submission and zero model reads, same-thread follow-ups retain useful history, fresh reads cite only new snapshots and no tool result reaches another chat. Include forged IDs, an excluded grant, a changed endpoint, safe gateway retry and secret-shaped output across chunk boundaries.
- [ ] Exercise all depths at and beyond the limits with a controlled clock. Stop during stream, reader I/O and approval. Verify no work resumes after deletion, out-of-order events, invalidated connection or quit. Test 64 KiB overflow as results accumulate, missing history and an unsupported tool model with explicit reads-off recovery. Preserve gaps on completed answers. Reserve the “No live evidence used” label for answers without live evidence.
- [ ] Rerun both focused commands and `go test -race ./internal/ai ./internal/investigation ./internal/desktop -count=1` for PASS. Update AI package documentation to point to the [architecture pages](../../architecture/ai/index.html). Commit `test: phase2a3.1-task8 verify unified conversations and isolation`.
- [ ] Complete the PR 2 integration gate below.

## Integration gate

Run the following gate on each complete PR candidate. Check each item only after recording its result. Keep PR 1 evidence intact in PR 2.

### PR 1 · Contracts

- [x] Full automated checks and stable bindings.
- [x] Direct package smoke, controlled journeys and sandbox compatibility result or gap.
- [ ] Whole-PR review and targeted follow-ups.
- [ ] Ready PR, verified squash merge and checkpoint.

### PR 2 · Conversation

- [ ] Full automated checks and stable bindings.
- [ ] Direct package acceptance, full journey matrix and sandbox compatibility result or gap.
- [ ] Whole-PR review and targeted follow-ups.
- [ ] Ready PR, verified squash merge and checkpoint.

**Files** · Create `docs/superpowers/validation/phase-2a3-1.html` in PR 1 and extend it in PR 2. Update `docs/superpowers/validation/index.html`, `docs/product/feature-matrix.html`, this plan and `.superpowers/sdd/status.md`. Sync verified behavior with `docs/ux/workflows.html`, `docs/ux/mocks/index.html` and the affected architecture pages. No progress log in the roadmap.

### Automated and desktop acceptance

Run the following on each branch. Expect successful exits, no formatting errors and no unplanned changes after a second binding generation. When bindings change intentionally, compare the second output with the first before committing it.

```sh
npm run bindings
npm run build
sh scripts/check.sh
go test -race ./internal/ai ./internal/investigation ./internal/desktop ./internal/kube ./internal/helmreader ./internal/explorer ./internal/sources
go test -tags macappstore ./internal/ai ./internal/investigation ./internal/desktop
wails3 task package
codesign --verify --deep --strict bin/kubesift.app
```

Use the [packaged verification policy](../../engineering/engineering.html#agent-verification). Protect any running user app and local settings. Use an isolated, ad-hoc signed test copy with synthetic `aitest` Keychain namespace, disposable local metadata and controlled loopback HTTPS responses as in [2A.3](../validation/phase-2a3.html). Keep test trust in that build only. If present, inspect the prior ignored ledger’s `qa.sh`, `overlay.py` and `server.py` as examples. Do not depend on them in a fresh clone. Validate the equivalent sandbox copy with the `macappstore` build tag and existing `build/darwin/AppStore.entitlements` when possible. No upload or submission. Report sandbox-only constraints separately. A regression in shared behavior still requires a fix.

- **PR 1** · Smoke-test the existing General and cluster flows, gateway confirmation, one direct answer, a multi-read investigation, each sent step, a declined read, Stop and a second isolated chat. Preserve the old UI and its explicit text-only choice.
- **PR 2** · In narrow sidebar and expanded view, light and dark, test Enter versus click, preview/cancel, reads off, one gateway confirmation per binding and mode, disabled AI, unsupported model, wrong tab, same-name replacement, retained draft and explicit recovery. Run the four-question example. Check **Sift → Sift Investigator** at first dispatch, a direct follow-up labeled **Sift**, and preserved labels and original model on History restore. Confirm the identity change uses no additional provider submission and inserts no label into checked messages. Inspect every sent step, verify truncation and coverage warnings, Stop, Retry, History, scope changes, deletion and an empty session on relaunch. Confirm no synthetic private markers in settings or diagnostics.
- **Both** · Check only the [approved local fixtures](../../engineering/local-development.html#explorer-fixtures). Compare a selected Deployment on A, unselected inventory on B and the failing Pod on A against independent reads taken close to the test. Follow the documented fixture ownership and collision checks if needed. Never create another cluster. Do not assume any count or failure reason. If a required fixture is unavailable, record the exact gap and continue independent verification.

```sh
kubectl --context kind-dev-local-a -n shop get deployment web-frontend
kubectl --context kind-dev-local-b -n billing get deployment invoice-api
kubectl --context kind-dev-local-a -n kubesift-explorer get pod missing-image
```

Clean up only the test session’s listeners, temporary identities, trust files and artifacts. Verify no synthetic credentials remain. Record tested SHA, build, contexts, adapter and source coverage, budget and privacy findings, limitations and cleanup. Distinguish real kind reads, simulated model results and deferred live checks. Do not copy raw payloads or keys into evidence.

### Review and merge each PR

1. Update the applicable gate checkboxes and evidence. Run `python3 scripts/check-docs.py --self-test`, `python3 scripts/check-docs.py`, `python3 scripts/source-descriptions.py check` and `git diff --check origin/develop`. Expect PASS. Commit verified documentation by path. Confirm a clean candidate and record base, merge-base and head SHAs.
2. Apply the [independent PR review gate](../../engineering/gitworkflow.md#independent-pr-review) once for the complete candidate using a fresh reviewer with the [repository review skill](../../../.agents/skills/kubesift-code-review/SKILL.md). Supply the approved design, plan, exact SHAs and validation evidence. Resolve all blocking findings, rerun affected checks and use the same reviewer for targeted follow-ups through the final candidate. Keep aggregate findings in the validation report. Report any genuine remaining blocker.
3. After applicable gates pass, push the exact branch, open a ready PR into `develop` with the repository template and actual evidence, then squash-merge under the [Git workflow](../../engineering/gitworkflow.md). Verify the merged PR, reviewed head, merge SHA and resulting tree. Fast-forward local `develop` without disturbing other work. Update the verified merge checkboxes and checkpoint by path, validate and push the documentation. Clean up only the merged task branch under repository rules.
4. After PR 1 continue directly with Task 4. After PR 2 stop. Report both URLs, verified checks, remaining gaps and the final integration SHA. No 2A.4 work, release, signing submission or merge to `main`.
