/*
Purpose: Bind composer inputs to one native thread.
Used by: KubeSift Ask AI.
Responsibilities: Separate workspace routing, live scope, and generic navigation hints.
Important: Keep credentials and conversation content out of diagnostics.
*/
import type { ChatTarget, ChatView, TurnInput, Hints, ContextHints, Turn } from "../../bindings/internal/ai/models";
import type { Scope } from "../../bindings/internal/investigation/models";
export function sameTarget(a: ChatTarget, b: ChatTarget) {
  return a.general === b.general && a.cluster.sourceID === b.cluster.sourceID && a.cluster.context === b.cluster.context;
}
export function sameScope(a?: Scope | null, b?: Scope | null) {
  return JSON.stringify(a ?? null) === JSON.stringify(b ?? null);
}
export function turnInput(
  t: { view: ChatView; draft: string; model: string; exclude?: boolean; origin?: Scope | null },
  workspace: ChatTarget,
  allowReads: boolean,
  scope: Scope | undefined,
  hints: Hints,
  context: ContextHints,
  depth: string,
  retry?: Turn,
): TurnInput {
  const v = t.view;
  const live = allowReads ? (scope ?? null) : null;
  const bound = !v.target.general && sameTarget(v.target, hints.target) && v.target.cluster.snapshotID === hints.target.cluster.snapshotID;
  return structuredClone({
    threadID: v.threadID,
    version: v.version,
    workspace,
    model: retry?.model ?? t.model,
    question: retry?.question ?? t.draft,
    retryID: retry?.requestID ?? "",
    allowReads,
    excludeEarlier: !!t.exclude,
    scope: live,
    draftScope: live && !retry ? (t.origin ?? live) : live,
    pinnedConnection: live?.connection ?? null,
    depth: allowReads ? retry?.run?.depth || depth : "",
    hints: bound ? hints : { target: v.target, screen: "", kind: "" },
    context: live ? context : { view: "", platform: "", container: "", window: "" },
  });
}
