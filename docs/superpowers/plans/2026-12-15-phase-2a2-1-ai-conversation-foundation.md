# Phase 2A.2-1 · AI Conversation Foundation Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Ask a cloud-native question from any page and safely continue a text conversation on the configured provider.

**Architecture:** The native Go service resolves the existing profile, builds bounded requests and owns the transcript and stream. Wails exposes safe views to a single app-level React controller. Reuse the current right panel, settings controller and model picker.

**Tech Stack:** Go 1.26, Wails 3.1, React 18, TypeScript, Vitest, happy-dom. Use existing dependencies.

**Spec:** [Approved Ask AI design](../specs/2026-12-15-phase-2a2-ask-ai-design.md) · [UX](../../ux/workflows.html#ask-ai) · [Security](../../security/security-model.html#ai-conversation-requests) · [Architecture](../../architecture/overview.html#ai-conversations)

## Global Constraints

- Separate implementation session using `superpowers:executing-plans`. Start from clean current `origin/develop` containing this plan. Use `feature/phase-2a2-1-ai-conversations` in the existing checkout. No worktree without explicit user approval.
- Follow [Git workflow](../../engineering/gitworkflow.md) and [engineering](../../engineering/engineering.html#source-layout). Commands run from the repository root. Use existing file headers, scoped commits and verified checkboxes. Keep detailed logs in ignored `.superpowers/sdd/`. One fresh review per completed PR.
- Use [local development](../../engineering/local-development.html) prerequisites. If needed run `npm ci`, `sh scripts/build-helm-renderer.sh` and `npm run build` before Go tests that embed assets. Use only synthetic providers, keys and data. No user accounts, production Keychain items or external clusters.
- Keep the [specialist scope](../../product/requirements.html#ai-scope) in General and cluster chats. No Kubernetes queries from chat, tools, automatic evidence, CLI imports, direct AWS, subscription auth, persistence, summarization, tuning panel or separate window.
- One active request per thread. At most six complete prior exchanges, 64 KiB serialized request, 32 KiB decoded reply. No silent deletion, retargeting, automatic retry or fallback. Session data stays out of logs, preferences, diagnostics and telemetry.

## Review Focus

- Two sources have the same context label. Refreshing one cannot move a conversation to its namesake (Task 1).
- A private key marker or saved key spans chunks. No unsafe fragment becomes copyable (Tasks 2 and 4).
- A provider closes after valid text without a success marker. The partial reply must stay out of replay (Tasks 3–4).
- A rewrite during preview or a slow credential lookup cannot send stale content to a changed route (Tasks 4–5).
- Stop, reset and late UI updates race with a new request. Only the intended generation can change (Tasks 4–6).

---

## File map and execution

Use `internal/ai/` for policy, encoding, transport and session state. Keep source coordination and Wails inside `internal/desktop/`. Use `frontend/src/ai/` for the session controller and panel. Files below are relative to each task's named directory. Implement the named tests using local fixture helpers. Each red run must fail for the specified behavior, then pass unchanged after implementation.

### Task 1 · Bind a chat to a reviewed route

**Files** · In `internal/ai/` create `chat_route.go` and `chat_route_test.go`. Update `README.md`.

**Interfaces** · Consume `Config`, `Resolve(Config, Identity) Resolution`, `IdentityGuard`, `canonical` and `modelOK`. Define `ChatTarget{General bool, Cluster Target}`, private `binding` holding `identity Identity`, `endpoint Endpoint` and `route Resolution`, and `bindChat(c Config, ids []Identity, target ChatTarget) (binding, error)`.

- [x] Write `TestChatRoute` with two same-named contexts, one disabled, one pinned. Include absent default, invalid pin, changed fingerprint, missing source, mixed General and cluster fields, and an empty target.

```go
b, err := bindChat(c, ids, ChatTarget{Cluster: ids[1].Target})
if err != nil || b.route.ProfileID != pinned.ID { t.Fatal("wrong binding") }
if _, err := bindChat(c, ids, ChatTarget{}); err == nil { t.Fatal("implicit General") }
```

- [x] Run `go test ./internal/ai -run ChatRoute` and confirm the binding contract is missing.
- [x] Implement exact initial source ID, snapshot and context matching. Only explicit General with a zero cluster uses the default. Return safe unavailable reasons for Settings. Pin source, context, native fingerprint, origin, profile ID and revision, provider and canonical endpoint including auth. Exclude global revision from identity. A refreshed snapshot with the same fingerprint can resume. An unrelated profile edit cannot invalidate a pin.
- [x] Implement `(b binding) recheck(c Config, ids []Identity) (binding, error)`. Refresh snapshot and config revision only after matching the pinned fields. Test disabled inheritance, changed default and replaced key. Keep fingerprints native.
- [x] Rerun `go test ./internal/ai -run 'ChatRoute|Routing|Identity'` for PASS.
- [x] Commit **feat: phase2a2-1-task1 bind conversations to reviewed profiles**.

### Task 2 · Build a bounded, inspectable request

**Files** · In `internal/ai/` create `chat_request.go`, `chat_safety.go`, `chat_help.md`, `chat_request_test.go` and `chat_safety_test.go`.

**Interfaces** · Consume Task 1's binding. Define `Hints{Target ChatTarget, Screen, Kind string}`, `Turn{RequestID, Question, Answer, Model, Status string}` and `buildRequest(b binding, model, question string, history []Turn, hints Hints) (prepared, error)`. Private `prepared` contains `body []byte` and `omitted int`. Task 3 adds `url string`. Expose no header map. Define `checkText(text string) error` and `(*outputGate).push(chunk string, final bool) (string, error)`.

- [x] Write `TestChatRequest` for seven exchanges numbered 1–7, interrupted turns, oversized middle exchange, UTF-8 and JSON escape expansion. Test exact limits and one byte over using each provider's final encoder. Check a unique marker per turn and the original transcript after construction.

```go
if p.omitted != 1 || len(p.body) > 64<<10 { t.Fatal("budget") }
if bytes.Contains(p.body, []byte("turn-one-only")) { t.Fatal("replayed oldest") }
if !bytes.Contains(p.body, []byte("turn-seven-only")) { t.Fatal("lost newest") }
```

- [x] Add `TestChatSafety` for synthetic bearer/API keys, PEM keys, kubeconfig auth fields and Kubernetes Secret data in draft, replay and output split at every byte. Include harmless Secret metadata, YAML examples and a safe final fragment. Assert no unsafe text or echoed match in errors.
- [x] Run `go test ./internal/ai -run 'ChatRequest|ChatSafety|ChatHelp'` and confirm RED.
- [x] Implement deterministic local checks on decoded content. Hold possible sensitive prefixes and structured fields across chunks, including Secret documents. Retain at most the reply ceiling. Fail closed on ambiguous unsafe tails. Release only verified spans. Never place rejected text in transcripts or previews.
- [x] Embed versioned Markdown with reviewed steps for provider setup, cluster navigation, Events and Logs → Previous. Match at most two passages using explicit topic keywords and allowlisted screen/kind names, exact topic first. Supply no hints on General or mismatched targets. Drop unknown fields. Add `TestChatHelp` asserting correct help and no private names, URLs, labels, paths or unrelated help in the body. Test the design's follow-up, ambiguous coding, mixed rollout, travel and injection cases against the fixed instruction. No external classifier.
- [x] Encode Claude Messages with top-level system text and `max_tokens` of 2048. Use the system role for Chat Completions. Set the validated model and `stream: true`, omit tools and sampling overrides. Match the design’s single specialist instruction across all three adapters. Apply smaller verified limits where known. Start with required content. Add eligible completed pairs newest first until six or the next pair exceeds the serialized limit. Encode chronologically. Reject oversized required content, return the omitted pair count and surface it before sending and alongside the sent request. Never truncate a draft.
- [x] Rerun Task 2 tests for PASS, including malformed input and no network or vault access during assembly.
- [x] Commit **feat: phase2a2-1-task2 bound conversation context and protect text**.

### Task 3 · Stream text over the configured HTTPS route

**Files** · In `internal/ai/` create `chat_transport.go`, `chat_stream.go`, `chat_transport_test.go` and `chat_stream_test.go`. Put URL construction in `chat_request.go` alongside encoding.

**Interfaces** · Extend Task 2’s encoder to build URLs by appending `/v1/messages` for Claude or `/v1/chat/completions` for the other two to the canonical base. Define `(s *Service) stream(ctx context.Context, b binding, p prepared, key string, emit func(string) error) error`. The caller owns cancellation and supplies the validated key. Reuse `s.transport` for controlled tests.

- [x] Write `TestChatTransport` with a recording round tripper. Assert one POST per explicit attempt, no redirects or URL rewriting, both Claude auth modes, Anthropic version header, official bases, proxy prefixes and no key outside the sole auth header. Simulate rejection, denial, unknown model, 429, 5xx, wrong media type and a sentinel in error bodies.
- [x] Write `TestChatStream` with fragmented SSE, CRLF, Unicode, comments, empty deltas, usage-only chunks, timeouts, cancellation, errors after text, malformed frames, tool/function calls and early EOF.

```go
if requests != 1 || path != "/team/v1/messages" { t.Fatal("gateway routing") }
if err == nil || strings.Contains(err.Error(), sentinel) { t.Fatal("unsafe failure") }
```

- [x] Run `go test ./internal/ai -run 'ChatTransport|ChatStream'` and confirm RED.
- [x] Implement HTTPS POST with the discovery authentication rules, no redirects, a 64 KiB header limit, 128 KiB SSE event limit and 2 MiB total decoded framing limit. Use a two-minute total request deadline and 30 seconds without incoming data, including time to first response. Cancel blocked reads, close bodies and stop timers. Test via short injected deadlines.
- [x] Decode [Claude text deltas](https://platform.claude.com/docs/en/build-with-claude/streaming) through `message_stop` and [OpenAI](https://developers.openai.com/api/reference/resources/chat/subresources/completions/methods/create) and [OpenRouter](https://openrouter.ai/docs/api/reference/streaming) text through `[DONE]`. Require successful text completion. Handle usage metadata, length cutoffs and provider errors explicitly. Reject tools, empty success, truncated streams and unexpected non-text output. Map failures to safe categories. Never probe another protocol.
- [x] Rerun `go test -race ./internal/ai -run 'ChatTransport|ChatStream'` for PASS.
- [x] Commit **feat: phase2a2-1-task3 stream text from configured providers**.

### Task 4 · Own one session thread per target

**Files** · In `internal/ai/` create `chat.go`, `chat_run.go`, `chat_test.go` and `chat_run_test.go`.

**Interfaces** · `NewChats(s *Service, guard IdentityGuard, notify func(ChatEvent)) *Chats` consumes Tasks 1–3. Define `ChatEvent{ThreadID, RequestID string, Version uint64}`, `Submission{ThreadID, Model, Question, RetryID, PreviewID string, Hints Hints, ConfirmedEndpoint *Endpoint}` and these methods on `*Chats`.

```go
Open(target ChatTarget) (ChatView, error)
View(id string) (ChatView, error)
Preview(q Submission) (Payload, error)
Send(q Submission) (ChatView, error)
Stop(id, requestID string) error
Sent(id, requestID string) (Payload, error)
Reset(id string) error
Revalidate()
Close()
```

Use `ChatView{ThreadID string, Version uint64, Target ChatTarget, Route Resolution, Model string, Turns []Turn, ActiveRequestID string, Omitted int, Status string}`. Use lower camel case JSON matching `profileID` in existing bindings. `Payload` contains review ID, sanitized body, omitted count, model and destination. Keep user drafts in the React controller. Use opaque, never reused native IDs. Use `complete`, `streaming`, `cancelled`, `failed` or `incomplete` as turn status.

- [x] Write `TestChatLifecycle` and `TestChatBudget` for concurrent A, B and General, double send, stop, reset, stale completion, blocked drafts, capacity and shutdown. Use controllable channels around the vault and transport. Assert unrelated changes preserve A while invalidation cancels only affected work.

```go
if err := chats.Stop(id, oldRequest); err != nil { t.Fatal(err) }
v, err := chats.View(id)
if err != nil || v.ActiveRequestID != newRequest { t.Fatal("stale Stop") }
```

- [x] Add `TestChatReview` for preview edits, changed hints, route replacement during key lookup, mismatched confirmation, retry after model change, viewed versus transmitted bytes and no sent record before dispatch. Reject another thread's request ID. Verify old completed pairs survive model changes and incomplete ones stay excluded.
- [x] Run `go test ./internal/ai -run 'ChatLifecycle|ChatBudget|ChatReview'` and confirm RED.
- [x] Implement a mutex-protected store with a 16 MiB aggregate content budget, at most 64 threads and 256 attempts per thread. Reserve 64 KiB per open thread for the renderer draft. Charge question, encoded sent body, model, other stored text and a full 32 KiB reply before dispatch. Release unused reservations on completion and all retained bytes on reset. Keep one short-lived preview digest per thread. Separate preview from inference. No key retrieval or provider calls on open, input or review. Reserve bounded metadata separately through the count caps. Return a clear-chat message at capacity. Make old chats reachable for confirmed clearing even if the target disappears.
- [x] Bind preview ID to exact body, revision, thread, destination and model. Rebuild on Send or Retry, requiring refreshed review if an inspected preview changed. Require exact custom endpoint and auth consent. Retry uses only the latest incomplete request's original question and model. Never trust client-provided history. After vault lookup check the exact credential against request fields and decoded output across chunks in addition to Task 2 patterns. Reject a match before dispatch or release. Never commit blocked text to the transcript.
- [x] Reserve one active slot synchronously, return its ID promptly and perform credential retrieval and transport in a cancellable worker. Use `s.saved` with current config revision and bound endpoint. Revalidate after lookup and immediately before dispatch. Preserve configuration-then-source lock order. Never wait on Keychain, HTTP or callbacks under source or chat locks. Retain actual sanitized sent bytes at dispatch and mark uncertain delivery honestly.
- [x] Apply Task 2's gate before publishing text. Coalesce version notifications at most every 50 ms per stream and send a final update. Ignore stale IDs. On overflow, Stop, invalidation or failure keep cleared partial text marked incomplete. Reset removes the thread, cancels pending work and discards its payloads. Close cancels and joins owned workers and clears state.
- [x] Rerun `go test -race ./internal/ai -run Chat` for PASS. Check timers, late cancellation, reply lengths 32768 and 32769 and bounded goroutine cleanup.
- [x] Commit **feat: phase2a2-1-task4 manage bounded conversation lifetimes**.

### Task 5 · Connect the desktop bridge and invalidation

**Files** · In `internal/desktop/` create `ai_chat.go` and `ai_chat_test.go`. Modify `ai.go`, `explorer.go` and `app.go`. Regenerate `frontend/bindings/internal/{ai,desktop}/` including indexes.

**Interfaces** · Add `OpenChat`, `ViewChat`, `PreviewChat`, `SendChat`, `StopChat`, `SentChat` and `ResetChat` to `AIService` using Task 4's corresponding argument and return types. Add internal `revalidateChats()`. Emit `ai-chat-changed` with `ChatEvent` only.

- [x] Write `TestAIChatBridge` and `TestAIChatInvalidation` with synthetic source snapshots. Assert `if event.ThreadID != id || event.Version == 0 { t.Fatal("invalid event") }`. Check JSON fields, stale assignment, unrelated profile edit, source replacement, tab closure without source loss, discovery during a stream, and shutdown.
- [x] Run `go test ./internal/desktop -run AIChat` and confirm RED.
- [x] Lazily initialize one store using `AIService.get` and `guard`. Register notification emission alongside the existing session emitter. Revalidate after successful settings writes and source add, reload, enable, disable, remove and reset once locks are released. On failed identity validation block the affected chat. Closing a tab alone leaves streams running. Shutdown calls `Close` independently of discovery cancellation.
- [x] Generate with `wails3 task bindings`. Inspect the diff for safe views only, no credential getter, callbacks or native fingerprints. Keep `frontend/src/ai/api.ts` as the existing mockable re-export.
- [x] Run `go test -race ./internal/ai ./internal/desktop` and `npm run typecheck` for PASS.
- [x] Commit **feat: phase2a2-1-task5 expose safe desktop conversation operations**.

### Task 6 · Ship the resizable conversation panel

**Files** · In `frontend/src/ai/` modify `InvestigationPanel.tsx` and its test. Create `useChat.ts`, `ChatMessage.tsx`, `ChatMessage.test.tsx` and `useChat.test.tsx`. Modify `frontend/src/App.tsx` and `frontend/src/styles.css`. Reuse `settings/AIModelPicker.tsx` and `ai/useAISettings.ts`.

**Interfaces** · `useChat(settings: AIController, target: ChatTarget, hints: Hints): ChatController` owns selection, per-ID drafts, pending counts and active view. `ChatController` is the hook's inferred return type. Pass `chat` and `settings` to `InvestigationPanel` alongside its current callbacks. `ChatMessage({turn}: {turn: Turn})` renders safe text.

- [ ] Write mounted happy-dom tests `opens without provider traffic`, `late view cannot overwrite reset`, `retry uses original model`, `changed preview requires review` and `renders inert YAML`. Mock the generated service and event listener. Replace the availability-only test, preserving its Settings assertion.

```ts
expect(api.SendChat).not.toHaveBeenCalled() // open, type, resize and navigate
expect(host.querySelector("img,script,iframe,a")).toBeNull()
expect(copy).toHaveBeenCalledWith("replicas: 2")
```

- [ ] Run `npm test -- InvestigationPanel useChat ChatMessage` and confirm RED.
- [ ] Mount once in App. On first open map `active.entry.sourceId/snapshotId/context` to `sourceID/snapshotID/context` in the workspace, otherwise start General. Fail closed on incomplete cluster identity. Preserve the selected chat across navigation. Show a deliberate target switch and a way to return to earlier targets. Pass only known screen and kind values for a matching workspace. Subscribe once, refresh by ID, coalesce pending reads and discard obsolete versions. Reconcile on reopen. Remove subscriptions on unmount.
- [ ] Keep the existing 300–560 px handle, theme, Settings focus and close behavior. Show target, assignment, profile, destination, no live access, model picker and per-turn model. Reset picker state when binding changes. Use saved-profile discovery on explicit interaction only. Remember the selected model locally per thread and never persist the override. Keep manual model choice local between turns. Handle setup, disabled and stale states and confirmed New chat reset. Prevent duplicate submits.
- [ ] Implement draft, Send, Stop, Retry, omission notice, sensitive-input warning, safe error copy and both payload views. Keep the draft editable when locally rejected. Use the local Preview operation on explicit Send or Retry to calculate omissions before dispatch. Display any omission notice and pass the review ID to Send. If an already viewed preview differs, pause for renewed review. Keep the full preview optional. Enforce the UTF-8 draft limit visibly. Preserve custom confirmation independently of discovery. Render paragraphs, lists, inline code and fenced blocks as React text nodes with explicit Copy. Keep HTML, links and images inert, including unclosed fences during streaming.
- [ ] Test hidden streams, keyboard focus, unsupported models, stale previews, pending reset, malicious HTML and a mismatched target. Run `npm test -- InvestigationPanel useChat ChatMessage AIProvidersSettings ClusterAssignments`, `npm run lint` and `npm run typecheck` for PASS.
- [ ] Commit **feat: phase2a2-1-task6 enable Ask AI text conversations**.

### Task 7 · Packaged acceptance and integration

**Files** · Create `docs/superpowers/validation/phase-2a2-1.html`. Update `docs/superpowers/validation/index.html`, `docs/product/feature-matrix.html`, this plan and `.superpowers/sdd/status.md`. Reconcile verified UX with its owning documents.

**Interfaces** · Use the [2A.1 fixture approach](../validation/phase-2a1.html) and [repository verification rules](../../engineering/engineering.html#agent-verification). Keep test overlays and detailed output in ignored local storage.

- [ ] Run `wails3 task bindings`, `npm run build`, `scripts/check.sh`, `go test -race ./internal/ai ./internal/desktop ./internal/explorer ./internal/sources` and `go test -tags macappstore ./internal/ai ./internal/desktop`. Require stable generated bindings and passing checks.
- [ ] Run `wails3 task package` and `codesign --verify --deep --strict bin/kubesift.app`. Exercise two isolated local fixture packages using `aitest`, one direct and one with `macappstore` and `build/darwin/AppStore.entitlements`. Inspect actual entitlements and signatures. Pin a disposable local HTTPS fixture only in the test build. Isolate metadata, Keychain, sources and assets. Never change system trust or production TLS.
- [ ] Use desktop computer control in both builds. Exercise Claude key and bearer, OpenAI, OpenRouter and a prefixed gateway. Compare sanitized preview and sent content with fixture captures. Check manual and discovered models, cancellation, retry, overflow, YAML copy, rejected input and incomplete replies. Confirm no provider call on launch or navigation. Verify the full specialist case list from the spec and report simulated answer coverage separately from live model quality.
- [ ] Verify pinned target behavior while browsing, closing a tab and changing the assignment. Check light and dark themes, keyboard and narrow layouts. Use only the approved disposable local contexts if workspace verification requires a connection. Inspect logs, files and diagnostics for synthetic sentinels. Quit during a stream and confirm no chats on relaunch. Clean up only created fixtures and verify removal.
- [ ] Record actual outcomes by build, provider and scenario. Separate fixture results from unrun live and distribution checks. Run `python3 scripts/check-docs.py`, `python3 scripts/source-descriptions.py check` and `git diff --check` for PASS.
- [ ] Commit **docs: phase2a2-1-task7 record packaged conversation verification**.
- [ ] Apply the [independent PR review gate](../../engineering/gitworkflow.md#independent-pr-review) once to the entire verified candidate. Resolve findings and use the same reviewer for targeted follow-up covering later changes. Refresh evidence for the final head.
- [ ] Publish the ready PR and squash-merge into `develop` after all applicable gates pass. Verify the merge SHA, record the PR, reviewed head and limitations in the checkpoint. Report genuine blockers with unchecked steps. Stop here. No 2A.2-2, release or main merge.
