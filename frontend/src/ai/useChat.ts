/*
Purpose: Keep in-memory drafts and pinned views across navigation.
Used by: KubeSift Ask AI.
Responsibilities: Reconcile native updates by thread and version and validate each dispatch against its pinned target.
Important: Keep credentials and conversation content out of diagnostics.
*/
import { useEffect, useReducer, useRef } from "react";
import { Events } from "@wailsio/runtime";
import { api } from "./api";
import type { AIController } from "./useAISettings";
import type { Scope } from "../../bindings/internal/investigation/models";
import type {
  PlanKey,
  TurnInput,
  TurnState,
  TurnReview,
  EvidenceView,
  Turn,
  ChatTarget,
  ChatView,
  ThreadSummary,
  Hints,
  Payload,
} from "../../bindings/internal/ai/models";
import { sameTarget as matches, sameScope, turnInput } from "./turn";
export const general: ChatTarget = { general: true, cluster: { sourceID: "", context: "", snapshotID: "" } };
export function targetName(t: ChatTarget) {
  return t.general ? "General" : t.cluster.context + " · source " + t.cluster.sourceID;
}
type PreparedTurn = { request: TurnInput; review: TurnReview; key: string };
const modelLengthError = "Enter a shorter model ID. The previous model is unchanged.";
export const depths = {
  quick: "Quick · 8 tools · 9 billable requests · 2 min",
  standard: "Standard · 25 tools · 26 billable requests · 5 min",
  deep: "Deep · 60 tools · 61 billable requests · 10 min",
};
type Session = {
  editor?: { step: PlanKey; scope: Scope; model: string; kept: boolean; submitted: boolean };
  actionScope?: Scope | null;
  depth?: keyof typeof depths;
  omitHints?: boolean;
  range?: { key: string; value: string };
  view: ChatView;
  agent?: PreparedTurn;
  revision?: number;
  allowReads?: boolean;
  exclude?: boolean;
  origin?: Scope | null;
  originalAt?: string;
  readiness?: { key: string; state: TurnState };
  failure?: TurnState;
  evidence?: EvidenceView;
  removed?: string;
  wide?: string;
  decision?: string;
  inspecting?: number;
  scroll: number | null;
  reviewInvalidated?: boolean;
  draft: string;
  model: string;
  busy: boolean;
  error: string;
  payload?: Payload;

  sent?: boolean;

  submitted?: { id: string; draft: string };
};
function problem() {
  return "Chat interrupted. Try again.";
}
export function useChat(
  settings: AIController,
  target: ChatTarget,
  hints: Hints,
  scope?: Scope,
  container = "",
  historyRange = "",
  projectUnavailable = false,
) {
  const [, draw] = useReducer((x) => x + 1, 0);
  const store = useRef({
    action: undefined as PlanKey | undefined,
    sessions: new Map<string, Session>(),
    selected: "",
    selecting: "",
    opening: 0,
    pending: new Map<string, number>(),
    group: "",
    last: new Map<string, string>(),
    query: "",
    results: [] as (ThreadSummary & { groupID: string; target: ChatTarget })[],
    searchEpoch: 0,
    listing: false,
    listAgain: false,
    empty: false,
    creating: false,
    retryCreate: false,
    error: "",
    reads: new Map<string, boolean>(),
    wanted: target,
    setup: undefined as TurnState | undefined,
  });
  const s = store.current;
  const live = useRef({ target, hints, settings });
  live.current = { target, hints, settings };
  const current = s.sessions.get(s.selected);
  const bound = current?.view.target;
  const available =
    bound &&
    !target.general &&
    matches(bound, target) &&
    bound.cluster.snapshotID === target.cluster.snapshotID &&
    scope &&
    (!scope.selection ||
      (scope.selection.connection.id === scope.connection.id &&
        scope.selection.connection.generation === scope.connection.generation &&
        (!scope.selection.namespace || scope.selection.namespace === scope.namespace)))
      ? scope
      : undefined;
  const sourceKey = JSON.stringify([available, target, current?.model, current?.view.threadID]);
  const wide = current?.wide === sourceKey;
  const selection = current?.removed === sourceKey ? null : (available?.selection ?? null);
  function scopeFor(clusterWide: boolean, selected: Scope["selection"]) {
    if (!available) return undefined;
    const namespace = clusterWide || (selected && !selected.namespace) ? "" : available.namespace;
    return {
      ...available,
      namespace,
      projectUID: namespace ? available.projectUID : "",
      selection: selected,
      selectionPlural: selected ? available.selectionPlural : "",
      clusterWide,
    };
  }
  const visibleScope = scopeFor(wide, selection);
  function explicitScope(clusterWide: boolean, remove: boolean) {
    const next = scopeFor(clusterWide, remove ? null : (available?.selection ?? null));
    edit({
      originalAt: undefined,
      wide: clusterWide ? sourceKey : undefined,
      removed: remove ? sourceKey : undefined,
      origin: current?.draft ? (next ?? null) : undefined,
    });
  }
  const depth = current?.depth ?? "quick";
  const caps = current?.model === current?.view.model ? current?.view.capabilities : undefined;
  const reads = !!bound && !bound.general && (current?.allowReads ?? true);
  const pinned = !!current?.origin && current.originalAt === sourceKey;
  const effective = reads ? (pinned ? (current.origin ?? undefined) : visibleScope) : undefined;
  const elsewhere = reads && bound && !bound.general && !matches(bound, target);
  const changed = reads && current?.draft && current.origin !== undefined && !sameScope(current.origin, effective);
  const canReturn = !!(
    current?.origin &&
    !current.origin.clusterWide &&
    available &&
    current.origin.connection.id === available.connection.id &&
    current.origin.connection.generation === available.connection.generation
  );
  function localBlock(): [string, string[]?] {
    if (elsewhere)
      return [
        "Return to " + bound.cluster.context + " or start a new chat here.",
        ["returnToChat", ...(!target.general ? ["newHere"] : [])],
      ];
    if (reads && projectUnavailable)
      return ["This project is unavailable. Select another project or turn off cluster reads.", ["project", "readsOff"]];
    if (reads && !available) return ["Reconnect and select a scope to allow cluster reads.", ["reconnect", "readsOff"]];
    if (changed) return ["The scope changed. Choose where to send this draft.", [...(canReturn ? ["originalScope"] : []), "useScope"]];
    if (caps?.streaming === "unsupported") return ["This model does not support streaming. Choose another model.", ["model"]];
    if (reads && caps?.tools === "unsupported")
      return ["This model does not support tools. Turn off cluster reads or change models.", ["model", "readsOff"]];
    return [""];
  }
  const [unavailable, actions] = localBlock();
  const latestTurn = current?.view.turns?.[current.view.turns.length - 1];
  const plan = latestTurn?.run?.plan;
  const pinnedAction =
    !!current && reads && !!effective && !unavailable && current.model === latestTurn?.model && sameScope(current.actionScope, effective);
  const reviewable = pinnedAction && plan?.canReview && plan.key.requestID === current?.view.activeRequestID ? plan.key : undefined;
  const action = reviewable && reviewable.stepID === s.action?.stepID ? s.action : undefined;
  useEffect(() => {
    if (!action && s.action) {
      const previous = s.action;
      s.action = undefined;
      void api.DismissAction(previous, false).catch(() => {});
    }
  }, [action]);
  // Only keep routing metadata here. The mounted native editor owns all local text.
  const configurationReviews = Array.from(s.sessions.values()).flatMap((session) => {
    const editor = session.editor;
    if (!editor) return [];
    const latest = session.view.turns?.[session.view.turns.length - 1]?.run?.plan;
    if (
      !editor.submitted &&
      (session.view.activeRequestID !== editor.step.requestID ||
        (!!session.view.turns?.length && (!latest?.canReview || latest.key.stepID !== editor.step.stepID)))
    ) {
      session.editor = undefined;
      return [];
    }
    const visible = session === current && !!available && editor.model === current.model && sameScope(editor.scope, effective);
    return [
      {
        step: editor.step,
        cluster: session.view.target.cluster.context,
        suspended: editor.kept || !visible,
        onSubmit: () => {
          editor.submitted = true;
          draw();
        },
        onSuspend: () => {
          editor.kept = true;
          draw();
        },
        onClose: () => {
          if (session.editor === editor) {
            session.editor = undefined;
            draw();
          }
        },
      },
    ];
  });
  async function rejectAction() {
    const t = current;
    if (!reviewable || !t || t.decision) return;
    t.decision = reviewable.stepID;
    draw();
    try {
      await api.DismissAction(reviewable, true);
      await refresh(t.view.threadID);
    } catch {
      t.error = "Could not reject the current step. Check the plan.";
    } finally {
      t.decision = undefined;
      draw();
    }
  }
  const canSetWindow = selection?.apiVersion === "v1" && (selection.kind === "Pod" || selection.kind === "Node");
  const includeHints = !current?.omitHints && !pinned;
  const hintView =
    selection &&
    matches(hints.target, target) &&
    hints.target.cluster.snapshotID === target.cluster.snapshotID &&
    ["Overview", "Logs", "Events", "YAML", "Workspace"].includes(hints.screen)
      ? hints.screen
      : "";
  const context = {
    view: includeHints ? hintView : "",
    platform: includeHints && effective?.projectUID ? "OpenShift" : "",
    container: includeHints && (hintView === "Logs" || hintView === "Overview") && selection?.kind === "Pod" ? container : "",
    window:
      includeHints && canSetWindow
        ? current?.range?.key === sourceKey
          ? current.range.value
          : hintView === "Overview"
            ? historyRange
            : ""
        : "",
  };
  // A local edit counter invalidates in-flight work without putting draft text in a key.
  const key = JSON.stringify([
    sourceKey,
    projectUnavailable,
    effective,
    depth,
    context,
    reads,
    current?.revision,
    current?.view.version,
    settings.view?.revision,
    hints,
    s.opening,
  ]);
  const latest = useRef(key);
  latest.current = key;
  const review = current?.agent?.key === key ? current.agent : undefined;
  const state = current?.readiness?.key === key ? current.readiness.state : undefined;
  const input = (t: Session, retry?: Turn) => turnInput(t, target, reads, effective, hints, context, depth, retry);
  useEffect(() => {
    const t = current;
    if (!t) return;
    if (t.agent && t.agent.key !== key) t.agent = undefined;
    if (t.originalAt !== sourceKey) t.originalAt = undefined;
    if (t.wide !== sourceKey) t.wide = undefined;
    if (t.removed !== sourceKey) t.removed = undefined;
    if (t.view.activeRequestID || t.view.status === "blocked" || unavailable) return;
    const q = input(t);
    let cancelled = false;
    const timer = setTimeout(() => {
      void api
        .CheckTurn(q)
        .then((result) => {
          if (!cancelled && latest.current === key && s.sessions.get(q.threadID) === t) {
            t.readiness = { key, state: result };
            draw();
          }
        })
        .catch(() => {
          if (!cancelled && latest.current === key) {
            t.error = "Could not check this chat. Try again.";
            draw();
          }
        });
    }, 100);
    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  }, [key, current, unavailable]);
  function valid(t: Session, p: PreparedTurn) {
    const id = p.request.threadID;
    return s.selected === id && s.sessions.get(id) === t && latest.current === p.key && p.request.version === t.view.version;
  }
  async function dispatch(t: Session, p: PreparedTurn, confirmed: boolean) {
    if (!valid(t, p) || (p.review.needsGateway && !confirmed)) return;
    const { request: q, review: r } = p;
    const x = await api.StartTurn(q, r.id, confirmed);
    if (s.sessions.get(q.threadID) !== t) return;
    if (x.state.code !== "ready") {
      if (valid(t, p)) t.failure = x.state;
      return;
    }
    const v = x.view;
    if (v.threadID !== q.threadID) return;
    t.actionScope = q.scope;
    if (v.activeRequestID && !q.retryID && !q.continueFrom) t.submitted = { id: v.activeRequestID, draft: q.question };
    t.depth = "quick";
    t.exclude = false;
    t.failure = undefined;
    merge(t, v.version < t.view.version ? t.view : v);
    await refresh(q.threadID);
  }
  async function confirm(confirmed: boolean) {
    const t = current;
    if (!t || t.busy || !review || t.agent !== review || !valid(t, review) || (review.review.needsGateway && !confirmed)) return;
    t.busy = true;
    draw();
    try {
      await dispatch(t, review, confirmed);
    } catch {
      t.error = problem();
    } finally {
      t.agent = undefined;
      t.busy = false;
      draw();
    }
  }
  async function submit(mode: "review" | "send" | "retry" | "continue") {
    const t = current;
    if (!t || t.busy || t.agent || t.view.activeRequestID || t.view.status === "blocked" || unavailable || t.error === modelLengthError)
      return;
    const retry = mode === "retry" ? t.view.turns?.[t.view.turns.length - 1] : undefined;
    if (!retry && mode !== "continue" && !t.draft.trim()) return;
    const request = input(t, retry);
    if (mode === "continue") {
      if (!pinnedAction || !latestTurn || !plan?.canContinue) return;
      request.continueFrom = latestTurn.requestID;
      request.question = "";
      request.draftScope = request.scope;
    }
    t.busy = true;
    t.error = "";
    t.failure = undefined;
    t.payload = undefined;
    t.evidence = undefined;
    draw();
    try {
      const result = await api.PrepareTurn(request);
      const p = { request, review: result, key };
      if (!valid(t, p)) return;
      if (result.state.code !== "ready") {
        t.failure = result.state;
        return;
      }
      const route = t.view.route,
        ep = result.endpoint;
      const profile = live.current.settings.view?.profiles?.find((v) => v.id === route.profileID && v.revision === route.profileRevision);
      if (
        !profile ||
        route.status !== "configured" ||
        ep.baseURL !== route.destination ||
        ep.provider !== route.provider ||
        profile.endpoint.auth !== ep.auth ||
        profile.endpoint.baseURL !== ep.baseURL ||
        profile.endpoint.provider !== ep.provider ||
        result.payload.model !== request.model ||
        !result.id
      ) {
        t.error = "Chat route changed. Check AI Providers and try again.";
        return;
      }
      if (mode === "review" || result.needsGateway || t.reviewInvalidated) {
        t.agent = p;
        t.reviewInvalidated = false;
        return;
      }
      await dispatch(t, p, false);
    } catch {
      if (latest.current === key) t.error = problem();
    } finally {
      t.busy = false;
      draw();
    }
  }
  async function decideRead(id: string, allow: boolean) {
    const t = current,
      v = t?.view;
    if (!t || !v?.activeRequestID || t.decision || v.turns?.[v.turns.length - 1]?.run?.pending?.id !== id) return;
    t.decision = id;
    draw();
    try {
      await api.DecideRead(v.threadID, v.activeRequestID, id, allow);
      await refresh(v.threadID);
    } catch {
      t.error = problem();
    } finally {
      t.decision = undefined;
      draw();
    }
  }
  async function inspect(req: string, lookup: string | number) {
    const t = current,
      run = t?.view.turns?.find((turn) => turn.requestID === req)?.run;
    if (!t || !run || (typeof lookup === "string" && !run.evidenceIDs?.includes(lookup))) return;
    const n = (t.inspecting = (t.inspecting ?? 0) + 1),
      thread = t.view.threadID;
    try {
      const data = typeof lookup === "string" ? await api.Evidence(thread, req, lookup) : await api.SentStep(thread, req, lookup);
      if (n !== t.inspecting || s.selected !== thread || !s.sessions.has(thread)) return;
      if ("local" in data) {
        t.evidence = data;
        t.payload = undefined;
      } else {
        t.payload = data;
        t.sent = true;
        t.evidence = undefined;
      }
    } catch {
      if (n === t.inspecting) t.error = problem();
    } finally {
      draw();
    }
  }
  function merge(t: Session, v: ChatView) {
    if (v.threadID !== t.view.threadID || v.version < t.view.version || !s.sessions.has(v.threadID)) return;
    t.view = s.selected === v.threadID ? v : { ...v, turns: [] };
    if (s.selected === v.threadID) s.wanted = v.target;
    if (t.submitted && v.turns?.some((turn) => turn.requestID === t.submitted?.id)) {
      if (t.draft === t.submitted.draft) {
        t.draft = "";
        t.origin = undefined;
        t.originalAt = undefined;
        t.revision = (t.revision ?? 0) + 1;
      }
      t.submitted = undefined;
    }
    draw();
  }
  async function refresh(id: string) {
    const t = s.sessions.get(id);
    if (!t) return;
    if (s.reads.has(id)) {
      s.reads.set(id, true);
      return;
    }
    try {
      do {
        s.reads.set(id, false);
        const epoch = s.opening;
        const view = await api.ViewChat(id);
        if (epoch === s.opening || s.selected !== id) merge(t, view);
        if (s.sessions.has(id)) void search(s.query);
      } while (s.reads.get(id) && s.sessions.has(id));
    } catch {
      t.error = problem();
      draw();
    } finally {
      s.reads.delete(id);
    }
  }
  useEffect(
    () =>
      Events.On("ai-chat-changed", (event) => {
        const { threadID, version } = event.data as { threadID: string; version: number };
        const t = s.sessions.get(threadID);
        if (t && t.view.version < version) void refresh(threadID);
      }),
    [],
  );
  function anchor() {
    return Array.from(s.sessions.values()).find((t) => t.view.groupID === s.group);
  }
  async function search(query: string) {
    if (query !== s.query) {
      ++s.searchEpoch;
      s.query = query;
      draw();
    }
    if (s.listing) {
      s.listAgain = true;
      return;
    }
    const epoch = s.searchEpoch;
    const groups = new Map<string, ChatView>();
    for (const { view } of s.sessions.values()) if (!groups.has(view.groupID)) groups.set(view.groupID, view);
    if (!groups.size) {
      s.results = [];
      draw();
      return;
    }
    s.listing = true;
    try {
      // Keep the native per-target boundary. Never move conversation contents between sessions.
      const lists = await Promise.all(
        [...groups.values()].map(async ({ threadID, groupID, target }) => {
          const byTarget = targetName(target).toLowerCase().includes(query.toLowerCase());
          const rows = await api.ListChats(threadID, byTarget ? "" : query);
          return (rows ?? []).map((row) => ({ ...row, groupID, target }));
        }),
      );
      if (epoch === s.searchEpoch) s.results = lists.flat();
    } catch {
      if (epoch === s.searchEpoch) s.error = problem();
    } finally {
      s.listing = false;
      draw();
      if (s.listAgain) {
        s.listAgain = false;
        void search(s.query);
      }
    }
  }
  function leave() {
    const old = s.sessions.get(s.selected);
    if (old) {
      old.agent = undefined;
      old.evidence = undefined;
      old.inspecting = (old.inspecting ?? 0) + 1;
      old.view = { ...old.view, turns: [] };

      old.payload = undefined;
    }
    s.selected = "";
    s.selecting = "";
    s.error = "";
    s.setup = undefined;
    ++s.searchEpoch;
    return ++s.opening;
  }
  function remember(view: ChatView) {
    const session: Session = { view, draft: "", model: view.model, busy: false, error: "", scroll: null };
    s.sessions.set(view.threadID, session);
    return session;
  }
  async function activate(view: ChatView) {
    const t = s.sessions.get(view.threadID) ?? remember(view);
    s.selecting = "";
    s.selected = view.threadID;
    s.group = view.groupID;
    s.last.set(s.group, s.selected);
    s.empty = false;
    merge(t, view);
    await search(s.query);
  }
  async function select(id: string) {
    const group = s.results.find((row) => row.threadID === id)?.groupID ?? s.sessions.get(id)?.view.groupID;
    if (!group) return;
    const epoch = leave();
    s.selecting = id;
    draw();
    try {
      const view = await api.ViewChat(id);
      if (epoch !== s.opening || view.threadID !== id || view.groupID !== group) return;
      const cached = s.sessions.get(id);
      if (cached && cached.view.version > view.version) {
        await select(id);
        return;
      }
      await activate(view);
    } catch {
      if (epoch === s.opening) s.error = problem();
      draw();
    }
  }
  async function open(next?: ChatTarget, create = false) {
    if (!next && s.selected) {
      await refresh(s.selected);
      return;
    }
    if (!next && s.empty) return;
    const desired = next ?? (s.error ? s.wanted : target);
    const old = Array.from(s.sessions.values()).find(
      (t) => matches(t.view.target, desired) && t.view.target.cluster.snapshotID === desired.cluster.snapshotID,
    );
    const epoch = leave();
    s.wanted = desired;
    s.retryCreate = create;
    s.query = "";
    s.results = [];
    s.empty = false;
    s.group = old?.view.groupID ?? "";
    draw();
    const key = JSON.stringify([desired.general, desired.cluster]);
    s.pending.set(key, epoch);
    try {
      if (create || !old) {
        const setup = await api.CheckChatTarget(desired);
        if (epoch !== s.opening) return;
        if (setup.code !== "ready") {
          s.setup = setup;
          s.error = setup.message;
          draw();
          await search(s.query);
          return;
        }
      }
      const v = create ? await api.NewChat(desired) : (old?.view ?? (await api.OpenChat(desired)));
      if (s.pending.get(key) !== epoch) return;
      if (!s.sessions.has(v.threadID)) remember({ ...v, turns: [] });
      if (epoch !== s.opening) return;
      s.group = v.groupID;
      const last = s.last.get(v.groupID);
      if (!create && last === "") {
        s.empty = true;
        await search("");
        return;
      }
      if (!create && (old || last)) {
        await select(last || v.threadID);
        return;
      }
      await activate(v);
    } catch {
      if (epoch === s.opening) {
        s.error = problem();
        await search("");
      }
    } finally {
      if (s.pending.get(key) === epoch) s.pending.delete(key);
    }
    draw();
  }
  async function newChat() {
    if (s.creating) return;
    s.creating = true;
    try {
      await open(s.wanted, true);
    } finally {
      s.creating = false;
      draw();
    }
  }
  async function rename(id: string, title: string) {
    const group = s.group;
    try {
      await api.RenameChat(id, title);
      if (group === s.group) {
        s.error = "";
        if (s.selected === id) await refresh(id);
        else await search(s.query);
      }
    } catch {
      if (group === s.group) s.error = problem();
      draw();
    }
  }
  async function remove(id: string) {
    const group = s.sessions.get(id)?.view.groupID ?? s.results.find((row) => row.threadID === id)?.groupID;
    if (!group) return;
    try {
      await api.DeleteChat(id);
      s.sessions.delete(id);
      if (s.last.get(group) === id) s.last.set(group, "");
      ++s.searchEpoch;
      if (s.selected === id || s.selecting === id) {
        leave();
        s.empty = true;
      }
      if (s.group === group && !anchor()) {
        s.last.delete(group);
        s.group = "";
        s.query = "";
      }
      s.results = s.results.filter((t) => t.threadID !== id);
      draw();
      await search(s.query);
    } catch {
      s.error = problem();
      draw();
    }
  }
  function edit(fields: Partial<Session>) {
    if (current) {
      current.inspecting = (current.inspecting ?? 0) + 1;
      current.revision = (current.revision ?? 0) + 1;
      if (current.agent && ("draft" in fields || "model" in fields)) current.reviewInvalidated = true;
      Object.assign(current, { agent: undefined, evidence: undefined, error: "", payload: undefined, failure: undefined, ...fields });
      draw();
    }
  }
  async function sent(req: string) {
    if (!current) return;
    try {
      const epoch = s.opening;
      const p = await api.SentChat(current.view.threadID, req);
      if (epoch !== s.opening) return;
      current.payload = p;
      current.sent = true;
      draw();
    } catch {
      current.error = problem();
      draw();
    }
  }
  async function stop() {
    if (!current) return;
    const v = current.view;
    try {
      await api.StopChat(v.threadID, v.activeRequestID);
      await refresh(v.threadID);
    } catch {
      current.error = problem();
      draw();
    }
  }
  return {
    current,
    action,
    canReviewExcerpt: pinnedAction && !!latestTurn?.run?.excerpt && latestTurn.requestID === current?.view.activeRequestID,
    configurationReviews,
    closeAction: () => {
      if (s.action !== action) return;
      s.action = undefined;
      draw();
    },
    reviewAction:
      reviewable && !current?.decision
        ? () => {
            if (current && effective && plan && ["create", "edit", "apply"].includes(plan.action)) {
              current.editor ??= { step: reviewable, scope: effective, model: current.model, kept: false, submitted: false };
              current.editor.kept = false;
            } else s.action = action ?? reviewable;
            draw();
          }
        : undefined,
    rejectAction: reviewable && !current?.decision ? rejectAction : undefined,
    continueAction:
      pinnedAction && plan?.canContinue && !current?.view.activeRequestID && !current?.busy && !current?.agent
        ? () => void submit("continue")
        : undefined,
    review,

    confirm,
    reads,
    state,
    setup: s.setup,
    actions,
    toggleReads: () =>
      edit({
        allowReads: !reads,
        wide: undefined,
        originalAt: undefined,
        origin: !reads && current?.draft ? (scopeFor(false, selection) ?? null) : undefined,
      }),
    toggleExclude: () => edit({ exclude: !current?.exclude }),
    useScope: () => edit({ origin: visibleScope, originalAt: undefined }),
    originalScope: () => edit({ originalAt: sourceKey }),
    newHere: () => open(target, true),
    decideRead,
    scope: effective,
    depth,
    context,
    includeHints,
    canSetWindow,
    caps,
    unavailable,
    setDepth: (value: string) => {
      if (["quick", "standard", "deep"].includes(value)) edit({ depth: value as keyof typeof depths });
    },
    toggleHints: () => edit({ omitHints: includeHints, range: undefined }),
    setWindow: (value: string) => edit({ range: { key: sourceKey, value } }),
    toggleWide: () => explicitScope(!wide, current?.removed === sourceKey),
    toggleSelection: () => explicitScope(false, !!selection),
    hasSelection: !!available?.selection,
    showEvidence: (req: string, id: string) => inspect(req, id),
    showStep: (req: string, i: number) => inspect(req, i),
    open,
    threads: s.results,
    query: s.query,
    group: s.group,
    empty: s.empty,
    creating: s.creating,
    select,
    newChat,
    search,
    rename,
    remove,
    submit,
    sent,
    stop,
    error: s.error,
    target,
    wanted: s.wanted,
    sessions: Array.from(s.sessions.values()),
    draft: (draft: string) =>
      edit(
        new TextEncoder().encode(draft).length > 65536
          ? { error: "Shorten the question to 64 KiB. Your previous draft is unchanged." }
          : {
              draft,
              origin: draft && reads ? (current?.origin === undefined ? (effective ?? null) : current.origin) : undefined,
              originalAt: draft ? current?.originalAt : undefined,
            },
      ),
    modelError: current?.error === modelLengthError ? modelLengthError : "",
    model: (model: string) => edit(model.length > 512 ? { error: modelLengthError } : { model }),
    dismiss: () => edit({}),
    retryOpen: () => (s.retryCreate ? newChat() : open(s.wanted)),
  };
}
export type ChatController = ReturnType<typeof useChat>;
