# Phase 2A.4 · Sift Operator Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task in the separate implementation session. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Let an engineer ask Sift for a fix, review each native change, see its effect and follow a plan that adapts to fresh evidence.

**Architecture:** Extend one Sift turn with two decision types, a proposed change and a request to share an excerpt. Go owns the plan, limits, evidence and single-use decisions. Existing native services own previews and execution, provider adapters translate checked messages, and both React layouts show the same state.

**Tech Stack:** Existing Go 1.26.0 module, Wails 3.1.0, React 18.3.1, TypeScript 5.9.3, Vitest 4.1.12 and happy-dom. Keep existing pins and native Kubernetes and Helm clients.

**Spec:** [Approved Phase 2A.4 design](../specs/2026-12-17-phase-2a4-sift-operator-design.md) · [Architecture](../../architecture/ai/tools.html#operator) · [Review UX](../../ux/workflows.html#ai-approval) · [Approval and excerpt rules](../../security/security-model.html#ai-actions)

## Global Constraints

- Begin at [the index](../../index.html), [checkpoint](../../../.superpowers/sdd/status.md) and `AGENTS.md`. Read this plan with the design. Reconcile checked steps with Git and the local ledger in `.superpowers/sdd/2026-12-18-phase-2a4-sift-operator/` if present. Keep detailed progress there. No worktrees without explicit user approval. Never switch away from another session's work.
- Use the [Git workflow](../../engineering/gitworkflow.md). Start each feature branch in the existing clean checkout from current `develop` after the preceding squash merge and checkpoint. Use three PRs, each with one independent review of its complete implementation and targeted follow-ups. No per-task reviews, `main` or release.
- Keep one **Ask AI** conversation. **Sift**, **Sift Investigator** and **Sift Operator** share the model, pinned scope, thread and budget. No mode picker, planning model or extra classifier. The model proposes. Only the engineer can confirm the displayed operation. Preserve existing manual behavior.
- Quick allows 8 calls / 9 submissions / 2 minutes, Standard 25 / 26 / 5, Deep 60 / 61 / 10, including decision time. Charge each admitted request once, including denials, proposals, excerpt requests and verification reads. No renewal on a revision, wait or role change.
- Preserve 64 KiB per request, 32 KiB per answer, 8 KiB per projected result, 50 entries per page, 16 MiB per session, 256 turns per thread and up to six eligible exchanges. Count retained plan, decision and sent-step data. Exclude one-use grants, approved changes and separately shared turns including final answers from replay.
- Keep credentials, Secret values, actual ConfigMap contents, raw manifests, diffs, Helm values, private inputs, tokens and raw errors local. Review one redacted excerpt at a time, at most 20 lines and 4 KiB of UTF-8. Honor [memory](../../security/security-model.html#ai-memory) and [evidence](../../security/security-model.html#ai-investigation) checks on every submission.
- Use the [Kubernetes skill](../../../.agents/skills/kubesift-kubernetes-development/SKILL.md) and [verification references](../../engineering/kubernetes-development.html#testing). Only synthetic data, isolated profiles and explicit `kind-dev-local-a` and `kind-dev-local-b` contexts. No other clusters, live providers, company gateway, personal credentials or changes to app storage policy.
- Keep command execution, port forwarding, MCP execution, background watches and unattended writes out of scope. Direct macOS is primary. Preserve sandbox protections. Distinguish simulations, live kind and package-specific results. Carry forward [previous gaps](../validation/phase-2a3-1.html).

## Review Focus

1. A valid read and a final proposal arrive together after fragmented streaming. Dispatch neither and spend no approval (Task 1).
2. Two windows or a delayed decision race Stop or a revised plan. At most one matching confirmation reaches the native service (Task 2).
3. A successful delete invalidates the selected UID before the final model round. Local Results remains available without adopting a replacement (Task 4).
4. The engineer adds a scale-to-zero edit to an otherwise valid patch. Preserve the draft and require the dedicated review (Task 6).
5. A credential straddles a selection boundary or consent changes between provider rounds. Do not disclose even a fragment (Tasks 8–9).

---

## File and delivery map

| PR and branch | Tasks | Owned changes and observable result |
| --- | --- | --- |
| [2A.4-1](#pr-1--workloads) · `feature/phase-2a4-1-sift-workloads` | 1–5 | `internal/ai` coordinates one decision, `internal/investigation` resolves references, `internal/desktop` connects existing `internal/operation` services. The chat can review, run and check workload actions. |
| [2A.4-2](#pr-2--configuration-and-diagnostics) · `feature/phase-2a4-2-sift-configuration` | 6–9 | Extend the same reviews into the local editors. Keep excerpt decisions independent in the reader, controller and chat. |
| [2A.4-3](#pr-3--platform-operations) · `feature/phase-2a4-3-sift-platform` | 10–13 | Reuse `internal/operation`, `internal/helmmanager` and their existing node, Helm and OpenShift UI. Complete the supported action inventory. |

Paths below are relative to the repository root. Braces list files under one directory. For each task run its specified check first against the new test and again after implementation. A red run must demonstrate the named missing behavior or missing new symbol. Green means exit 0 and the named tests actually ran. Use the existing test fixtures where available, including the `agentFixture` pattern in `internal/ai/agent_run_test.go` and the existing mounted dialog test harnesses. The assertions below specify the required observations, with fixture construction local to each test.

Commit only the listed task changes and verified checkboxes by path. Use `git add --` followed by the exact changed paths and `git commit -m` with the indicated subject and the same path list after `--`. Run `npm run bindings` on bridge changes and include only intended generated changes in `frontend/bindings/internal/{ai,desktop,operation,investigation,helmmanager}/`. Never edit generated code by hand. Follow the [source description and layout rules](../../engineering/engineering.html#source-layout).

## PR 1 · Workloads

### Task 1 · Admit one inert proposal

**Files** · Create `internal/ai/{proposal.go,proposal_test.go}` and `internal/investigation/action_ref_test.go`. Modify `internal/ai/{registry.go,agent_wire.go,agent_run.go,turn.go}` and `internal/investigation/scope.go`.

**Interfaces** · Consume `modelCall`, `modelStep`, `inv.Run` and the registry's existing read validation. Produce `parseProposal(c modelCall) (Proposal, error)`, `(*inv.Run).ActionRef(ref string) (kube.ResourceRef, error)` and `(*toolRegistry).admit(calls []modelCall, remaining int) (batch, error)`. A batch contains reads or one proposal. Keep decisions disabled until the native handler is wired.

- [x] **Red.** Add `TestOperatorBatch` for Claude, OpenAI and OpenRouter streams. Assert `len(got.Reads) == 0 && got.Proposal != nil` for a complete single proposal. Use the existing stream decoder with a valid read followed by a fragmented proposal in the same batch. Mixed, duplicate-ID, malformed, interrupted, oversized and final-answer calls must yield `err != nil && dispatches == 0`. In `TestActionRef` assert `err != nil` for an expired reference, missing UID, stale generation and a cross-namespace object learned through Allow once.
- [x] **Run.** `go test ./internal/ai ./internal/investigation -run 'Test(OperatorBatch|ActionRef)' -count=1`. Expect red.
- [x] **Implement.** Add `propose_change` to live native rounds only. Use strict JSON with a goal, ordered step summaries, current index, reason and only the current action's typed inputs. Start with `scale`, `restart`, `rollback` and `delete`. Match this shape at the provider boundary.

```json
{"goal":"Restore checkout","steps":["Scale checkout","Check available replicas"],"current":0,"reason":"The engineer requested two replicas","action":"scale","ref":"selected","replicas":2}
```

- [x] **Bind.** Bound the entire call to the decoder's existing 8192 bytes. Reject unexpected or duplicate keys, invalid indices, credential-like text, executable instructions, arbitrary URLs and caller-supplied approval data. Permit a revision suggestion for rollback, resolve its real source locally. Resolve `selected` or this run's opaque object only through `Run.objects` and `Scope.covers`. Use the existing read validators for read-only batches and preserve their all-or-nothing accounting. Include enabled capabilities in the frozen route key and copy them in `toolRegistry.fresh`. Use the existing `roundTools` adapters with the same call ID on the result. Do not modify provider protocols. Keep text, simulated read sources and tools-off final rounds free of decisions.
- [x] **Green.** Repeat the focused command. Also run `go test ./internal/ai -count=1`. Existing read, direct-answer and adapter tests pass.
- [x] **Commit.** `feat: phase2a4-task1 validate scoped Sift proposals`.

### Task 2 · Own the plan and a single-use decision in Go

**Files** · Create `internal/ai/{operator.go,operator_test.go}`. Modify `internal/ai/{agent.go,agent_run.go,chat.go,turn.go,memory.go}`.

**Interfaces** · Consume Task 1's batch. Add `PlanKey` with `ThreadID, RequestID, StepID string` and `Revision int`, a bounded `PlanView` on `RunView`, and private state on `record`. Produce `(*Chats).ReviewTarget(k PlanKey) (ReviewTarget, error)`, `BindReview(k PlanKey, r NativeReview) (string, error)`, `ClaimReview(k PlanKey, handle string) (NativeReview, error)`, `DismissReview(k PlanKey, reject bool) error` and `RecordAction(k PlanKey, result Receipt) error` on the same receiver. `ReviewTarget` holds the validated proposal, pinned scope and resolved identity. `NativeReview` holds the action, original token, expiry and revoke callback. `Receipt` holds action, native result ID, state and whether local input changed. Keep those three types out of provider schemas. Define `PlanView` with goal, ordered steps, current key, target label, reason, request state, effect and permitted UI actions. Never serialize private step inputs or review tokens on `RunView`.

- [x] **Red.** In `TestOperatorClaimRace` race two claims, cancellation and an obsolete revision. Include duplicate confirmations from both layouts and a late preview arriving after Stop. Assert `successfulClaims <= 1`, `writesAfterRevocation == 0` and `revokes == 1` for an unclaimed review. In `TestOperatorIsolation` assert `otherThread.Plan == nil`, `replayedApprovedTurns == 0` and `remainingAfterRevision == remainingBeforeRevision-1` for one new proposal.
- [x] **Run.** `go test -race ./internal/ai -run 'TestOperator(ClaimRace|Isolation)' -count=10`. Expect red.
- [x] **Implement.** Mint step IDs and revisions locally. Publish immutable copies through existing versioned events. Retain completed steps, explanations for skips and changes, and one pending decision. Wait on the existing turn context without holding a lock. Model text never sets status or enables submission. Distinguish cancelling the preview from rejecting the step. Rejection blocks its repetition in this run and still permits reads.
- [x] **Guard.** Recheck the active key, binding, provider revision, scope, selection, deadline and review expiry. Atomically claim once under the chat lock after validation. Call native functions outside the lock. Revoke superseded, late and unclaimed reviews on Stop, disconnect, deletion, expiry or close. A claimed operation retains its own lifetime. Ignore late chat events. Charge plan bytes and exclude the approved turn via `excludeMemory`.
- [x] **Green.** Repeat the race command. Run `go test -race ./internal/ai -count=1`. Expect zero races, leaks and extra submissions.
- [x] **Commit.** `feat: phase2a4-task2 bind each plan step to one native review`.

### Task 3 · Connect the four workload reviews

**Files** · Create `internal/desktop/{ai_operator.go,ai_workloads.go,ai_workloads_test.go}`. Modify `internal/desktop/ai_chat.go`. Reuse `internal/desktop/{scale,restart,rollback,delete}.go` and `internal/operation/coordinator.go`.

**Interfaces** · Task 2 supplies `ReviewTarget` and the review lifecycle. Expose `(*AIService).OpenAction(k ai.PlanKey) (ActionSeed, error)`, `PrepareAction(id string, k ai.PlanKey, in ActionInput) (ActionPreview, error)`, `ConfirmAction(k ai.PlanKey, handle, ack string) (ActionResult, error)` and `DismissAction(k ai.PlanKey, reject bool) error`. Use one typed variant per action in the desktop DTOs. Reject missing, multiple and mismatched variants. The desktop adapter builds each request from the bound seed and the allowed local fields. `ActionSeed` supplies bound target, current version and local defaults. `ActionPreview` wraps the corresponding native preview. `ActionResult` returns the existing result variant to its submitting dialog.

- [x] **Red.** Add table test `TestSiftWorkloadReview`. Assert `writes == 0` before confirmation, after wrong acknowledgement, expired review, replaced UID, changed version or forged handle. Require `writes == 1` for double confirmation and lost-response cases. Check `rawToken != previewHandle` and that a manual Execute rejects the handle. Cover all four actions and concurrent manual target locks. A forged model response saying “approved” must leave `writes == 0`.
- [x] **Run.** `go test ./internal/desktop -run TestSiftWorkloadReview -count=1`. Expect red.
- [x] **Implement.** Resolve the pinned identity and version afresh in Go. Reuse the matching `ExplorerService` Prepare, Revoke and Execute methods, their environment checks, server previews and original preconditions. Match user inputs against the bound target and action. Keep scale-to-zero and destructive acknowledgements, restart strategy checks, owned rollback history and the eight supported workload delete kinds. Project deletion belongs to Task 12.
- [x] **Connect.** Store the native token behind Task 2's handle. Replace it in the local preview before return. Revoke on failed attachment or changed input. Recheck the active key when a preview returns after a delay. Handle a missing token, including a conflict-only preview, without enabling confirmation. Recheck selection, route and context before claiming. Dispatch through the claimed action exactly once. Map `ScaleResult.OperationID` or `OperationResult.OperationID` and native state into `Receipt`. Record a known failure separately from an ambiguous response. Never accept an outcome supplied by React.
- [x] **Green.** Generate bindings. Repeat the focused test and run `go test -race ./internal/desktop ./internal/operation`. Manual operation tests must remain green.
- [x] **Commit.** `feat: phase2a4-task3 reuse reviewed workload operations from Sift`.

### Task 4 · Check effects and resume a bounded turn

**Files** · Create `internal/ai/{action_outcome.go,action_outcome_test.go}` and `internal/desktop/{ai_observation.go,ai_observation_test.go}`. Modify `internal/ai/{turn.go,agent_run.go,agent_wire.go,operator.go}` and `internal/desktop/{ai_chat.go,ai_turn.go}`.

**Interfaces** · Add `ActionObserver` with `Observe(ctx context.Context, target ReviewTarget, receipt Receipt) (Observation, error)` in `internal/ai`, implemented by the desktop adapter and injected on chat creation. `Observation` contains request state, effect (`observed`, `pending`, `contradicted` or `unverified`), time and safe evidence. Add optional `ContinueFrom string` to `TurnInput` for the original request ID in this thread. Keep `PrepareTurn` and `StartTurn` as the only new-turn route.

- [x] **Red.** Add `TestOperatorContinue` with a controlled clock. Assert `quickRemaining == 0` after eight admitted calls, `providerCalls <= 9`, no extra dispatch at two minutes, and `writes == 1` after Continue. Test both larger limits, a lost response, rejected step, partial outcome and expired result. In `TestSiftObservation` assert `providerCallsAfterUIDLoss == 0` and `localState == "replaced"` for a deleted selection recreated under the same name.
- [x] **Run.** `go test ./internal/ai ./internal/desktop -run 'Test(OperatorContinue|SiftObservation)' -count=1`. Expect red.
- [x] **Implement.** Feed the receipt back to the waiting worker, never the native response body. Return a bounded `modelResult` for the original call with action, safe target, request state, effect, safe reason and current evidence references only. Screen the original call arguments again before re-encoding history. Local corrections, diff text and approval data cannot be copied into that call. Use the original result ID, `GetOperationResult` and `CheckDeleteTarget` where applicable. Charge fresh verification reads before dispatch. Cite current-run observations. Compare desired and observed replicas, restart marker or restored template separately from rollout health. Distinguish absent, terminating, replaced, denied and unavailable. Leave native observations in Results if the selected identity disappears. End live work there.
- [x] **Continue.** Resume automatically within the same budget when prerequisites are observed. Report mismatches and denied evidence, allow clarifying reads and pause dependent steps. For a definite failure allow a revised remedy. Never roll back or retry automatically. On timeout invalidate pending decisions and leave submitted native work alone. Explicit Continue starts a fresh checked turn, resolves the stored result first and sends only permitted fresh facts. Refuse stale connections, different bindings or missing records. For uncertain or partial outcomes allow only reads until a fresh instruction. Never renew a prior grant.
- [x] **Green.** Repeat the focused command and `go test -race ./internal/ai ./internal/desktop`. Require a pending rollout to stay distinct from verified recovery.
- [x] **Commit.** `feat: phase2a4-task4 verify effects and resume without replaying writes`.

### Task 5 · Put the plan and reviews in both chat layouts

**Files** · Create `frontend/src/ai/{OperatorPlan.tsx,OperatorPlan.test.tsx,ActionReview.tsx,actionReview.ts}`. Modify `frontend/src/App.tsx`, `frontend/src/ai/{ChatMessage.tsx,ChatMessage.test.tsx,RunActivity.tsx,InvestigationPanel.tsx,useChat.ts,turn.ts}`, `frontend/src/availability/ControllerRevisions.tsx`, `frontend/src/settings/AIProvidersSettings.tsx`, `frontend/src/operations/{ScaleDialog,RestartDialog,RollbackDialog,DeleteDialog,OperationResults}.tsx`, `frontend/src/styles.css`, `internal/ai/{agent_wire.go,chat_help.md,conversation_test.go}` and `internal/desktop/ai_chat.go`.

**Interfaces** · Use Tasks 2–4's generated bridge types. Produce `OperatorPlan({plan, onReview, onReject, onContinue}: OperatorPlanProps)` and a single app-owned `ActionReview({step, onClose}: ActionReviewProps)`. Carry the active `PlanKey` in the review owner. Inject a scoped prepare, revoke and submit adapter in each dialog. The default adapter remains manual.

- [ ] **Red.** Add Vitest case `shows one plan and one native approval across layout changes`. Assert `expect(confirmAction).toHaveBeenCalledTimes(1)` after switching views, `expect(manualExecute).not.toHaveBeenCalled()` and a disabled second click. Extend the existing label test to assert `expect(author).toBe("Sift Operator")` only for a native plan and retain the model-text spoof case. In `TestOperatorJourney` drive propose → approve → fresh evidence → skip obsolete step → revised review → reject → further reads. Assert `writes == 1 && secondApproved == false`. Check each provider and a purely advisory question.
- [ ] **Run.** `npm run test --workspace frontend -- src/ai/OperatorPlan.test.tsx` and `go test ./internal/ai -run TestOperatorJourney -count=1`. Expect red.
- [ ] **Implement.** Enable registered workload actions only on eligible native live turns. Replace the unconditional read-only instruction only there. Ask for intent or target clarification when needed. “How do I fix this?” permits advice. A fix request can produce the inert plan. Keep new actions out of General, reads-off and unsupported routes. Update the remaining-read label to count tools. Preserve existing direct answers, investigator labels and all provider checks.
- [ ] **Render.** Use the [approved copy and workflow](../../ux/workflows.html#ai-approval) at setup and first use. Show **Sift Operator** only on accepted proposals, including history. Show target, ordered steps, changes, reason, current **Review change** and **Reject**, Stop, result and effect. For rollback, reuse the revision selector with `ReadRolloutHistory` and verify the chosen source UID and version. Open the existing dialog once, return to the pinned chat, refresh native Results and offer Continue only when eligible. Preserve typed confirmations, pending drafts, keyboard focus, theme tokens and selection. Never render model text as an approval control.
- [ ] **Green.** Repeat both commands. Run `npm run test --workspace frontend -- src/ai src/operations src/settings` and `npm run typecheck`. Check the unchanged manual dialogs too.
- [ ] **Commit.** `feat: phase2a4-task5 show Sift plans and native workload reviews in Ask AI`.

### Workload acceptance

- [ ] Run [the shared checks](#checks-for-each-pr) and PR 1 integration command. In both layouts exercise scale, restart, rollback and delete on disposable owned workloads. Compare actual counts, revision, marker and deleted UID against independent reads. Check scale-to-zero acknowledgement, rejection, duplicate clicks, a skipped step, Stop before and after dispatch, an expired review and loss of the selected Pod. Show the original Results after navigating away.
- [ ] Complete [publication](#review-and-publication) for 2A.4-1. Verify the reviewed tree on `develop` before starting Task 6.

## PR 2 · Configuration and diagnostics

### Task 6 · Keep dedicated safeguards in configuration reviews

**Files** · Create `internal/operation/{sift_diff.go,sift_diff_test.go}`. Modify `internal/operation/{edit.go,apply.go,create.go}` at their reviewed draft boundaries. Use `edit_patch.go` and `apply_ownership.go` for existing comparison semantics.

**Interfaces** · Produce `CheckSiftDiff(target kube.ResourceRef, before, after []byte, creating bool) error` for canonical JSON. Return the new sentinel `ErrSeparateReview` for protected changes. Add Sift-specific preparation methods on `EditService`, `ApplyService` and `CreateService` with the same inputs and results as their existing Prepare methods. Both paths share the native preparation code. The manual path never selects the Sift policy from model or YAML data.

- [ ] **Red.** Add `TestSiftDedicatedDiff`. For changed image plus `spec.replicas: 0` assert `errors.Is(err, ErrSeparateReview)` and `issuedTokens == 0`. For a plain image edit, initial replica count on creation and unchanged replica count assert `err == nil`. Include a local edit after suggestion, ownership omission, an admission rewrite, an unrelated CRD field of the same name and manual edit regression.
- [ ] **Run.** `go test ./internal/operation -run TestSiftDedicatedDiff -count=1`. Expect red.
- [ ] **Implement.** Compare the effective object on the pinned API and kind, preserving JSON numbers. Check the proposed and final local change and the server preview before issuing a usable token. Do not interpret absent fields in sparse Apply as deletions without comparing the effective result. Follow the [dedicated operation cases](../specs/2026-12-17-phase-2a4-sift-operator-design.md#when-a-dedicated-operation-exists) including restart markers, node scheduling, release storage and OpenShift action fields even before PR 3. Use explicit action intent for rollback from retained history. Never infer a rollback from a normal image edit.
- [ ] **Green.** Repeat the focused command and `go test ./internal/operation -count=1`. Block mixed actions with a safe explanation and preserve every draft field.
- [ ] **Commit.** `feat: phase2a4-task6 preserve native safeguards in Sift configuration diffs`.

### Task 7 · Edit, create and apply through the existing editors

**Files** · Create `internal/desktop/{ai_configuration.go,ai_configuration_test.go}` and `frontend/src/ai/ConfigurationReview.test.tsx`. Extend `internal/ai/proposal.go`, `internal/desktop/{ai_operator,ai_observation}.go`, `frontend/src/ai/{ActionReview.tsx,actionReview.ts}`, `frontend/src/App.tsx` and `frontend/src/operations/{EditDialog,CreateDialog,ApplyDialog}.tsx`.

**Interfaces** · Extend Task 3's variants with `operation.EditRequest`, `CreateRequest`, `ApplyRequest` and corresponding `EditPreview`, `CreatePreview`, `ApplyReview`. Retain `ApplyExecution` only for the submitting editor. Task 6 supplies `PrepareSiftEdit(ctx context.Context, req EditRequest) (EditPreview, error)`, `PrepareSiftCreate(ctx context.Context, req CreateRequest) (CreatePreview, error)` and `PrepareSiftApply(ctx context.Context, req ApplyRequest) (ApplyReview, error)` in `internal/operation`. Extend Task 4's observer to check the final confirmed fields locally.

- [ ] **Red.** In `TestSiftConfiguration` cover discovered APIs, an out-of-scope namespace, changed identity, new named object, stale Apply conflict, local overrides and a response lost after creation. Assert `creates == 1`, `adoptedUID == ""` for an uncertain creation and `!strings.Contains(wire, privateMarker)` for every provider round. In `preserves another draft and reviews the actual local change` assert `expect(existingDraft).toEqual(originalDraft)` and `expect(confirmedValue).toBe(localOverride)`.
- [ ] **Run.** `go test ./internal/desktop -run TestSiftConfiguration -count=1` and `npm run test --workspace frontend -- src/ai/ConfigurationReview.test.tsx`. Expect red.
- [ ] **Implement.** Add `edit` and `apply` by bound reference. Support a bounded list of suggested field paths and replacement values validated against the local draft. For `create` accept one named desired object, API version, kind, namespace and name. Resolve through native discovery. No supplied API path, cluster switch or replacement of pinned identity. Keep missing values editable locally, including an explicit local-only Secret workflow. Never feed the full current object or local edits back through `modelStep`.
- [ ] **Integrate.** Use `OpenEdit`, `OpenCreate` and `OpenApply` with original draft lifetimes. Preserve unsaved edits, server previews and explicit takeover only after the matching conflict. Invalidate the former handle on any edit. Route mixed changes through Task 6. Compare desired fields against the fresh native object in memory, using the final confirmed input. Keep only bounded comparison evidence until the check ends, release it on expiry and report unverified if it is gone. Check identity and ownership locally. Return a safe match state and an input-changed flag. Ask for direction on a changed goal. Check dependent workload health separately.
- [ ] **Green.** Regenerate bindings and repeat the two commands. Run `npm run test --workspace frontend -- src/operations` and `go test ./internal/operation ./internal/desktop`. No private values in chat state, history, diagnostics or receipts.
- [ ] **Commit.** `feat: phase2a4-task7 review Sift configuration changes in native editors`.

### Task 8 · Prepare bounded excerpts locally

**Files** · Create `internal/ai/{excerpt.go,excerpt_test.go}` and `internal/investigation/excerpt_test.go`. Modify `internal/investigation/{inspect.go,observations.go,projection.go}` and `internal/ai/{registry.go,agent.go,agent_run.go,chat_safety.go}`.

**Interfaces** · Use `inv.Snapshot.Local` for log text. Keep individual event messages and source identities in a private, non-serialized snapshot field. Produce `screenExcerpt(source string, first, last int) (ExcerptPreview, error)` with one-based inclusive line numbers, exact redacted text and truncation. Bind each selection to the original native evidence ID, source, time, target, model, profile revision, destination and run.

- [ ] **Red.** In `TestExcerptBounds` assert `lines <= 20 && len([]byte(text)) <= 4096 && utf8.ValidString(text)` at 19/20/21 lines, 4095/4096/4097 bytes, CRLF and multibyte boundaries. Assert `!strings.Contains(text, marker)` when a bearer value starts just outside the selection. Reject an incomplete credential and private key. In `TestExcerptProjection` assert `!bytes.Contains(projected, []byte(marker))` for event and log snapshots including hostile instructions.
- [ ] **Run.** `go test ./internal/ai ./internal/investigation -run 'TestExcerpt(Bounds|Projection)' -count=1`. Expect red.
- [ ] **Implement.** Preserve today's metadata projection. Capture bounded event messages during the authorized event read, separately from `eventItem`. Cap combined local snapshot text at the existing 16384 bytes and charge retained bytes. Only allow native log and event sources from this run. Screen the complete bounded source before selecting text. Redact recognized whole sensitive spans locally, block ambiguous or unsafe boundaries, then enforce the two limits, re-screen and show truncation. Keep the input immutable. Record the hash of the displayed bytes and the binding in the pending decision. Never fetch an alternate source to fill a missing snapshot.
- [ ] **Green.** Repeat the command. Run `go test ./internal/ai ./internal/investigation -count=1`. Default reads and evidence projections disclose no free-form text.
- [ ] **Commit.** `feat: phase2a4-task8 bound and screen local evidence excerpts`.

### Task 9 · Consent for the exact text in this run

**Files** · Create `internal/ai/{excerpt_decision.go,excerpt_decision_test.go}` and `frontend/src/ai/{ExcerptReview.tsx,ExcerptReview.test.tsx}`. Modify `internal/ai/{registry.go,agent.go,agent_wire.go,agent_run.go,memory.go}`, `internal/desktop/ai_agent.go` and `frontend/src/ai/{useChat.ts,RunActivity.tsx,InvestigationReview.tsx}`.

**Interfaces** · Add a single `request_excerpt` decision to Task 1 using current evidence ID, source item and proposed line range. Expose `(*AIService).PreviewExcerpt(thread, request, evidence string, item, first, last int) (ai.ExcerptPreview, error)` and `DecideExcerpt(thread, request, previewID string, allow bool) error` over matching `Chats` methods. The opaque preview ID identifies frozen server-side bytes. No text comes back from React as authority.

- [ ] **Red.** Add `TestExcerptConsent` for each provider. Assert `sentBeforeApproval == 0` for the excerpt, `approvedText == decodedExcerpt` on every allowed round and `submissionsAfterMismatch == 0` on a changed selection, route, model, target or source bytes. Include a stale preview after Stop and a repeated request after Decline. Assert `replayedTurns == 0` even for a final answer echo. In `declines sharing without cancelling investigation` assert `expect(nextRead).toHaveBeenCalledTimes(1)` and `expect(confirmAction).not.toHaveBeenCalled()`.
- [ ] **Run.** `go test ./internal/ai -run TestExcerptConsent -count=1` and `npm run test --workspace frontend -- src/ai/ExcerptReview.test.tsx`. Expect red.
- [ ] **Implement.** Show source, target, exact text, truncation, model, destination and same-run repetition before **Share for this run** or **Decline**. Replacing the selection invalidates the old ID. Refusal returns only a metadata gap and suppresses repeated prompts for the same excerpt. Stop and expiry clear pending decisions. Reject forged IDs, other threads, changed bytes and expired grants.
- [ ] **Protect every round.** Do not send unapproved text to the provider or let action confirmation release it. Revalidate grants immediately before encoding and again before transport, including earlier `modelStep` entries. Recheck encoded size and safety. Keep approved excerpts inspectable in that run's sent payloads. Exclude the exchange from replay, diagnostics and persisted data. Mark content untrusted. Allow the model to discuss shared text only when supplied. This path works without an action. Action and read grants never authorize sharing.
- [ ] **Green.** Regenerate bindings and repeat the tests. Run `go test -race ./internal/ai ./internal/investigation ./internal/desktop` and `npm run test --workspace frontend -- src/ai`. Verify consent never changes the action count.
- [ ] **Commit.** `feat: phase2a4-task9 review exact redacted excerpts independently of actions`.

### Configuration acceptance

- [ ] Run [the shared checks](#checks-for-each-pr) and PR 2 integration command. Exercise the [Redis conversation](../specs/2026-12-17-phase-2a4-sift-operator-design.md#a-conversation-in-shop) on owned fixtures. Confirm a local override, two separate approvals and a skipped restart when unnecessary. Show “connectivity unverified” where evidence is missing. Check a discovery-backed edit, named creation, Apply conflict and escalation blocked by a mixed draft. Inspect every sent step after accepting, declining and changing excerpts. Verify no later chat or new run inherits the excerpt.
- [ ] Complete [publication](#review-and-publication) for 2A.4-2 before Task 10.

## PR 3 · Platform operations

### Task 10 · Node maintenance and long-running work

**Files** · Create `internal/desktop/{ai_node.go,ai_node_test.go}`. Extend `internal/ai/proposal.go`, `internal/desktop/{ai_operator,ai_observation}.go`, `frontend/src/ai/{ActionReview.tsx,actionReview.ts}` and `frontend/src/operations/{NodeActionDialog.tsx,NodeActionDialog.test.tsx,OperationResults.tsx}`. Reuse `internal/desktop/node.go` and `internal/operation/{node,drain}.go`.

**Interfaces** · Extend Task 3 with `operation.NodeRequest` and `NodePreview` for `cordon`, `uncordon` and `drain`. Map these to the existing `node` result and its `NodeProgress`. Use `CancelDrain(id string)` only for a deliberate native cancellation.

- [ ] **Red.** In `TestSiftNode` assert `evictions == 0` for blockers, denied access and unapproved scope. Cover scheduling and partial drain. In `keeps a ten minute drain after Quick expires` use fake time. Assert `expect(cancelDrain).not.toHaveBeenCalled()` after two minutes and `expect(executeNode).toHaveBeenCalledTimes(1)` after Continue. Separately assert explicit cancellation stops further work and leaves scheduling visible.
- [ ] **Run.** `go test ./internal/desktop -run TestSiftNode -count=1` and `npm run test --workspace frontend -- src/operations/NodeActionDialog.test.tsx`. Expect red.
- [ ] **Implement.** Revalidate the original Node UID and approved scope. Use native review for cluster-wide impact, cross-namespace inventory, owners, disruption budgets, local storage and the existing 2, 5 or 10 minute wait. Keep intermediate details local. Independently show scheduling, remaining Pods and blockers. Stop ends Sift work. Native drain cancellation and a later Uncordon require deliberate, distinct user actions.
- [ ] **Green.** Regenerate bindings. Repeat the tests and `go test -race ./internal/operation ./internal/desktop`. Verify no automatic uncordon or duplicate eviction sequence.
- [ ] **Commit.** `feat: phase2a4-task10 connect Sift plans to native node maintenance`.

### Task 11 · Helm reviews, inputs and asynchronous results

**Files** · Create `internal/desktop/{ai_helm.go,ai_helm_test.go}`. Extend `internal/ai/proposal.go`, `internal/desktop/{ai_operator,ai_observation}.go`, `frontend/src/ai/{ActionReview.tsx,actionReview.ts}` and `frontend/src/helm/{managementApi.ts,HelmActionDialog.tsx,HelmOperationResults.tsx,HelmManagement.test.tsx}`. Reuse `internal/desktop/helm_management.go` and `internal/helmmanager/{review,execution}.go`.

**Interfaces** · Add `helm-install`, `helm-upgrade`, `helm-rollback` and `helm-uninstall` proposals mapped explicitly to native `install`, `upgrade`, `rollback` and `uninstall`. Extend Tasks 2–4 with a locally resolved `helmmanager.Target`, `PrepareRequest`, `Review` and `Result.ID`. Add `(*AIService).ReadActionSection(id string, k ai.PlanKey, handle, section string, offset int) (helmmanager.ReviewSection, error)` and `ReviseActionChart(k ai.PlanKey, handle string) (helmmanager.ChartSnapshot, error)`.

- [ ] **Red.** In `TestSiftHelm` assert `fetchedModelURLs == 0`, `executes == 0` on stale digest, release revision, ignored mandatory section or revoked source, and `executes == 1` on duplicate confirmation. In `retains native Helm progress after chat Stop` assert `expect(cancelHelmAction).not.toHaveBeenCalled()` until the explicit native cancellation. Verify chart values, hook text, credentials and review handles are absent from all provider requests.
- [ ] **Run.** `go test ./internal/desktop -run TestSiftHelm -count=1` and `npm run test --workspace frontend -- src/helm/HelmManagement.test.tsx`. Expect red.
- [ ] **Implement.** Resolve a release name and namespace on the pinned connection through native Helm selection and history. An install supplies a new reviewed name. Keep source, chart, digest, revision, values and credentials in the local workflow. Preserve native impact sections, cluster-wide effects, hooks, timeout and explicit revision selection. Read sections through the bound handle without consuming it. Revising consumes and invalidates the old review before issuing a new one. Retain native discard and expiry.
- [ ] **Observe.** Follow `ListHelmResults` by result ID, keeping the SDK worker lock through completion. Check observed release status and revision independently of application readiness. Report uncertain or partial effects of timeout, cancellation and uninstall. Do not replay hooks or start a recovery release.
- [ ] **Green.** Regenerate bindings. Repeat the focused commands and `go test -race ./internal/helmmanager ./internal/desktop`. Confirm all four actions and existing manual Helm tests pass.
- [ ] **Commit.** `feat: phase2a4-task11 integrate native Helm review and results with Sift`.

### Task 12 · OpenShift Projects and Routes

**Files** · Create `internal/desktop/{ai_openshift.go,ai_openshift_test.go}`. Modify `internal/ai/proposal.go`, `internal/desktop/{ai_operator,ai_observation}.go`, `frontend/src/ai/{ActionReview.tsx,actionReview.ts}` and `frontend/src/openshift/{ProjectsWorkspace,RouteAction,ProjectsMounted.test,WorkflowMounted.test}.tsx`. Reuse `internal/desktop/projects.go` and `internal/operation/{project_request,delete,routes}.go`.

**Interfaces** · Map `request-project` to `operation.ProjectFields` and `ProjectRequestPreview`, `delete-project` to native `DeleteRequest` and `DeletePreview`, and `create-route`, `edit-route` and `delete-route` to `RouteRequest` and `WorkflowPreview`. Use Task 3's review lifecycle and Task 4's observation contract.

- [ ] **Red.** In `TestSiftProjectRoute` assert `projectPostsBeforeConfirm == 0`, `writesAfterProjectReplacement == 0` and `effect == "unverified"` for a forbidden follow-up. Add `shows project-wide impact before project deletion` and `keeps Route inputs local` to mounted tests. Assert `expect(confirmAction).not.toHaveBeenCalled()` on a mismatched typed name or a changed project.
- [ ] **Run.** `go test ./internal/desktop -run TestSiftProjectRoute -count=1` and `npm run test --workspace frontend -- src/openshift/ProjectsMounted.test.tsx src/openshift/WorkflowMounted.test.tsx`. Expect red.
- [ ] **Implement.** Check API availability, project UID and connection generation before review and confirmation. For named creations use a locally captured creation target, never a fabricated resource UID. Use explicit cluster scope for project requests and a bound project for deletion. Preserve request-only permission evidence, template impact and typed deletion. Never use a trial ProjectRequest. Keep Route creation named and existing changes identity-bound. Preserve TLS inputs locally. Verify actual project visibility, Route admission and backend evidence separately. Do not infer deletion from lost access.
- [ ] **Green.** Regenerate bindings. Repeat focused tests and `go test ./internal/operation ./internal/desktop`. Absent APIs explain the gap without a generic fallback.
- [ ] **Commit.** `feat: phase2a4-task12 add OpenShift project and Route reviews to Sift`.

### Task 13 · Builds, Operators and end-to-end coverage

**Files** · Extend `internal/desktop/{ai_openshift,ai_openshift_test,ai_operator,ai_observation}.go`, `internal/ai/{proposal.go,conversation_test.go}`, `frontend/src/ai/{ActionReview.tsx,actionReview.ts}` and `frontend/src/openshift/{BuildControls,OperatorControls,WorkflowWorkspace,WorkflowMounted.test}.tsx`. Reuse `internal/operation/{builds,operators}.go`.

**Interfaces** · Add `operation.BuildActionRequest` and `OperatorRequest` variants returning `WorkflowPreview`. Route `start-build`, `rebuild`, `cancel-build`, `install-operator`, `approve-plan`, `remove-subscription` and `remove-csv` through the matching Prepare, Execute and Revoke methods. Keep the OpenShift Operator resource distinct from the **Sift Operator** role.

- [ ] **Red.** In `TestSiftBuildOperator` assert `approvedPlans == 0` after installation, `csvDeletes == 0` after removing a Subscription and `writes == 0` with a stale Build, catalog or prior operation ID. Test `requires a separate review for CSV removal` with `expect(confirmAction).toHaveBeenCalledTimes(2)` only after the second confirmation. Add `TestOperatorCoverage` with an independent table of every action in the [three increments](../specs/2026-12-17-phase-2a4-sift-operator-design.md#three-independently-usable-increments). Assert `advertised == canReviewAndObserve` for each target and capability combination.
- [ ] **Run.** `go test ./internal/desktop ./internal/ai -run 'Test(SiftBuildOperator|OperatorCoverage)' -count=1` and `npm run test --workspace frontend -- src/openshift/WorkflowMounted.test.tsx`. Expect red.
- [ ] **Implement.** Resolve BuildConfig versus Build, catalog and target namespace, subscription, referenced InstallPlan and CSV through the native services. Reuse existing ownership checks and evidence of the accepted Subscription removal. Require a fresh native decision for each action. Check observed build phase, subscription, plan or CSV state. Report missing catalog access or partial progress honestly. Keep logs behind Task 9.
- [ ] **Green.** Regenerate bindings. Repeat focused tests and `npm run test --workspace frontend -- src/ai src/openshift`. Run `go test -race ./internal/ai ./internal/operation ./internal/desktop`. Check manual, unsupported and conflicting actions as well as approved ones.
- [ ] **Commit.** `feat: phase2a4-task13 support OpenShift Build and Operator workflows in Sift`.

### Platform acceptance

- [ ] Run [the shared checks](#checks-for-each-pr) and PR 3 integration commands. Use only owned synthetic Nodes, Pods and Helm releases. Demonstrate partial drain, timeout followed by Continue, explicit cancellation and a changed chart review. Exercise the local OpenShift contract fixture for present APIs and kind for absence. Confirm every advertised action has a native review and safe result path. Record live OpenShift as unverified.
- [ ] Complete [publication](#review-and-publication) for 2A.4-3. Confirm all three merge commits and their review evidence in the checkpoint.

## Checks for each PR

Run from the repository root. Use the current toolchain and [agent verification policy](../../engineering/engineering.html#agent-verification). After committing intentional binding changes, require a second generation with no diff and empty binding status. Each command must exit 0.

```sh
npm run bindings
git diff --exit-code -- frontend/bindings
git status --short -- frontend/bindings
npm run build
sh scripts/check.sh
go test -race ./internal/ai ./internal/investigation ./internal/desktop ./internal/operation ./internal/kube ./internal/helmmanager
go test -tags macappstore ./internal/ai ./internal/investigation ./internal/desktop ./internal/operation ./internal/helmmanager
wails3 task package
codesign --verify --deep --strict bin/kubesift.app
```

**Kind integration.** Follow [local development](../../engineering/local-development.html) and [fixture setup](../../../tests/integration/README.html). Use only the approved loopback contexts, explicit synthetic targets and existing fixture ownership and cleanup rules. Create missing approved clusters only with `scripts/dev-clusters.sh`. Supply `KUBESIFT_EXPLORER_CONFIG_DIR` as the absolute isolated config directory described there. PR 3 also needs `KUBESIFT_HELM3` pointing to the verified absolute Helm 3 fixture binary. Never print credentials. Run the matching commands for each PR. Require verbose PASS for every named test, no skipped tests, and verified cleanup of owned fixtures. A missing prerequisite is a reported gap.

```sh
# PR 1
KUBESIFT_SCALING_INTEGRATION=1 KUBESIFT_RESTART_INTEGRATION=1 KUBESIFT_DELETION_INTEGRATION=1 KUBESIFT_ROLLBACK_INTEGRATION=1 \
  go test -tags=integration ./tests/integration -run '^Test(ReviewedScaling|ReviewedRestart|ReviewedDeletion|WorkloadRollback)$' -count=1 -v

# PR 2
KUBESIFT_EDIT_INTEGRATION=1 KUBESIFT_CREATE_INTEGRATION=1 KUBESIFT_APPLY_INTEGRATION=1 \
  go test -tags=integration ./tests/integration -run '^Test(YAMLEditing|YAMLCreation|ExistingApplyProtocol|YAMLApply)$' -count=1 -v

# PR 3
KUBESIFT_NODE_INTEGRATION=1 KUBESIFT_HELM_INTEGRATION=1 KUBESIFT_PROJECTS_KIND=1 \
  go test -tags=integration ./tests/integration -run '^Test(NodeEvictionProtocol|NodeAdministration|HelmManagement|ProjectsAbsentOnKind|OpenShiftWorkflowContracts)$' -count=1 -timeout=30m -v
```

**Packaged acceptance.** Native integration tests establish service behavior. Demonstrate each PR's chat paths separately using the packaged app, an isolated test home, the `aitest` Keychain namespace, controlled TLS provider fixtures and the [previous package method](../validation/phase-2a3-1.html). Keep fixture trust and overlays out of shipped code. Protect any running user instance and personal settings. Verify the direct package in both layouts and themes, compare the two clusters and check a second thread, sent requests, History, Stop, Retry, relaunch and cleanup. Exercise representative failures on every adapter. Check the sandbox copy with `macappstore` and `build/darwin/AppStore.entitlements` where feasible. Record the exact package exercised and any untested surface. No release, distribution signing or upload.

## Review and publication

Apply the following separately at each PR checkpoint. Tick each checkpoint below only after verifying it.

1. Record checks, desktop observations, fixture cleanup and limitations in `docs/superpowers/validation/phase-2a4.html`, created in PR 1 and extended per PR. Link it from `docs/superpowers/validation/index.html`. Update `docs/product/feature-matrix.html`, `docs/architecture/ai/{index,agent,tools}.html`, `docs/ux/{workflows,mocks/index}.html`, this plan and `.superpowers/sdd/status.md` for verified scope. Reconcile `README.md` and `site/privacy/index.html` with unreleased behavior without changing the 0.6.0 release claims. No roadmap progress or public deployment.
2. Verify the branch diff and run `python3 scripts/check-docs.py` and `git diff --check`. Commit the evidence by path. Apply the [independent review gate](../../engineering/gitworkflow.md#independent-pr-review) with one fresh reviewer for the complete candidate using [KubeSift code review](../../../.agents/skills/kubesift-code-review/SKILL.md). Supply exact base, merge base, head, spec, plan and evidence. Resolve findings, retest and use the same reviewer for targeted follow-ups including later documentation deltas. Record KSF dispositions and final coverage.
3. Follow the [publication workflow](../../engineering/gitworkflow.md). Push the feature branch and open one ready PR into `develop` once green. Verify the exact reviewed head and applicable checks before squash merge. Verify GitHub's merged state, base, ancestry and equality of the squash commit's tree to the reviewed tree. Update the merge checkpoint, refresh `develop` and confirm a clean checkout. Do not advance past a real blocker.

- [ ] **2A.4-1** · Automated checks, relevant integration and packaged evidence recorded.
- [ ] **2A.4-1** · Whole-PR review and targeted fixes cleared on the final head.
- [ ] **2A.4-1** · Ready PR squash-merged into `develop`, reviewed tree and checkpoint verified.
- [ ] **2A.4-2** · Automated checks, relevant integration and packaged evidence recorded.
- [ ] **2A.4-2** · Whole-PR review and targeted fixes cleared on the final head.
- [ ] **2A.4-2** · Ready PR squash-merged into `develop`, reviewed tree and checkpoint verified.
- [ ] **2A.4-3** · Automated checks, relevant integration and packaged evidence recorded.
- [ ] **2A.4-3** · Whole-PR review and targeted fixes cleared on the final head.
- [ ] **2A.4-3** · Ready PR squash-merged into `develop`, reviewed tree and checkpoint verified.
