# Phase 2A.1 AI Provider Configuration Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Save API-key profiles for Claude, OpenAI and OpenRouter, discover or enter models, and see which profile or restriction applies to each cluster.

**Architecture:** A native Go service owns the configuration file, credential vault, destination checks, catalog and routing. A dedicated Wails service reads identity from the existing explorer and exposes only safe views to one React controller shared by Settings, cluster cards and the availability panel.

**Tech Stack:** Go 1.26, macOS Security framework, Wails 3.1, React 18, TypeScript, Vitest and happy-dom. Use the repository toolchain and existing dependencies.

**Spec:** [Approved Phase 2A.1 design](../specs/2026-12-14-phase-2a1-ai-provider-configuration-design.md) · [Settings reference](../../ux/mocks/ai-providers.html) · [UX](../../ux/workflows.html#ai-providers) · [security](../../security/security-model.html#ai-provider-routing)

## Global Constraints

- Use `superpowers:executing-plans` in the separate implementation session. Follow [Git workflow](../../engineering/gitworkflow.md) and [engineering](../../engineering/engineering.html#source-layout). Begin from current clean `origin/develop` containing this plan on `feature/phase-2a1-ai-provider-configuration`. Preserve concurrent work. No release or main merge.
- One fresh independent implementation review after the complete candidate and verification. No routine task reviews. Update checked steps after verification, commit by path with the indicated subject, keep operational notes under ignored `.superpowers/sdd/` and use the tracked checkpoint for resumable status.
- Use synthetic data only. No live inference, subscriptions, reading CLI settings, AWS integration, new cluster readers, cluster mutation, credentials in logs or plaintext persistence. No new infrastructure. A catalog request carries no Kubernetes data.
- Limit profiles to 32, names to 80 characters, model IDs to 256 characters, endpoint URLs to 2,048 bytes and credentials to 8 KiB. Reject control characters, whitespace in model IDs and invalid header values.
- Use a 15 second total deadline, at most 5 pages, 4 MiB decoded across pages and 1,000 distinct models per lookup. Never retry automatically, follow redirects, change destination or choose a replacement model.
- Keep existing navigation, colour tokens and layout. Conversation switching is a future consumer of the resolution contract. Preserve the current unavailable state. No prompt composer or simulated results.
- Use root-relative paths and commands. Check the pinned tools and prerequisites in [local development](../../engineering/local-development.html). Run `npm ci` if dependencies are missing. Ensure the Helm worker and embedded frontend exist with `sh scripts/build-helm-renderer.sh` and `npm run build` before testing packages that embed them. Use repository source descriptions from the first edit.

## Review Focus

- An edited base, port, path, auth mode or metadata file must never send the previous key to another endpoint (Tasks 1–3).
- A crash between Keychain and file operations must retain the last committed profile and reclaim only its unreferenced items (Task 2).
- A late catalog response after dialog closure, key change or cancellation must not populate a different profile (Tasks 3–5).
- Two identically named contexts or a removed source must not inherit an explicit permission by accident or trap the last key (Tasks 1, 4, 6).
- A user can save a manual model after a failed list call. Changing defaults cannot enable disabled clusters or reroute pinned ones (Tasks 5–7).

---

## Task 1 · Profile policy and assignment resolution

**Files:** Create `internal/ai/profile.go`, `endpoint.go`, `routing.go`, `profile_test.go` and `routing_test.go` in the same package. Add `internal/ai/README.md` describing ownership and dependency direction.

**Interfaces:** Define `Provider` values `claude|openai|openrouter`, `Auth` values `apiKey|bearer`, `Endpoint{Provider, BaseURL, Auth}`, `Profile{ID, Revision, Name, Endpoint, Model}`, `Target{SourceID, SnapshotID, Context}` and native `Identity{Target, Fingerprint}`. Use opaque strings for IDs and revisions. `Assignment` stores source, context, fingerprint, mode (`inherit|profile|disabled`) and optional profile ID. `Config` holds a revision, default ID, profiles and assignments. `Resolution` contains only the spec's safe routing fields and status.

- [x] Write table tests first. Include these assertions using local fixture helpers and the same typed inputs as production.

- `TestNormalizeProfile` expects the next generated name after Claude and claude 2 to be Claude 3.
- `TestProfileBounds` rejects profile 33 and permits editing profile 32.
- `TestEndpoint` checks the gateway prefix and suffix.

```go
got, err := CatalogURL(Endpoint{Provider: "claude", BaseURL: "https://gateway.invalid/team/", Auth: "bearer"})
if err != nil || got != "https://gateway.invalid/team/v1/models" { t.Fatal("unexpected catalog URL") }
```

- `TestIdentityReview` expects review for a changed fingerprint, even on saved inheritance.
- `TestRouting` expects an unavailable result for a missing pin despite a valid default.

- [x] Run `go test ./internal/ai -run 'Profile|Endpoint|Routing|Identity'`. Confirm the missing policy fails the tests.
- [x] Implement `NormalizeProfile(p Profile, existing []Profile) (Profile, error)`, `CatalogURL(e Endpoint) (string, error)` and `Resolve(c Config, id Identity) Resolution`. Match the spec table exactly. Lowercase scheme and host, preserve path prefix and nondefault port, reject secrets in URI components, encoded separators, backslashes, traversal and full catalog URLs. Only official authentication at the default destination. Compare canonical endpoint tuples. Do not accept a credential as a URL or interpolate model IDs into paths.
- [x] Add tests for both sides of every limit, duplicate explicit names, controls, whitespace, default ports, malformed URLs and missing default. Exercise duplicate context names across sources, untouched inheritance, disabled, stale and unavailable identities, pinned profile surviving default change, refresh with matching fingerprint and returning to explicit inheritance. Validate profile references and reject invalid mode combinations. Never bind by active tab.
- [x] Run `go test ./internal/ai` and confirm PASS. Commit **feat: phase2a1-task1 define AI profile and routing policy**.

## Task 2 · Durable configuration and macOS credentials

**Files:** Create `internal/ai/{store,vault,service,keychain_darwin,keychain_stub}.go`, `internal/ai/keychain_darwin.m` and `internal/ai/{store,service,keychain_darwin}_test.go`. Follow the native bridge pattern in `internal/desktop/source_grant_darwin.go` without importing desktop.

**Interfaces:** Consume Task 1. Define native `Vault` methods `Put(ref string, item Credential) error`, `Get(ref string) (Credential, error)`, `Delete(ref string) error`. Credential binds a secret to installation, profile ID, reference and exact Endpoint. The file stores private references separately from public Profile values. `Open(path string, vault Vault) (*Service, error)`, `(*Service).Snapshot() (Config, error)`, `(*Service).Apply(change Change, guard IdentityGuard) (Config, error)` where `type IdentityGuard func(commit func([]Identity) error) error` supplies the current identities only during a source-dependent commit. Change carries expected revision, action, relevant target/profile ID, draft fields and optional replacement secret. No secret-bearing type may be returned.

Use `Change{ExpectedRevision, SourceRevision, Action, ProfileID, Draft, Target, Mode}`. Draft is present only for save and contains optional name, Endpoint, model ID and optional write-only replacement key. Distinguish omitted generated names from explicitly empty names. A missing profile ID on save means create. A zero Target is valid only for non-assignment actions. For disableUnavailable match the prior source and context, without requiring an active snapshot. Validate action-specific fields and reject conflicting inputs.

- [x] Write failure-injection tests with a temporary directory and fake vault. Assert `TestRotateRollback` keeps the old key after a failed metadata rename, `TestRecovery` survives restart at each transition, `TestTamperedBase` refuses retrieval, and `TestStaleWriter` rejects the older of two independently loaded revisions.
- [x] Run `go test ./internal/ai -run 'Rotate|Recovery|Tampered|StaleWriter'` and confirm RED for missing storage behavior.
- [x] Persist version 1 in `kubesift/ai-profiles.json` below the user configuration directory. Use private directory and file modes, strict bounded JSON, unique IDs, same-directory temporary file and atomic rename. Serialize the read-compare-write sequence across instances with a local file lock. Reload the revision under lock. Fail closed on corruption, mismatched references, duplicate assignments and unavailable configuration directory. A genuinely new installation starts empty. Never reset an existing broken file during startup.
- [x] Implement `save|makeDefault|remove|assign|disableUnavailable`. First save sets default. Preserve keys on name/model edits. Require a fresh secret for a changed endpoint tuple. Block removal while pinned even to missing sources. Enforce default replacement, last-profile removal and disabled-record retention natively. For assignments match the exact current source, context and snapshot. Persist the native fingerprint. Reject arbitrary client-supplied identity, revision, vault reference or absent target.
- [x] Before vault insertion journal the fresh reference and ownership in the private file. Insert the bound item, atomically commit the new state with retired references pending, then clean up. On restart compare journal entries to the committed live references before deletion. Treat missing retired items as cleaned. Retain failures for retry and show a safe warning. Never report a committed save as failed just because retirement is pending. Test malformed journals, cross-profile collisions, unavailable vault, denied deletion and crash during removal.
- [x] Implement the macOS vault using [Security framework generic passwords](https://developer.apple.com/documentation/security/ksecclassgenericpassword) with exact service and account queries, no synchronization, distinct distribution and test namespaces, and no shell commands. Keep blocking work off the UI thread. Guard native files with Darwin and cgo constraints, provide an unavailable stub for other builds. Use a test-only unique namespace for `TestKeychainRoundTrip` gated by `KUBESIFT_TEST_AI_KEYCHAIN=1`, checking put, read, restart, replacement, exact delete and cleanup. Never enumerate or delete unrelated items.
- [x] Run `go test -race ./internal/ai`, `CGO_ENABLED=0 go test -tags purego ./internal/ai` and on macOS `KUBESIFT_TEST_AI_KEYCHAIN=1 go test -count=1 -v ./internal/ai -run TestKeychainRoundTrip`. Verify the latter ran and left no fixture. Commit **feat: phase2a1-task2 persist profiles with bound Keychain credentials**.

## Task 3 · Explicit, bounded model discovery

**Files:** Create `internal/ai/{catalog,discovery}.go` and `internal/ai/{catalog,discovery}_test.go`. Extend `internal/ai/service.go`.

**Interfaces:** `(*Service).Discover(ctx context.Context, q DiscoveryRequest) (Catalog, error)` consumes an expected revision, optional saved ID, endpoint, optional draft secret and explicit confirmed destination tuple. `Catalog` returns plain `Model{ID, Name}` entries and a truncated flag. Use an injectable HTTP transport and clock/deadline for deterministic tests. No user-supplied URL beyond the validated base.

Use `DiscoveryRequest{ExpectedRevision, ProfileID, Endpoint, DraftKey, ConfirmedEndpoint}`. A saved-key lookup requires an existing ID and the exact persisted tuple. A draft lookup uses only DraftKey, including during replacement. Never fall back to the saved key on failure. Treat ConfirmedEndpoint as optional only for the provider's official destination. Keep the key out of URLs, logs, test failure messages and result types.

- [x] Write a counting synthetic transport, including sentinel secrets and hostile responses. Assert the following request expectations against captured requests without printing header values.

```go
cases := []struct{ name, path, header string }{
    {"ClaudeCatalog", "/v1/models", "x-api-key"},
    {"OpenAIList", "/v1/models", "Authorization"},
    {"RouterList", "/api/v1/models/user", "Authorization"},
    {"Gateway", "/team/v1/models", "Authorization"},
}
```

  Assert GET, exactly one credential header, Bearer scheme for Authorization and `anthropic-version: 2023-06-01` for Claude. Assert no gateway contact before tuple confirmation. In `TestRedirect`, a 307 to a second origin produces zero requests there.

- [x] Run `go test ./internal/ai -run 'Catalog|OpenAIList|RouterList|Gateway|Redirect'` and verify RED.
- [x] Implement one bounded GET pipeline. Parse `data[].id` plus optional Claude `display_name` or OpenRouter `name`. Follow Claude `has_more` with a bounded nonrepeating `last_id` as `after_id` on the same path. Treat the other two catalogs as single responses. Enforce aggregate decoded limits before allocation, close every body and reject redirects even within an origin. Use system TLS trust and no cookies. A custom base requires fresh explicit consent for its provider, canonical destination and auth before contact. Reject a saved key reference on any tuple mismatch before transport.
- [x] Validate all output strings, exclude credential echoes, ignore invalid records, deduplicate by exact ID and signal partial results. Map 401, 403, 404/405, 429, malformed response, offline, deadline and cancellation to stable safe outcomes. Distinguish a valid empty catalog. Test repeated cursors, oversized decoded data, hostile HTML, error/URL leakage, delayed bodies and every global bound. Reject superseded draft results. No retries or generation calls.
- [x] Run `go test -race ./internal/ai`. Verify zero dispatch for invalid destinations, locked keys and stale profiles. Commit **feat: phase2a1-task3 discover models through bounded provider catalogs**.

## Task 4 · Source identity and desktop service

**Files:** Extend `internal/sources/registry.go`, `registry_test.go`, `internal/explorer/coordinator.go`, `coordinator_test.go` and `internal/desktop/app.go`. Create `internal/desktop/ai.go`, `ai_test.go`. Regenerate `frontend/bindings/`.

**Interfaces:** Add native `sources.ContextIdentity{SourceID, SnapshotID, Context, Fingerprint}` and `WithContextIdentities(fn func([]ContextIdentity) error) error` on Registry and Coordinator. Map these to Task 1 identities in desktop. Register `AIService` with `GetAISettings() (AIView, error)`, `ApplyAIChange(change ai.Change) (AIView, error)`, `DiscoverAIModels(requestID string, q ai.DiscoveryRequest) (ai.Catalog, error)` and `CancelAIDiscovery(requestID string) error`. AIView returns the revision, safe profiles, default ID, current rows (target, mode, pinned ID, resolution), unavailable bindings, warnings and an opaque source revision. Include that source revision on changes that depend on the impact list. Request inputs and response types stay separate.

Define the native view projection in `internal/desktop/ai.go`. Include the effective endpoint, provider, model, revision and binding origin for resolved rows. Distinguish disabled, no default, invalid pin, review required and unavailable source. Use vault metadata only for key presence when accessible without reading the value or prompting. Surface locked, missing or invalid credentials on explicit use and offer retry or replacement. No implicit Keychain prompt on launch or cluster browsing.

- [x] Write `TestContextIdentities`, `TestAssignmentRace`, `TestAIViewPrivacy` and `TestCancelAIDiscovery`. Assert a source reload racing Save either follows a committed assignment with review required or rejects the stale write. The serialized view must omit fingerprint, vault references, raw errors and sentinels. Duplicate request IDs cannot cancel unrelated calls.
- [x] Run `go test ./internal/sources ./internal/explorer ./internal/desktop -run 'ContextIdentities|AssignmentRace|AIViewPrivacy|CancelAIDiscovery'`. Confirm RED.
- [x] Read existing enabled, valid snapshots under the registry lock via `Snapshot.LabelIdentity`, with coordinator lock acquired first. Use `ExplorerService.get()` to reach that same coordinator. No second registry, connection attempt or kubeconfig reparse. Use the callback only for local snapshot capture or the final compare-and-commit of source-dependent metadata. Never wait on network, Keychain, UI or a second inverse lock while holding source locks. Stage credential work outside the callback and recheck config and source revisions before commit. Adapt the registry callback to Task 2's IdentityGuard for that recheck. Never call back into the service from the guard. Derive the opaque source revision from sorted source/snapshot IDs.
- [x] Expose only public views and stable safe error messages. A registry failure must preserve restrictions and existing source recovery controls. Keep appearance, connection and AI configuration failures isolated. Add native per-request cancellation, supersession and a shutdown hook in `OnShutdown`. Bound active discovery to one dialog. Retire IDs and close pending work on every path, including cancel-before-start. Do not expose initialization, shutdown or vault access as bridge methods.
- [x] Run `wails3 task bindings` twice, confirm an identical generated tree on the second run, inspect the generated service and types and investigate unrelated changes. Run `go test -race ./internal/ai ./internal/sources ./internal/explorer ./internal/desktop` and `npm run typecheck`. Expect success. Commit **feat: phase2a1-task4 expose safe source-bound AI configuration**.

## Task 5 · Profile editor and model picker

**Files:** Create `frontend/src/ai/api.ts`, `useAISettings.ts`, `frontend/src/settings/AIProvidersSettings.tsx`, `AIProfileDialog.tsx`, `AIModelPicker.tsx` and `AIProvidersSettings.test.tsx` alongside that dialog. Modify `frontend/src/App.tsx`, `settings/SettingsPage.tsx` and `styles.css` under `frontend/src/`.

**Interfaces:** Wrap generated AIService in `api.ts`. Expose `useAISettings(sources: SourceResult[])` once at App level. Its inferred `AIController` supplies view, loading/error, refresh, apply, discover and cancel. Reuse the generated types. Draft credential state belongs only to the mounted dialog. Pass `controller: AIController` to AIProvidersSettings and, later, ClusterAssignments.

- [x] Mount with happy-dom and the React pattern in `connections/ConnectionControls.test.tsx`. Write `first profile saves only after explicit selection`, `manual gateway works after listing denied`, `stale discovery cannot replace the next draft` and `endpoint change never reuses a key`. Assert these behaviors at the indicated points with a mocked bridge.

```ts
expect(discover).not.toHaveBeenCalled() // after paste
expect(discover).toHaveBeenCalledTimes(1) // after opening Model and filtering locally
expect(save.disabled).toBe(false) // after manual entry despite a catalog error
expect(cancel).toHaveBeenCalledWith(requestID) // after closing an in-flight dialog
expect(host.textContent).not.toContain(sentinel)
```

- [x] Run `npm test -- AIProvidersSettings` and confirm RED.
- [x] Insert an AI settings slot before Appearance without moving the existing source, Helm or trust controls. Match the reference and use the existing component styles. Show the first-save behavior, generated name, profile list, model, default, endpoint host, edit, removal, cleanup warnings and Make default. Preview inherited and explicitly affected clusters before default or destination changes, including unavailable saved bindings. Refresh and require new confirmation on a stale impact list. Block double submits and preserve a recoverable draft.
- [x] Implement masked entry and Replace, keyboard-accessible search and manual entry, clear actions, Refresh and collapsed Advanced settings. Preselect provider auth for the official endpoint. Show the resolved custom destination and auth choice before contact. Bind confirmation to that tuple. Revoke it and wipe pending credentials and model results on provider/base/auth changes. A credential replacement cancels previous discovery. Keep successful selection and manual text distinct from verified inference. Never show a connected badge.
- [x] Use fresh request IDs and a monotonically increasing local generation. Cancel on supersession, close, unmount or leaving Settings. Ignore out-of-order completions, even after reopening. Handle rate limits, invalid/locked keys, access denial, unavailable list, empty/truncated results, timeout, offline and malformed responses with retry or manual ID entry. Use text rendering only. Test keyboard focus return, Escape, updating name/model without resubmitting a secret, removal guards and unchanged appearance preferences.
- [x] Run `npm test -- AIProvidersSettings`, `npm run lint` and `npm run typecheck`. Expect PASS. Commit **feat: phase2a1-task5 add provider settings and model selection**.

## Task 6 · Shared cluster assignments and Ask AI entry

**Files:** Create `frontend/src/settings/ClusterAssignments.tsx`, `ClusterAssignments.test.tsx` and `frontend/src/ai/InvestigationPanel.test.tsx`. Modify `frontend/src/{App.tsx,styles.css,connections/ClusterList.tsx,ai/InvestigationPanel.tsx,ai/useAISettings.ts}`.

**Interfaces:** Consume Task 5's controller. Use `onAISettings(entry: CatalogEntry): void` on ClusterList, a shared selector for inline and dialog editing, and `onSettings(): void` on InvestigationPanel. Use explicit target IDs and snapshot, never display names as keys.

- [x] Write mounted `assignments share one revision`, `shortcut never connects`, `changed identity requires review`, `unavailable pin can be disabled` and `Ask AI opens provider settings without discovery`. Assert `expect(onSelect).not.toHaveBeenCalled()` after mouse and keyboard shortcut activation. Assert a failed write retains the prior visible assignment and reports an inline error. Simulate a delayed older source refresh.
- [x] Run `npm test -- ClusterAssignments InvestigationPanel` and confirm RED.
- [x] Render searchable assignments before Appearance with 25 rows per page, source disambiguation, effective profile/model, review action and disabled or unavailable reasons. Persist deliberate inheritance. Confirm disable for an absent pin, retain its identity and disallow re-enabling until current. Include an unavailable group only when applicable. Invalidate stale selection on source changes. Refresh both views from the committed result.
- [x] Preserve each cluster's existing connection button. Put the AI shortcut beside it without nesting buttons. Opening, cancelling and saving must preserve active connections and search. Keep the existing right-side panel and focus handling. Link to provider settings, with accurate messaging that investigation is unavailable. Test no-target, duplicate names, mixed disabled/pinned/inherited clusters, list search, pagination, and zero provider calls on navigation.
- [x] Run `npm test -- ClusterAssignments InvestigationPanel AIProvidersSettings`, `npm run lint` and `npm run typecheck`. Expect PASS. Commit **feat: phase2a1-task6 share cluster AI assignments across the workspace**.

## Task 7 · Packaged acceptance, evidence and integration

**Files:** Create `docs/superpowers/validation/phase-2a1.html`. Update `docs/superpowers/validation/index.html`, `docs/product/feature-matrix.html`, this plan and `.superpowers/sdd/status.md`. Reconcile any implementation differences with the approved owners. Do not mark future AI capabilities shipped.

- [x] Run `wails3 task bindings`, `npm run build`, `scripts/check.sh`, `go test -race ./internal/ai ./internal/sources ./internal/explorer ./internal/desktop`, `go test -tags macappstore ./internal/ai ./internal/desktop` and `wails3 task package`. Expect all checks green, stable bindings and a locally signed `bin/kubesift.app`. Verify with `codesign --verify --deep --strict bin/kubesift.app`. Record exact versions and failures. A tagged compilation alone does not prove sandbox behavior.
- [x] Exercise the packaged desktop via computer use with isolated configuration, synthetic source entries and disposable test keys. Stay disconnected. Verify initial add, manual model, relaunch persistence, Replace, Edit, Make default, pin, disable, stale review, unavailable-source cleanup and removal. Check both themes, narrow layout, keyboard flow, macOS Settings menu, unchanged cluster navigation and Ask AI link. Avoid contacting real providers. For packaged discovery use a controlled HTTPS fixture with test-only trust in an isolated test build, or report that path separately as unverified. Never relax production TLS or change system trust.
- [x] Repeat credential persistence, discovery cancellation and cleanup under a locally sandboxed build using `macappstore` and the existing `build/darwin/AppStore.entitlements`. Verify actual entitlements and record the signing context. Do not invoke release signing, upload or alter production entitlements. Distinguish unavailable hardware, Keychain or signing checks from passing ones. Inspect synthetic sentinel exposure across bridge outputs, saved metadata, logs, diagnostics and test artifacts. Remove only recorded test items and verify absence.
- [x] Record the coverage matrix by provider and build, limits, failures and cleanup in the report. Keep private paths, secrets and raw outputs out of tracked evidence. Run `python3 scripts/check-docs.py`, `python3 scripts/source-descriptions.py check` and `git diff --check`. Commit **docs: phase2a1-task7 record desktop and provider verification**.
- [ ] Apply the [independent PR review gate](../../engineering/gitworkflow.md#independent-pr-review) once to the complete candidate using a fresh reviewer and the repository code-review skill. Fix verified blockers, rerun affected checks and request targeted rechecks from the same reviewer. Include evidence changes in final coverage.
- [ ] Follow the ready PR and squash merge workflow into develop when applicable gates pass. Verify actual merge, record PR, reviewed head, merge SHA and remaining limitations in the checkpoint. Leave genuinely blocked checks open and report them. No release, main merge, subscription work or next phase.
