# Phase 2A.4 · Sift Operator in Ask AI

17 December 2026 · Proposed design for review · [Roadmap](../../roadmap/roadmap.html#phase-2a4) · [Role map](../../architecture/ai/index.html#roles) · [Review workflow](../../ux/workflows.html#ai-approval)

## What changes for the engineer

Ask Sift to diagnose a problem and fix it in the same conversation. The selected model explains its approach before the first change. The engineer reviews one concrete operation at a time. Sift checks the effect, updates the remaining plan and proceeds until it needs another decision or reaches a limit. The engineer can interrupt the work at any point.

The two selected product decisions are full coverage of the application's applicable native operations and a visible, adaptive plan with individual approval for every change. The PR boundaries, review entry point, budget behavior and excerpt limits below are proposed defaults for review.

## A conversation in shop

The engineer asks “Checkout cannot reach Redis. Investigate and fix it.” Sift Investigator checks the available service, workload and event evidence. If it cannot determine the correct endpoint, it asks. ConfigMap contents stay local. For this example the engineer has confirmed the intended Service and which setting the Deployment reads at startup.

```text
Sift Operator                                  dev-local-a · shop
Checkout uses a setting read at startup.

1   Review needed    Update ConfigMap redis-config
2   Planned          Restart Deployment checkout
3   Planned          Check rollout and connectivity

Step 1    Review REDIS_HOST in the local editor
          [Review change]  [Reject]                     [Stop]
```

**Review change** opens the native editor on the exact ConfigMap. The engineer can supply missing information locally, compare the diff and confirm there. Sift reports acceptance, checks the setting locally and proposes the restart with its own fresh review. If the local editor already contains a draft, preserve it and let the engineer resolve it first.

If the Deployment already rolled out with the correct configuration, Sift can skip the restart and say why. If Pods are ready but the app's Redis connection is unobserved, the final answer says so. No automatic shell probe runs. The example illustrates one possible path. The model chooses the diagnostic steps.

## Approaches

| Decision | A | B | C · Selected |
| --- | --- | --- | --- |
| Available actions | Scale, restart and rollback. Small surface, limited fixes. | Add YAML workflows. Covers configuration problems but leaves platform work manual. | Use all applicable native reviews. More integrations, with the same safeguards as manual operations. |
| Following a plan | Stop after one action. Requires repeated prompts. | Continue one proposal at a time. The engineer sees only the next step. | Show the intended sequence up front. Check each result and explain revisions. The engineer knows what comes next and can intervene. |

Keep the [single conversation and provider contracts](2026-12-16-phase-2a3-1-unified-agent-design.md). Sift Operator is a role in the current turn. It shares the active model, scope, thread and remaining budget with Sift Investigator. Avoid a separate agent process, new mode picker, extra classification request or fixed troubleshooting recipes.

## From intent to one native review

1. **Explain or investigate.** “How do I fix this?” can produce advice. “Fix it” or a specific instruction can produce a plan. Ask for clarification when the target or desired outcome is ambiguous. General, reads-off and text-only conversations can explain manual steps. They cannot dispatch actions.
2. **Propose.** Extend the current tool registry with a native proposal capability. The model supplies the goal, bounded ordered summaries, current step, reason, target reference, supported operation and proposed inputs. Only the current step has actionable inputs. A proposed plan is inert. Display Sift Operator when the controller accepts a valid proposal. Keep any preceding investigation and citations visible.
3. **Review.** The engineer opens **Review change**. Resolve the exact target using the pinned connection and current native evidence. Open the existing operation flow with validated suggestions. The engineer sees the real target, impact, warnings, diff and preview as applicable. Editing an input replaces the preview. Show required local fields in the native flow. Chat never collects credentials. Cancelling the review leaves the plan paused and discards the pending preview.
4. **Confirm once.** The existing native confirmation is the only execution decision. Preserve typed acknowledgements and all native checks. Never treat model output, a chat “yes”, a read grant, excerpt consent or the displayed sequence as approval. Keep the token and execution path outside the model tools. Bind this review to its originating thread, run, step and plan revision as well as the [native approval checks](../../security/security-model.html#ai-actions). Recheck before submission. Consume the matching review once.
5. **Observe and continue.** Link the native result to the original step. Sift automatically checks the effect using permitted fresh evidence, explains gaps and advances only when the next step's prerequisites are established. Present a revised plan before any new change. Retain completed steps and identify skipped or superseded steps with a reason. Never prepare a later step against an earlier snapshot.

## Contracts for the controller

Use the existing Go conversation controller, provider adapters and native operation services. The bridge carries explicit user decisions and bounded view data. No new Kubernetes client, Helm runner, provider credentials or provider-specific approval format is needed.

- The model can request a proposal, an excerpt or existing reads. Accept only complete, screened, schema-valid calls. A proposal or excerpt request occupies a round by itself. Reject duplicate, malformed, over-budget or mixed decision batches before any dispatch. Preserve serial execution of valid read batches. Unsupported capabilities return a clear gap.
- Validate operation names and inputs against the available native actions and the actual target. Resolve existing identities locally, including API, kind, scope, name and UID. New objects use the explicit creation route. Never take an arbitrary route, connection, credential, review token, confirmation text or execution instruction from the model. No direct model tool can submit a write.
- Show one decision at a time per run. The native service owns eligibility, preview, target locks, preconditions, cancellation and results. The same review cannot be confirmed through two layouts or through a different operation entry point. A grant to inspect a different namespace cannot enlarge the action scope. For a different target scope, ask the engineer to select it explicitly and start a fresh turn.
- Route sanitized outcomes back through the existing adapters only while the run is eligible. Include the action category, allowed identity, state, safe reason and current evidence references. Keep operation IDs, raw errors, diffs, YAML, Helm inputs, private field values, tokens and detailed results local. Model text and returned data are untrusted. Only native events can render an approval control or a successful operation status.

## Three independently usable increments

| PR | Native coverage | What the engineer can verify |
| --- | --- | --- |
| **2A.4-1 · Workload fixes** | Shared plan, review, result and continuation flow. Scale, restart, retained revision rollback and delete for each action's supported workloads. | Compare desired and observed replicas. Check revision or restart marker separately from rollout readiness. Check deletion against the original UID and distinguish termination, disappearance, replacement and denied access. |
| **2A.4-2 · Configuration and diagnostics** | Edit YAML, named create and existing-resource apply for built-in and discovered APIs where supported. Add separately reviewed log and event excerpts. | Check accepted identity, intended fields and ownership locally. Verify the effect on dependent workloads separately. Exercise the Redis example and refusal to share an excerpt. |
| **2A.4-3 · Platform operations** | Node cordon, uncordon and drain. Helm install, upgrade, rollback and uninstall. OpenShift project request and deletion, Route create/edit/delete, start/rebuild/cancel Build, install Operator, approve InstallPlan, remove Subscription and remove CSV where supported. | Check scheduling and remaining Pods, release revision/status and workload health, or the relevant OpenShift object's identity and observed state. Show partial progress, blockers and gaps specific to the operation. |

Each PR depends on the previous one. Expose only actions that have an integrated native review and outcome path. Preserve the [capability inventory](../../product/feature-matrix.html) and the existing per-action restrictions. Keep unavailable actions explainable. Never use a generic edit to evade a blocked dedicated operation.

### Inputs and side effects

- For a configuration change, the model may suggest a bounded field change or a new desired manifest from permitted information. Apply suggestions to a local draft. Never echo the live object or local edits to the model. Keep [Edit, Create and Apply](../../ux/workflows.html#manifest-workflows) distinct. A field-ownership conflict requires the existing explicit decision. No automatic takeover. Keep Secret values entirely in the explicit local workflow.
- A single approved native operation can have multiple effects. A drain may evict several Pods. A Helm upgrade can run hooks. Display the existing impact and limitations before confirmation. Keep the operation's original unit of approval. Separate operations such as uncordoning a node, rolling back a release or removing a CSV need separate reviews.
- Preserve local source selection, chart credentials and values, revision selection, OpenShift project identity and stronger production confirmations. The model can suggest a chart or revision. Only locally resolved, reviewed inputs reach the native service. Never fetch an arbitrary model-provided URL.

### When a dedicated operation exists

Keep manual editing outside Ask AI unchanged. For Sift drafts, Go checks the proposed change and the final local diff, including edits made in the review. Apply the following routing before issuing a confirmation.

- Use Scale for replica changes on supported existing controllers, including scale to zero with its typed confirmation. Use Restart for its template marker, the rollback review for restoration from a retained revision and the dedicated Delete flow for removal. Ordinary image, resource limit and other template edits stay in the editor. Creating a workload with an initial replica count is Create.
- Use node actions for scheduling and eviction, Helm for release changes, and the dedicated OpenShift operations for the project, Route, Build and Operator lifecycle actions listed above. Reserve their action fields such as Node scheduling, Build cancellation and InstallPlan approval. Never write release records or emulate a missing lifecycle operation through a configuration draft.
- If one draft mixes dedicated changes with other fields, preserve it locally and explain the required split. Require a revised plan and separate reviews, refreshing the object between changes. Do not silently drop fields. If the dedicated operation is unavailable or blocked, report that gap.

## Outcomes and interruptions

Keep the request result distinct from observed effect. The controller records the native result even if a later model request fails. Verification uses bounded fresh reads and cites their source and time. A controller accepting new settings cannot prove application recovery.

| Event | What Sift does |
| --- | --- |
| Accepted | Show what was submitted. Report whether the requested effect was observed, still pending, contradicted or unverifiable. Skip unnecessary changes when the goal is already met. |
| Rejected by the engineer | Discard the pending review and pause the plan. Allow further investigation. Do not propose the rejected action again in this run. |
| Stale, changed or expired preview | Invalidate the review. Refresh identity and the relevant evidence, explain any difference and require a new review. Never adopt a replacement UID silently. |
| Definite failure | Show the safe reason. Investigate within existing limits. A different remedy requires a visible revision and new approval. No automatic rollback. |
| Uncertain submission or partial completion | Block dependent actions. Inspect the original result and allowed evidence without repeating the write. Preserve uncertainty even if the desired state appears later. Require a deliberate new request for any further change. |
| Stop, chat deletion or lost binding | Discard pending decisions and stop new Sift dispatches. An accepted submission may still have effects. Show its native status in Results. Keep supported native cancellation, such as Cancel drain, explicit and separate. Discard late chat events. |

The plan stays with its original thread while the engineer navigates. Return to the original workspace to review an action. Switching the bound target, losing access or changing provider configuration cannot move the proposal to another run. Close or quit uses existing native cleanup. Never restore pending approvals after restart.

### What allows the next step

Go checks that the approved operation completed and whether the intended effect on the exact target was observed. For local edits, compare against the final confirmed input, even when the engineer changed the model's suggestion. Return only a safe result such as “reviewed setting observed” and whether the proposed input changed. The model decides what the evidence means for the incident and revises the remaining plan. No hardcoded diagnosis or general dependency engine is needed.

A denied check, a mismatch or an unknown effect pauses dependent changes. Permit in-scope reads to clarify the gap. If the effect cannot be established, ask the engineer for new direction. If local edits changed the goal, explain the change without revealing the value and ask before assuming the original next step still applies.

If an approved change removes the selected identity, the original native result can still show a local observation such as “original Pod absent” or “replaced” using the captured route and UID. Stop the live turn on loss of the pinned identity. Do not send further provider requests or attach a replacement object. Offer a fresh turn on a deliberately selected target. If the pinned identity remains valid, for example a Deployment during a Pod replacement, normal scoped verification continues.

### Limits and continuation

Keep the [selected depth limits](2026-12-15-phase-2a3-read-only-agent-design.md#investigation-depth), including decision time. Count each proposal, requested excerpt, verification read and denial against the tool limit, and each provider round against its own limit. A native review and its submitted work follow native limits. Neither role changes nor plan revisions reset a budget.

When a turn ends, discard unconfirmed reviews. A submitted operation keeps its native lifetime. For example, a ten-minute drain can outlast a two-minute Quick turn. Its progress remains available in Results. Offer **Continue** in the original chat once further checking is possible. Show the scope and next turn's limits. Revalidate the binding and start a fresh bounded turn only on the engineer's request. Inspect the existing result first. Never resubmit the previous operation. If identity or the result cannot be established, say what remains unknown.

Keep plan details in bounded session memory. Follow [thread memory rules](../../security/security-model.html#ai-memory). Exclude turns with approvals or separately shared material from automatic replay, including their final answers. Continue uses local step state to request fresh checks. It never reuses an approval, evidence identifier, raw tool result or previous excerpt.

After an ordinary timeout, **Continue** can propose the remaining steps only after fresh evidence establishes the prerequisite and the same binding is valid. After an uncertain submission or partial completion, **Continue** is read-only. New changes require a fresh instruction. Rejection and Stop end automatic continuation. Never resume a rejected change through Retry.

## Independent excerpt review

The model can request a specific log or event excerpt during an investigation, including one with no fixes. Use the [excerpt consent rules](../../security/security-model.html#ai-excerpts). Offer the engineer a bounded selection from the local snapshot. Proposed initial cap per selection is 20 lines and 4 KiB of UTF-8, whichever is reached first. Screen the source before slicing and recheck the exact final submission. Make any truncation visible.

Show where the text comes from, the target, the exact redacted text, model and destination. **Share for this run** explains that the same text may appear again in subsequent requests in that run. **Decline** continues with permitted metadata and prevents repeat requests for that excerpt. Redaction failure blocks transmission. Changing the content, selection or destination voids the decision. A new run needs new consent. Keep raw text, approved snippets and any echo out of ordinary replay, logs and diagnostics. No action approval grants sharing rights.

## Limits of this phase

No general command execution, container exec, cloud CLI access, port forwarding, arbitrary HTTP tools, external MCP execution, persistent monitoring or unattended remediation. No changes to provider setup or Keychain storage. Keep the existing permission boundaries for [Helm](../../security/security-model.html#helm-management), [configuration](../../security/security-model.html#configuration-read-boundary) and [cluster evidence](../../security/security-model.html#ai-investigation). Follow the [roadmap](../../roadmap/roadmap.html#ai-follow-ups) for later extensions.

## Evidence required for the plan

- Demonstrate a revised multi-step plan in both chat layouts. Include a skipped step, rejection followed by more investigation, a second approval and a correct partial answer when the incident is unresolved.
- Exercise all three adapters with synthetic requests. Inspect every outbound step. Prove that forged approval text, hostile evidence, mixed calls, duplicate confirmation, stale identity, wrong cluster, revoked access and a second thread cannot trigger an unapproved operation. Include a lost response and verify the native operation ran at most once.
- Exercise each operation family through its existing review and outcome checks. Cover acceptance without readiness, partial drain, interrupted Helm work, a declined excerpt, redaction failures, stale consent, deadline expiry and both forms of Continue.
- Verify a mixed edit that scales to zero, a locally changed setting, denied verification and deletion of the selected Pod. Test that native actions started outside chat still work.
- Follow [agent verification](../../engineering/engineering.html#agent-verification) and [local cluster restrictions](../../engineering/local-development.html). Use synthetic fixtures and explicit permitted kind contexts only. Distinguish simulated providers, API-server behavior and packaged desktop evidence. Simulated OpenShift behavior cannot establish live acceptance. Preserve the [previous validation gaps](../validation/phase-2a3-1.html).

The implementation plan can choose internal types, component boundaries, fixture identifiers and test order. Reuse native service contracts wherever possible. Each PR needs its own acceptance evidence and independent review under the [Git workflow](../../engineering/gitworkflow.md#independent-pr-review).
