# Phase 2A.3.1 · Sift, the conversational agent in Ask AI

16 December 2026 · Approved design · [Implementation plan](../plans/2026-12-16-phase-2a3-1-unified-agent.md) · [AI architecture](../../architecture/ai/index.html) · [Roadmap](../../roadmap/roadmap.html#phase-2a3-1) · [Decision D16](../../architecture/decisions.html#d16)

**21 December 2026 update.** The [walkthrough follow-up](../plans/2026-12-21-sift-walkthrough.md#follow-up-after-the-packaged-retest) supersedes the optional message preview and oversized-batch behavior below. [Send](../../ux/workflows.html#ai-unified) keeps required reviews. The [current investigation limits](../../architecture/ai/agent.html#limits) allow one bounded correction before action.

## What changes for the engineer

Ask once in the existing sidebar or expanded chat. The selected model can explain a concept, ask for clarification or inspect the connected cluster. The engineer sees what the model can access, what it actually read and how to recover when it cannot proceed. Follow-ups stay in the conversation.

Imagine a conversation on `dev-local-a` with a Pod selected in `shop`.

| Engineer | Expected behavior |
| --- | --- |
| “What does CrashLoopBackOff mean?” | The model can answer immediately. One provider request, zero tool calls. The reply says it used no live evidence. |
| “Why is this one restarting?” | The model can inspect the selected Pod. If a recorded termination reason is OOMKilled, cite its snapshot and time. Explain what is still unknown about memory use. |
| “How do I fix it?” | Use eligible conversation context to resolve “it”. The model can explain options or check fresh limits and metrics before making a claim about current usage. Nothing is changed. |
| “Is it happening in billing too?” | Show the exact additional read before crossing the namespace boundary. Declining keeps the earlier findings and tells the model what remains unknown. |

These are examples for evaluation. The model chooses the path. Keep [cloud-native and DevOps scope](../../product/requirements.html#ai-scope) and bundled KubeSift help in every conversation.

## Why now

The 2A.3 implementation has separate text and investigation paths. The composer can consume Enter without submitting when live scope is missing. The chat controller can reopen a pinned thread while another workspace supplies the current selection. Several errors reduce to the same provider-settings advice. Investigation requests carry the new question and current steps only, and text history skips investigations. These are identifiable gaps. The engineer's specific live failures still need reproduction.

The same provider code currently builds Kubernetes schemas and projects evidence. Stream decoding and the run loop both parse native reads. Adding MCP or approved writes here would duplicate decisions about what may run and what may leave the Mac.

## Approaches

- **A · Patch each path.** Smallest immediate fix for the keyboard and misleading errors. Every later provider and tool must still work through two conversation paths.
- **B · One turn with three responsibilities. Selected.** Reuse the Go services, React panel, settings, Keychain and readers. Move provider translation, conversation decisions and tool handling behind narrow interfaces. More migration work now, one place to enforce each policy later.
- **C · Adopt an agent framework.** A framework could manage an execution loop, but would still need adapters for KubeSift's credentials, connection lifetimes, approvals, evidence and both desktop packages. No dependency change is justified for this scope.

The selected design combines approach B with automatic memory isolated to each thread.

## Sift and its roles

**Ask AI** opens the conversation. **Sift** is the agent. **Sift Investigator** is its read-only role. The selected model provides the reasoning. The same conversation, context, permissions and budget continue when Sift begins investigating. There is no agent picker, extra inference request or handoff.

Follow the [reply label rules](../../ux/workflows.html#ai-unified) in both layouts. Only the native record of an approved tool dispatch can change a turn’s label. The label describes activity and makes no claim about the result. Keep it distinct from the model ID, credentials, wire roles and evidence. The [role map](../../architecture/ai/index.html#roles) reserves Sift Operator, Sift Watcher and Sift Researcher for future work.

## One composer

Keep the [existing layout](../../ux/mocks/index.html#ask-ai) and [interaction rules](../../ux/workflows.html#ai-unified). The first chat opens for the workspace cluster or, outside a workspace, General. New chat uses the visible chat target. Reopening restores the selected thread and draft. Disabled clusters stay disabled. Neither navigation nor a failed send can change the pinned cluster.

```text
Ask AI     dev-local-a ▾   team-sonnet ▾     History   New chat

You    Why did this Pod restart?
Sift Investigator · team-sonnet
The last recorded termination reason was OOMKilled [E1].

Namespace shop   Pod web-7db ×                  ☐ Entire cluster
How do I fix it?                                         Send
Read-only · Office Claude · 2 earlier exchanges · Preview
```

Enter and Send use the same action. Shift+Enter inserts a line break. Preserve native composition and suppress repeated submission. Chat settings holds the model, destination, depth, optional hints, preview and **Allow cluster reads**. Default on for a new eligible cluster chat. Turning it off stays visible and applies to that thread until changed. General always has it off. There is no second send button.

With reads enabled, Send authorizes scoped read-only work and sharing under the [investigation rules](../../security/security-model.html#ai-investigation). The first request can contain the visible namespace and selection even if the model answers directly. Explain this before Send. Turning reads off removes tools, named context and live history. It keeps the same valid provider assignment and requires a new Send. Never retry a failed live request as text automatically.

**Between turns on the same cluster**, an empty composer follows the visible namespace and selection. Show the new scope, invalidate old previews and clear Entire cluster when the namespace, selection or connection changes. With an unsent draft, preserve it and explain the mismatch before sending. Offer to return to the original selection or use the new scope. Neither action sends the draft. Keep Entire cluster visibly checked only while its original scope remains unchanged. An active run always keeps its original scope.

**With reads off**, a valid pinned chat can send even if its cluster is disconnected or a different workspace is visible. Omit mismatched hints. Workspace changes alone do not cancel this text reply. Losing the reviewed identity or provider assignment still blocks or cancels it.

### Opening, sending and recovery

The native service returns a typed reason and allowed next actions, using the pinned thread, current workspace hint, validated connections and effective route. React renders those actions and owns focus and navigation. Recompute on relevant changes and validate again on Send. An editable, nonblank draft always produces a request, a specific decision or a visible explanation. Preserve drafts on failure. Opening, checking readiness and previewing make no inference or cluster calls.

| Condition | What the engineer can do |
| --- | --- |
| Reads are on, A is pinned and still connected, B is visible | “This chat belongs to A. You’re viewing B.” Return to A or start a new chat on B. Keep A’s draft and transcript on A. No automatic submission. |
| Live access lost its connection or the selected object was replaced | Reconnect to A, review the new target or reselect the object as appropriate. A stale route needs a fresh chat. Never use the same name as proof of identity. |
| Scope is missing | Select a namespace or resource, explicitly choose Entire cluster, or turn reads off. The all-namespaces view alone grants no cluster-wide access. |
| AI disabled, assignment invalid, missing credential or model | Explain the specific condition. Link to the cluster assignment, provider settings or model picker as applicable. A valid text-capable route is still required with reads off. |
| Tools rejected, streaming rejected or gateway option rejected | For tools, offer a compatible model or turning reads off. For streaming, choose a streaming model. A rejected optional control identifies the gateway setting. Keep capability results separate. |
| Timeout, rate limit, provider refusal, denied read or capacity limit | Name the failing step, retain safe partial output and give one relevant recovery. Show Retry only where fresh submission can help. A denied read is a coverage gap. |

During a run, show activity, remaining budget, pending access decisions and Stop. Hiding the panel or browsing B leaves a valid A run attached to A. A completed answer without evidence says “No live evidence used”. If reads ran, indicate any gaps and mark missing or unknown citations unverified. Each citation opens only its own run's local snapshot. Keep exact sanitized requests inspectable under Details.

## Automatic memory within one thread

Keep the session transcript on the Mac. Compose the selected model's context locally on each Send. A new thread starts empty even on the same cluster and model. Switching chats restores each draft, transcript and live run independently. Delete releases that thread's data. Quit clears the session.

The proposed starting window uses the existing limit of **six recent complete exchanges**. Include eligible user questions and final answers automatically. This preserves instructions such as “focus on the last rollout” and lets the model understand “how do I fix it?” without a second click or a paid summarization step.

1. Apply the [thread memory boundary](../../security/security-model.html#ai-memory) separately to each thread. Returning to a thread restores its memory. Within that thread, a different provider binding, model, read setting or live scope starts a fresh context. Show when earlier context is excluded. Once a turn uses the new context, switching back cannot revive an earlier segment. Browsing by itself never erases memory.
2. Walk backward within the current segment. Stop at an explicit reset or a turn that used one-time access or separately consented evidence. Skip failed, blocked, cancelled or truncated replies. A complete answer with gaps, such as a denied metrics read, remains eligible. Include its coverage warning and keep unsupported claims unverified. Use the newest whole exchanges that fit, in chronological order. A retry excludes the failed attempt. The current question appears once.
3. Label earlier answers as historical context. Remove old citation markers from replay so a new `[E1]` cannot inherit an earlier meaning. Never reuse tool transcripts, snapshots, decisions, handles or evidence IDs. Check the assembled request again before each submission. Earlier instructions cannot override the current request or local permissions.
4. Show the included count and omissions. Preview shows the exact first payload. **Exclude earlier messages** starts fresh when the next send is accepted by the native service while keeping the transcript. If a reference is ambiguous, ask for clarification. Before claiming live state, collect fresh evidence and revalidate the selected UID. A previous OOMKilled finding can inform advice, but it cannot prove a Pod is still failing.
5. Make room for current instructions, schemas, question and current-run results first. Drop oldest replay pairs as the provider payload grows and report omissions. Never add previously omitted history mid-run. If mandatory content exceeds a limit, stop with the specific limit and retain safe partial results. No silent truncation of the question or tool call/result pairs.

This revises [2A.3 follow-ups](2026-12-15-phase-2a3-read-only-agent-design.md#approved-defaults-for-scope-and-follow-ups) for eligible live turns and narrows [2A.2 model changes](2026-12-15-phase-2a2-ask-ai-design.md#target-model-and-lifetime) for all turns. Automatic inclusion can increase provider usage. Persistent history, automatic summaries and cross-thread memory are outside this increment.

## How a turn runs

```text
Sidebar or expanded chat → native conversation service
                                 │
                         Sift · turn controller
                        /                   \
         Provider adapter                 Approved tool registry
         Claude / OpenAI / OpenRouter     Native readers now
                                          MCP source later
```

The [architecture](../../architecture/overview.html#ai-layers) describes ownership. Keep the services in process and independent of Wails. Both layouts call the same native entry points. Each turn carries a thread ID, request ID and version. Ignore stale events. Allow one active request per thread.

### 1. Prepare locally

Resolve the assignment, exact provider destination, auth method, profile revision and chosen model. For live access pin the source identity, connection generation, project, scope, optional selection and relevant context. Freeze the permitted tool routes and the history selection. Use the current view only to propose context. Never execute against a mutable active tab. Keep the existing model capability cache and [capability rules](../../architecture/overview.html#ai-capabilities). Allow a normal attempt with unknown support. No hidden probe, intent classifier or automatic fallback.

Prepare the first request once through the selected adapter. Send can use local preparation directly. Optional preview and custom gateway review use the same checked bytes. Invalidate preparation on an input, binding or policy change or after five minutes. Preserve the draft on cancellation. Recheck the current binding, capacity and selection before dispatch. Reserve session space atomically. Confirm a custom destination once per thread, exact binding and access mode. A text confirmation cannot authorize sharing cluster evidence.

After Send and any required confirmation, revalidate a selected object's UID and any OpenShift project UID against the pinned connection **before the first provider request**, including for a direct answer. On a mismatch or unverifiable identity, send nothing and offer reselection. Repeat required checks before later submissions. These bounded identity checks run under the deadline and never supply model evidence or consume the allowance for model-requested tools. With no such selection or project, local connection and scope checks suffice to begin. A missing optional metric source produces a gap for that read. Never switch a pinned source mid-run.

### 2. Ask the model

Pass a provider-neutral request containing model, instructions, checked conversation, available tool definitions, accepted steps and remaining allowance. No credentials enter this structure. Keep the existing Claude Messages and OpenAI-compatible adapters, including OpenRouter, custom HTTPS gateways and both Claude authentication modes. Only the native transport attaches the matching credential.

Adapters encode the request and decode bounded events. They return screened text, a completed batch of calls with opaque IDs, names and argument bytes, or a typed stop or error. Preserve usage when supplied. Stream checked text for tool-free requests. For tool-capable rounds show progress and hold intermediate prose until the adapter establishes whether the round ended in an answer or calls. Never run prose or partial arguments. A refusal, malformed stream, transport fault or rejected option does not prove the model lacks tools.

### 3. Resolve and execute tools

Build a registry for this turn. General and reads-off turns have an empty registry and reject tool calls. Native reads expose the five [existing capabilities and fields](2026-12-15-phase-2a3-read-only-agent-design.md#small-shared-tool-set) across eligible built-in, OpenShift and installed APIs. Maintain one reviewed definition per capability. The provider adapter translates its schema without knowing Kubernetes kinds or readers.

| Handoff | Contract |
| --- | --- |
| Registry to model | Stable tool name, reviewed description and closed input schema. Keep native connections, credentials and source routing local. |
| Model to registry | Validate the full batch for unique IDs across the run, known names, argument shape and remaining budget before any execution. Parse once. Reject the entire malformed batch. |
| Registry to controller | Resolve opaque references locally. Return an in-scope read, a request for one exact decision or a safe gap. Only the controller can dispatch a validated read. |
| Tool to controller | Return source, capture time, target, coverage and a local snapshot or a typed failure. Issue evidence IDs locally. Only a checked projection or a safe gap may return to the model under the original call ID. |

Execute serially. Recheck target, scope, route, deadlines and any required approval before each read, after waiting and before each provider request. Keep [Allow once](2026-12-15-phase-2a3-read-only-agent-design.md#approved-defaults-for-scope-and-follow-ups) restricted to one displayed operation. A denial consumes a call and cannot be retried by the model in that run. Return a gap so independent work can continue. A revoked binding stops the run.

Use a test-only second source behind the same contract to prove interchangeable dispatch, source attribution, projection, cancellation and no silent fallback. No MCP transport, credentials, process or setup screen ships here. [2B](../../roadmap/roadmap.html#mcp-client) adds verified external servers under the [source trust rules](../../security/security-model.html#mcp). The standalone server in 2C can reuse native capabilities independently of a desktop model.

### 4. Finish within limits

Pass the projected results back to the same model. It may request another read, ask the engineer a question or finish. Keep the [depth and final-answer rules](2026-12-15-phase-2a3-read-only-agent-design.md#investigation-depth). Quick is the default for each new live turn. Charge every admitted call including denials and every provider submission across all sources. Skip an oversized batch in full. With earlier results and room for one request, ask for a partial answer with tools disabled. Never extend the deadline for approval.

Keep the 64 KiB serialized request, 32 KiB answer, 8 KiB projected result, 50-entry page and 16 MiB session limits. General and reads-off turns allow one provider submission and no cluster calls. Stop, deletion, expiry, loss of a required binding or quit cancels outstanding work, clears pending decisions and releases reservations and listeners. Ignore late output. Manual Retry requires fresh preparation and the original question and model. Never replay an access approval or silently retry against a different scope.

## What would make this work like a terminal assistant?

A model key enables inference. The surrounding application determines which tools can run, what results the model can see and how long it can continue. For Kubernetes questions, the existing connection can often supply the same observation an engineer would seek with a CLI. Access to a signed-in Azure session for [AKS authentication](2026-12-14-azure-helper-design.md) does not grant the agent access to an Azure subscription.

| Engineer's request | What Ask AI should do |
| --- | --- |
| “Check this rollout and the Pods behind it.” | Use approved reads immediately within scope. Follow verified links and cite results. Report RBAC and missing-reader gaps. |
| “Check memory for the last hour.” | Use eligible historical metrics where configured. Identify missing history or stale samples. A current value cannot establish a trend. |
| “Which exception is in the previous log?” | Here the model receives log availability and timing. Point to the local snapshot. [2A.4](../../roadmap/roadmap.html#phase-2a4) owns consent for a specific redacted excerpt and separate approval of fixes. |
| “Check the cloud load balancer too.” | Identify exactly where cluster evidence ends. A verified external source or separately approved cloud operation needs its own account and scope. Never claim a cloud check ran from Kubernetes access alone. |
| “Watch this rollout for ten minutes and tell me if readiness drops.” | State that the current check is a snapshot. A future watch needs a visible target, duration, stop control and cost limit. Deep limits the work allowed for one question. |

Preserve [future options](../../roadmap/roadmap.html#ai-follow-ups) for reviewed CLI operations and time-limited health watches. Neither a local shell nor an unattended scheduler is part of this phase. There are no changes to clusters, provider setup, subscription sign-in, persistent storage or package entitlements.

## How to tell it works

Use [2A.3 validation](../validation/phase-2a3.html#investigation-budget) as the baseline. Acceptance requires observable behavior and checked outbound payloads.

- **Names.** A direct answer shows Sift. An approved read changes that turn to Sift Investigator. Retain the label and original model when reopening the thread. A follow-up begins as Sift. Neither label changes the requests sent to the provider.
- **One path.** In the sidebar and expanded view, compare Enter and Send for app help, an immediate answer, a clarification and a multi-read investigation. Verify one dispatch, correct help, custom gateway confirmation, preview cancellation, no silent fallback, Stop and draft recovery. Exercise the blocked cases above. No provider or tool dispatch while blocked.
- **Memory.** Run the restart example. Inspect the second and third requests. Change live evidence between questions and verify current claims use new snapshots. Interleave two threads on the same cluster, a second cluster and General. Verify model, scope, UID and destination changes, disabled reads, one-off grants, exclusions, overflow, cancellation, delete and relaunch. Prove that a replaced Pod blocks the first provider request. Switch namespaces with and without a draft. Distinguish a complete answer with denied metrics from a truncated reply. Verify text works offline from the cluster when reads are off. Check that no prior evidence link can resolve against a new run.
- **Interchangeability.** Use controlled Claude, OpenAI, OpenRouter and gateway transports with native and simulated tool sources. Reproduce split calls, duplicate IDs, unknown tools, malformed output, rate limits, denied access, unsupported controls, offline sources, partial scans, exhausted depth and late events. Compare source attribution, permissions, actual bytes and budget accounting across paths.
- **Desktop and live evidence.** Repeat the relevant direct and sandbox journeys including truncation and every sent step. Use only the [two approved kind contexts](../../engineering/local-development.html) for integrations. Record controlled and live results separately. The three user-deferred OpenAI cases and unverified live AKS access remain distinct gaps. They do not block designing or testing with synthetic providers. Preserve the [real investigation exit criterion](../../roadmap/roadmap.html#phase-2a3) before claiming live coverage. No corporate data or access to personal profiles for fixtures.

## Implementation boundaries

A reviewable split would first extract the provider and tool contracts behind existing behavior, then move both layouts to one turn controller with memory and recovery. Keep a single authority for live reads throughout. Remove obsolete dispatch paths when both layouts use the new service. No general plugin framework, new backend, extra model call for routing, per-kind diagnosis scripts or parallel execution engine.

The implementation plan owns package and method names, bridge migration, exact UI copy, test locations and PR boundaries. Preserve existing design tokens, keyboard behavior, operation review and cluster permissions. No implementation is authorized by this design.
