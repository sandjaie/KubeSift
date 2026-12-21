# Sift walkthrough outcomes

Close the remaining gaps from the 33 desktop checks in one corrective PR. Follow the [Operator design](2026-12-17-phase-2a4-sift-operator-design.md), [investigation budgets](../../architecture/ai/agent.html#limits), [chat workflow](../../ux/workflows.html#ai-investigations) and [safeguards](../../security/security-model.html). Preserve the [earlier walkthrough results](../validation/phase-2a5.html#walkthrough-followup).

## Acceptance

- Make a single scale easy to propose for a selected or previously resolved workload. Require an exact reference and a nonnegative integer count. Reject extra fields, mixed calls, unknown references and invalid plans before review. Explain validation failures with fixed, safe reasons. Allow one bounded correction before any decision. No inferred approvals or repeated submissions.
- Show the actual action, count and expected impact before review, even if the model describes an inspection as the current step. Keep advisory steps separate from execution. Native review is authoritative, including local edits and rejection. Never ask twice for an accepted scale. Show acceptance, fresh replica counts and readiness separately. Allow a read-only recheck of pending readiness. Do not assert convergence on incomplete evidence.
- Distinguish Kubernetes routing configuration, Service selector comparisons and endpoint ports from HTTP health. Keep raw labels and addresses local. Flag unsupported traffic claims and preserve gaps.
- Distinguish connection source from namespace and the next question's depth from the running investigation. Preserve the existing reset, retry, approval and session rules. Explain when, why and how to use all three depths in a single linked guide.
- Recheck earlier chat, namespace, narrow layout, evidence, consent, retry and history journeys. Use repository tests, signed isolated macOS workflows, controlled provider responses and explicit local kind targets. Verify the approved change on an owned disposable workload, recheck readiness and clean up. Record failures and unrun checks. No paid evaluation, release, personal profile or new cluster.
