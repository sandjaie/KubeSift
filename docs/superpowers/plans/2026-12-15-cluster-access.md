# Cluster access and settings implementation plan

Use Superpowers executing-plans and test-driven-development in the existing Phase 2A.3 branch. Follow the [approved design](../specs/2026-12-15-cluster-access-design.md).

## Global Constraints

Keep the existing Clusters page and navigation. Preserve identity and approval boundaries. Use only synthetic files, fake tokens and provider fixtures. Keep the user’s desktop undisturbed. No live AI or AKS calls.

## Review Focus

Check stale snapshots, duplicate paths, conflicting assignments, explicit model selection, and focus or navigation that could accidentally connect.

### Task 1 · Identify the default file

**Files** · internal/config/kubeconfig.go, internal/sources/registry.go and registry_test.go.
**Interfaces** · Report a duplicate of a single default file from List. Keep independently managed sources and snapshots intact.

- [x] Reproduce adding a symlink to the default and loading an existing duplicate. Cover multiple paths and disabled sources.
- [x] Compare effective paths. Verify with go test ./internal/config ./internal/sources ./internal/trust. Commit source detection.

### Task 2 · Store per-cluster model choices

**Files** · internal/ai routing and service, internal/desktop/ai.go, generated bindings.
**Interfaces** · An optional assignment model only on a specific profile affects Resolution.Model. Preserve stale-route rejection.

- [x] Fail a shared-profile isolation test, then implement override validation, persistence, clearing and projection.
- [x] Regenerate bindings and pass go test ./internal/ai ./internal/desktop. Commit routing.

### Task 3 · Centralize cluster controls

**Files** · frontend/src/App.tsx, connections/ClusterList.tsx, settings components, AI controller, styles and tests.
**Interfaces** · One Manage dialog per card uses the existing label and assignment APIs. Use Task 1 duplicate metadata and Task 2 overrides.

- [x] Test View clusters, settings simplification, managing labels and models, and separate connect actions. Exercise duplicate and disabled states.
- [x] Implement the header, card, controls and simplified settings. Verify npm test, lint and typecheck. Commit UI.

### Task 4 · Verify and document

**Files** · UX workflows and mocks, phase evidence and checkpoint.
**Interfaces** · Review the delta with the original whole-branch reviewer. Keep live acceptance open.

- [x] Run scripts/check.sh, race tests, binding stability checks and package checks. Document verification limits and obtain targeted rechecks. Leave live Phase 2A testing to the user.

### Task 5 · Address desktop certificate failures and compact Ask AI

- [x] Verify certificate precedence and sanitized failure reporting with synthetic files. Apply CA selection only to the standard AKS Azure CLI child process.
- [x] Reproduce the Pod screen and Deployment question. Collapse model settings and route Enter to local review on a valid cluster. Test explicit Text only, General chat, stale scope and cancellation.
- [x] Check deployment counts and projected rollout conditions against a controlled reader fixture. Preserve model-directed investigation and separate text-only guidance.
- [ ] Run repository and package checks and request a targeted follow-up for the implementation and planning merge.
