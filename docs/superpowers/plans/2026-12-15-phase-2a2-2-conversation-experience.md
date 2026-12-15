# Phase 2A.2-2 · Conversation Experience Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Manage independent session chats and expand the current conversation without disrupting the workspace.

**Architecture:** Extend the native in-memory store from one thread per target to multiple opaque thread IDs. Preserve the first PR’s request path and keep drafts, scroll and selection in one mounted React controller across both layouts.

**Tech Stack:** Go 1.26, Wails 3.1, React 18, TypeScript, Vitest, happy-dom. Use existing dependencies.

**Spec:** [Approved Ask AI design](../specs/2026-12-15-phase-2a2-ask-ai-design.md) · [UX](../../ux/workflows.html#ask-ai) · [Security](../../security/security-model.html#ai-conversation-requests) · [Architecture](../../architecture/overview.html#ai-conversations)

## Global Constraints

- Separate implementation session using `superpowers:executing-plans`. Start from clean current `origin/develop` containing the verified squash merge of [2A.2-1](2026-12-15-phase-2a2-1-ai-conversation-foundation.md). Confirm the first report, tests and actual interfaces before adapting the paths below. Use `feature/phase-2a2-2-conversation-experience` in the existing checkout. No worktree without explicit user approval.
- Follow [Git workflow](../../engineering/gitworkflow.md) and [engineering](../../engineering/engineering.html#source-layout). Commands run from the repository root. Use existing file headers, scoped commits and verified checkboxes. Keep detailed logs in ignored `.superpowers/sdd/`. One fresh review per completed PR.
- Use [local development](../../engineering/local-development.html) prerequisites. If needed run `npm ci`, `sh scripts/build-helm-renderer.sh` and `npm run build` before Go tests that embed assets. Use only synthetic providers, keys and data. No user accounts, production Keychain items or external clusters.
- Keep the [specialist scope](../../product/requirements.html#ai-scope) in General and cluster chats. No Kubernetes queries from chat, tools, automatic evidence, CLI imports, direct AWS, subscription auth, persistence, summarization, tuning panel or separate window.
- One active request per thread. At most six complete prior exchanges, 64 KiB serialized request, 32 KiB decoded reply. No silent deletion, retargeting, automatic retry or fallback. Session data stays out of logs, preferences, diagnostics and telemetry.

## Review Focus

- A replaced source uses the same context name. Search and opening a chat must respect its original identity (Task 1).
- A deleted chat gets a late event or read result. Neither the chat nor its draft may reappear (Tasks 1–2).
- A rapid switch during typing or model discovery must preserve each draft and choice independently (Task 2).
- A nested dialog consumes Escape before the expanded workspace. Restore must not interrupt a pending reply or reset the dock (Task 3).
- Settings opened from the panel, menu or cluster card must reach the correct controls without triggering a provider request or cluster connection (Task 4).

---

## File map and execution

Build on the merged first plan. Extend `internal/ai/` and `internal/desktop/` for local history operations, `frontend/src/ai/` for session presentation, and `frontend/src/App.tsx` for layout and Settings. Retain the existing transport, safety checks, payload inspection, retry rules and model picker. The 16 MiB content budget, 64-thread session limit and 256-attempt limit per thread still apply. Preserve capacity for every open draft. Never evict an older thread to make space.

### Task 1 · Manage threads within a single target

**Files** · Create `internal/ai/chat_history.go` and `internal/ai/chat_history_test.go`. Modify `internal/ai/chat.go`, `internal/ai/chat_test.go` and `internal/desktop/{ai_chat.go,ai_chat_test.go}`. Regenerate `frontend/bindings/internal/{ai,desktop}/`.

**Interfaces** · Use `Chats` and `ChatView` from Task 4 of the first plan. Add `ThreadSummary{ThreadID, Title, Status, Model string, Version uint64}`. Define these methods on `*Chats` with corresponding `AIService` wrappers `NewChat`, `ListChats`, `RenameChat` and `DeleteChat`.

```go
New(target ChatTarget) (ChatView, error)
List(anchorID, query string) ([]ThreadSummary, error)
Rename(id, title string) (ThreadSummary, error)
Delete(id string) error
```

- [x] Write `TestChatHistoryScope` with two chats on A, another source with the same context label, a changed fingerprint and General. Search by title and text. Verify no queries, titles or other chats enter a provider payload. Test concurrent requests under one profile with distinct models.
- [x] Add `TestChatHistoryDelete` for deletion during streaming, queued callbacks, payload removal and released capacity. Test deleting the active, inactive and last thread. Use a blocked transport and release it after deletion.

```go
if _, err := chats.Sent(a.ThreadID, requestID); err == nil { t.Fatal("payload retained") }
if _, err := chats.View(a.ThreadID); err == nil { t.Fatal("deleted thread returned") }
if v, err := chats.View(b.ThreadID); err != nil || v.Model != otherModel { t.Fatal("sibling changed") }
```

- [x] Run `go test ./internal/ai ./internal/desktop -run ChatHistory` and confirm RED.
- [x] Index threads by their opaque ID and group by the native identity from the first plan, excluding snapshot churn. General is a separate group. `Open` returns an existing thread for that target or creates the first. The controller restores the last deliberate selection by ID. `New` always creates a fresh ID with current routing, no inherited text, drafts, overrides or consent. Preserve stale chats as readable only. Reuse the existing cancellation and cleanup operation for Delete. Keep Reset available until Task 2 migrates its callers.
- [x] Derive list scope from the native anchor thread, including for read-only groups. Use monotonically numbered local titles such as Chat 1. Accept trimmed titles of 1–80 Unicode characters without controls or recognizable credentials. Bound query length to 256 characters. Use case-insensitive literal matching on titles and visible message text, newest-created first. Return summaries only. Test blank, Unicode, duplicate and oversized titles, regex characters as text, removed targets and capacity exhaustion.
- [x] Add `TestChatHistoryBridge` for safe generated fields and no vault, network, disk writes or implicit connections on history operations. Run `wails3 task bindings`, `go test -race ./internal/ai ./internal/desktop` and `npm run typecheck`. Require PASS and inspect generated changes.
- [x] Commit **feat: phase2a2-2-task1 manage isolated session threads**.

### Task 2 · Present local history and independent conversations

**Files** · In `frontend/src/ai/` create `ChatHistory.tsx` and `ChatHistory.test.tsx`. Modify `useChat.ts`, `useChat.test.tsx`, `InvestigationPanel.tsx` and `InvestigationPanel.test.tsx`. Update `frontend/src/styles.css`.

**Interfaces** · Extend `ChatController` with `threads: ThreadSummary[]`, `select(id: string)`, `newChat()`, `search(query: string)`, `rename(id: string, title: string)` and `remove(id: string)`, each action returning `Promise<void>`. Use `ChatHistory({chat}: {chat: ChatController})` in the existing panel.

- [ ] Write mounted `restores draft and model by thread`, `deletes during streaming` and `ignores late search and picker results` tests. Delay A's reads while typing in B. Resolve out of order, delete A and fire a late event. Verify no implicit send, confirmation cancellation preserving A and deletion of the last thread leaving an empty state.

```ts
expect(composer.value).toBe("B draft")
expect(api.SendChat).not.toHaveBeenCalled()
expect(api.DeleteChat).toHaveBeenCalledWith(a.threadID)
expect(host.textContent).not.toContain("deleted reply")
```

- [ ] Run `npm test -- ChatHistory useChat InvestigationPanel` and confirm RED.
- [ ] Store per-thread draft, selected model, scroll position and pending state keyed by ID. Keep only the selected full transcript in React. Fetch the current native view on selection. Reject obsolete reads using selection generation, ID and version. Invalidate picker results and previews on switch. A hidden or unselected stream keeps its original target. Keep one surviving thread ID per group as the list anchor. After deleting that anchor use a surviving sibling ID for listing only. Clear the group when none remain. Restore the last explicitly selected surviving ID on return.
- [ ] Replace reset with nondestructive New chat. Label history “This session only”. Add keyboard-accessible search, rename and confirmed deletion. Keep the narrow panel usable with collapsible history. Show no matches, unavailable target and capacity states. Clear the query on target changes. Preserve sibling chats, discard deleted drafts and views, and return to an empty composer with New chat after active deletion. Never open or send to a sibling implicitly.
- [ ] After all callers migrate, remove `ResetChat`, regenerate bindings and update its superseded regression tests to exercise Delete without weakening cancellation coverage. Run `npm test -- ChatHistory useChat InvestigationPanel`, `npm run typecheck` and `go test ./internal/ai ./internal/desktop` for PASS.
- [ ] Commit **feat: phase2a2-2-task2 add session history and thread controls**.

### Task 3 · Expand and restore the same mounted panel

**Files** · Modify `frontend/src/App.tsx`, `frontend/src/ai/{InvestigationPanel.tsx,ChatHistory.tsx}` and `frontend/src/styles.css`. Create `frontend/src/ai/ChatWorkspace.test.tsx`.

**Interfaces** · Replace `aiOpen` state in App with `type ChatMode = "hidden" | "sidebar" | "expanded"`. Derive existing visibility flags. Pass `expanded: boolean` and `onExpand(expanded: boolean): void` to the panel. Keep one controller, host, transcript and subscription.

- [ ] Mount the actual layout with mock services. Test `expansion preserves workspace identity`, `nested Escape closes only the dialog` and `restores scroll after background chunks`. Capture the selected resource element, dock state, sidebar width, focus and pending request before expansion.

```ts
expect(host.querySelector(".page-body")).toBe(originalPage)
expect(host.querySelector("#ai-investigation-panel")).toBe(originalPanel)
expect(api.StopChat).not.toHaveBeenCalled()
expect(document.activeElement).toBe(expandButton)
```

- [ ] Run `npm test -- ChatWorkspace` and confirm RED.
- [ ] Expand via a mode class on `.main-columns`. Keep `.page-body` mounted but inaccessible to pointer and keyboard while covered. Keep the header reachable and suppress hidden workspace shortcuts. Hide the resize handle during expansion without writing preferences. Show history beside chat where space permits. Retain existing colour tokens, layout widths and theme behavior.
- [ ] Restore on the control or unhandled Escape after nested controls dismiss. Hide AI restores the underlying workspace and focuses Ask AI. Reopen in sidebar mode. An explicit navigation action restores visibility of the destination first. Preserve dock, tab, selection, in-progress work and composer. Restore scroll after layout. Follow new text only when already at the end.
- [ ] Run `npm test -- ChatWorkspace ChatHistory InvestigationPanel`, `npm run lint` and `npm run typecheck` for PASS. Check keyboard-only use and a narrow layout in packaged acceptance.
- [ ] Commit **feat: phase2a2-2-task3 expand chat without remounting the workspace**.

### Task 4 · Consolidate AI settings and simplify the header

**Files** · Update `frontend/src/App.tsx`, `frontend/src/settings/{SettingsPage.tsx,AIProvidersSettings.tsx,ClusterAssignments.tsx}`, `frontend/src/styles.css` and `internal/ai/{chat_help.md,chat_request_test.go}`. Create `frontend/src/settings/AISettingsSection.test.tsx`. Extend `frontend/src/ai/ChatWorkspace.test.tsx`.

**Interfaces** · Retain `SettingsPage`'s `ai?: ReactNode` slot, shared `AIController`, `AssignmentDialog` and the existing `ai-providers` focus target. Retain the brand's `KubeSift clusters` accessible name.

- [ ] Write `groups AI before Appearance`, `opens settings from expanded chat` and `wordmark opens clusters once`. Check heading hierarchy, keyboard focus, direct menu entry, card shortcut and no connection or inference on navigation.

```ts
expect(host.querySelectorAll("#ai-providers")).toHaveLength(1)
expect(host.querySelector('button[aria-label="KubeSift clusters"]')).toBeTruthy()
expect(host.textContent).not.toContain("Choose cluster")
```

- [ ] Run `npm test -- AISettingsSection ChatWorkspace` and confirm RED.
- [ ] Group Providers and Cluster assignments under one AI heading above Appearance. Retain setup, discovery, assignment shortcuts, return focus, Settings menu behavior and unrelated sections. Remove only the duplicate Choose cluster button. Keep operation results, Ask AI, tabs and wordmark navigation. Add no retention or tuning settings.
- [ ] Update the embedded navigation help for Settings → AI → Providers and the wordmark. Assert the revised paths and absence of detached windows and saved history in `TestChatHelp`.
- [ ] Run `go test ./internal/ai -run ChatHelp`, `npm test -- AISettingsSection ChatWorkspace AIProvidersSettings ClusterAssignments`, `npm run typecheck` and `npm run lint` for PASS.
- [ ] Commit **feat: phase2a2-2-task4 group AI settings and remove duplicate navigation**.

### Task 5 · Packaged acceptance and integration

**Files** · Create `docs/superpowers/validation/phase-2a2-2.html`. Update `docs/superpowers/validation/index.html`, `docs/product/feature-matrix.html`, this plan and `.superpowers/sdd/status.md`. Reconcile verified UX with its owning documents.

**Interfaces** · Use the [2A.1 fixture approach](../validation/phase-2a1.html) and [repository verification rules](../../engineering/engineering.html#agent-verification). Keep test overlays and detailed output in ignored local storage.

- [ ] Run `wails3 task bindings`, `npm run build`, `scripts/check.sh`, `go test -race ./internal/ai ./internal/desktop ./internal/explorer ./internal/sources` and `go test -tags macappstore ./internal/ai ./internal/desktop`. Require stable generated bindings and passing checks.
- [ ] Run `wails3 task package` and `codesign --verify --deep --strict bin/kubesift.app`. Exercise two isolated local fixture packages using `aitest`, one direct and one with `macappstore` and `build/darwin/AppStore.entitlements`. Inspect actual entitlements and signatures. Pin a disposable local HTTPS fixture only in the test build. Isolate metadata, Keychain, sources and assets. Never change system trust or production TLS.
- [ ] Use desktop computer control in both builds. Create two chats under A, one under B and General. Search, rename, delete a streaming chat, expand, restore, hide and reopen. Check draft, scroll, model, focus, selected resource, tabs and dock. Exercise Settings, wordmark, cluster shortcut and Command-comma. Rerun the first PR’s routing, payload, cancellation, disclosure and stale-event cases.
- [ ] Verify pinned target behavior while browsing, closing a tab and changing the assignment. Check light and dark themes, keyboard and narrow layouts. Use only the approved disposable local contexts if workspace verification requires a connection. Inspect logs, files and diagnostics for synthetic sentinels. Quit during a stream and confirm no chats on relaunch. Clean up only created fixtures and verify removal.
- [ ] Record actual outcomes by build, provider and scenario. Separate fixture results from unrun live and distribution checks. Run `python3 scripts/check-docs.py`, `python3 scripts/source-descriptions.py check` and `git diff --check` for PASS.
- [ ] Commit **docs: phase2a2-2-task5 record packaged conversation verification**.
- [ ] Apply the [independent PR review gate](../../engineering/gitworkflow.md#independent-pr-review) once to the entire verified candidate. Resolve findings and use the same reviewer for targeted follow-up covering later changes. Refresh evidence for the final head.
- [ ] Publish the ready PR and squash-merge into `develop` after all applicable gates pass. Verify the merge SHA, record the PR, reviewed head and limitations in the checkpoint. Report genuine blockers with unchecked steps. Stop here. No 2A.3, release or main merge.
