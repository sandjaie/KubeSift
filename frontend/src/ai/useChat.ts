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
  Investigation,
  Review,
  EvidenceView,
  Turn,
  ChatTarget,
  ChatView,
  ThreadSummary,
  Hints,
  Payload,
  Submission,
  Endpoint,
} from "../../bindings/internal/ai/models";
import { providers } from "../settings/AIProfileDialog";
export const general: ChatTarget = { general: true, cluster: { sourceID: "", context: "", snapshotID: "" } };
export function targetName(t: ChatTarget) {
  return t.general ? "General" : t.cluster.context + " · " + t.cluster.sourceID;
}
function matches(a: ChatTarget, b: ChatTarget) {
  return a.general === b.general && a.cluster.context === b.cluster.context && a.cluster.sourceID === b.cluster.sourceID;
}
type PreparedInvestigation = { request: Investigation; review: Review; key: string; gateway: string };
const modelLengthError = "Enter a shorter model ID. The previous model is unchanged.";
export const depths = {
  quick: "Quick · 8 reads · 9 billable requests · 2 min",
  standard: "Standard · 25 reads · 26 billable requests · 5 min",
  deep: "Deep · 60 reads · 61 billable requests · 10 min",
};
type Session = {
  depth?: keyof typeof depths;
  omitHints?: boolean;
  range?: { key: string; value: string };
  view: ChatView;
  agent?: PreparedInvestigation;
  confirmedGateway?: string;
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
  reviewed?: Payload;
  sent?: boolean;
  confirmation?: Endpoint;
  waiting?: "send" | "retry";
  submitted?: { id: string; draft: string };
};
function problem(e: unknown) {
  const s = e instanceof Error ? e.message : typeof e === "string" ? e : "";
  return /^(This model rejected |Investigation |Invalid investigation|Target changed|Chat |AI is |Set up |Request changed|Shorten |Possible sensitive|Enter a |Confirm this |Invalid provider|Wait for |Settings or sources|No sent |AI configuration)/.test(
    s,
  )
    ? s
    : "Chat unavailable. Review AI Providers and try again.";
}
export function useChat(settings: AIController, target: ChatTarget, hints: Hints, scope?: Scope, container = "", historyRange = "") {
  const [, draw] = useReducer((x) => x + 1, 0);
  const state = useRef({
    sessions: new Map<string, Session>(),
    selected: "",
    selecting: "",
    opening: 0,
    pending: new Map<string, number>(),
    group: "",
    last: new Map<string, string>(),
    query: "",
    results: [] as ThreadSummary[],
    searchEpoch: 0,
    listing: false,
    listAgain: false,
    empty: false,
    creating: false,
    error: "",
    reads: new Map<string, boolean>(),
    wanted: target,
  });
  const s = state.current;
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
  const namespace = wide || (selection && !selection.namespace) ? "" : (available?.namespace ?? "");
  const effective = available
    ? {
        ...available,
        namespace,
        projectUID: namespace ? available.projectUID : "",
        selection,
        selectionPlural: selection ? available.selectionPlural : "",
        clusterWide: wide,
      }
    : undefined;
  const depth = current?.depth ?? "quick";
  const caps = current?.model === current?.view.model ? current?.view.capabilities : undefined;
  const unavailable =
    caps?.streaming === "unsupported"
      ? "This model does not support streaming. Choose another model."
      : caps?.tools === "unsupported"
        ? "This model does not support tools. Use Text only or change models."
        : "";
  const canSetWindow = selection?.apiVersion === "v1" && (selection.kind === "Pod" || selection.kind === "Node");
  const includeHints = !current?.omitHints;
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
  const key = JSON.stringify([sourceKey, effective, depth, context, current?.draft, current?.view.version, settings.view?.revision]);
  const latest = useRef(key);
  latest.current = key;
  const review = current?.agent?.key === key ? current.agent : undefined;
  useEffect(() => {
    if (current?.agent && current.agent.key !== key) current.agent = undefined;
  }, [key, current]);
  async function investigate(retry?: Turn, preview = false) {
    const t = current;
    if (
      !t ||
      !effective ||
      unavailable ||
      t.view.route.status !== "configured" ||
      t.busy ||
      t.agent ||
      t.view.status === "blocked" ||
      t.view.activeRequestID ||
      (!effective.namespace && !effective.selection && !wide)
    )
      return;
    const epoch = s.opening;
    const request: Investigation = {
      threadID: t.view.threadID,
      model: t.model,
      scope: effective,
      depth,
      hints: context,
      question: retry?.question ?? t.draft,
      confirmedEndpoint: null,
    };
    t.busy = true;
    t.error = "";
    t.waiting = undefined;
    t.payload = undefined;
    t.evidence = undefined;
    draw();
    try {
      const result = await api.ReviewInvestigation(request);
      if (epoch !== s.opening || latest.current !== key || s.selected !== request.threadID || s.sessions.get(request.threadID) !== t)
        return;
      const { route } = t.view;
      const ep = result.endpoint;
      const profile = live.current.settings.view?.profiles?.find((p) => p.id === route.profileID && p.revision === route.profileRevision);
      if (
        !profile ||
        route.status !== "configured" ||
        ep.baseURL !== route.destination ||
        ep.provider !== route.provider ||
        profile.endpoint.auth !== ep.auth ||
        profile.endpoint.baseURL !== ep.baseURL ||
        profile.endpoint.provider !== ep.provider ||
        result.payload.model !== request.model
      ) {
        throw new Error("Chat route changed. Check AI Providers and try again.");
      }
      const gateway =
        ep.baseURL === providers[ep.provider].baseURL
          ? ""
          : JSON.stringify([route.profileID, route.profileRevision, ep.provider, ep.baseURL, ep.auth]);
      const prepared = { request, review: result, key, gateway };
      if (preview || (gateway && gateway !== t.confirmedGateway)) {
        t.agent = prepared;
        return;
      }
      await dispatchInvestigation(t, prepared);
    } catch (e) {
      t.error = problem(e);
    } finally {
      t.busy = false;
      draw();
    }
  }
  async function dispatchInvestigation(t: Session, prepared: PreparedInvestigation) {
    const { request, review: r, gateway } = prepared;
    const v = await api.StartInvestigation({ ...request, confirmedEndpoint: gateway ? r.endpoint : null }, r.id);
    if (s.sessions.get(request.threadID) !== t) return;
    t.confirmedGateway = gateway;
    t.depth = "quick";
    t.submitted = { id: v.activeRequestID, draft: request.question };
    merge(t, v.version < t.view.version ? t.view : v);
    await refresh(request.threadID);
  }
  async function startInvestigation(confirmed = false) {
    const t = current;
    if (!t || !review || t.agent !== review || t.busy || latest.current !== review.key || s.selected !== t.view.threadID) return;
    if (review.gateway && review.gateway !== t.confirmedGateway && !confirmed) return;
    t.busy = true;
    t.error = "";
    draw();
    try {
      await dispatchInvestigation(t, review);
    } catch (e) {
      t.error = problem(e);
    } finally {
      t.agent = undefined;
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
    } catch (e) {
      t.error = problem(e);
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
    } catch (e) {
      if (n === t.inspecting) t.error = problem(e);
    } finally {
      draw();
    }
  }
  function merge(t: Session, v: ChatView) {
    if (v.threadID !== t.view.threadID || v.version < t.view.version || !s.sessions.has(v.threadID)) return;
    t.view = s.selected === v.threadID ? v : { ...v, turns: [] };
    if (s.selected === v.threadID) s.wanted = v.target;
    if (t.submitted && v.turns?.some((turn) => turn.requestID === t.submitted?.id)) {
      if (t.draft === t.submitted.draft) t.draft = "";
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
        if (s.group === t.view.groupID && s.sessions.has(id)) void search(s.query);
      } while (s.reads.get(id) && s.sessions.has(id));
    } catch (e) {
      t.error = problem(e);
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
    const id = anchor()?.view.threadID;
    if (!id) {
      s.results = [];
      draw();
      return;
    }
    s.listing = true;
    try {
      const rows = await api.ListChats(id, query);
      if (epoch === s.searchEpoch) s.results = rows ?? [];
    } catch (e) {
      if (epoch === s.searchEpoch) s.error = problem(e);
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
      old.reviewInvalidated ||= !!old.reviewed;
      old.payload = old.reviewed = old.waiting = undefined;
    }
    s.selected = "";
    s.selecting = "";
    s.error = "";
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
    const group = s.group;
    if (!s.results.some((row) => row.threadID === id) && s.sessions.get(id)?.view.groupID !== group) return;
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
    } catch (e) {
      if (epoch === s.opening) s.error = problem(e);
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
    s.query = "";
    s.results = [];
    s.empty = false;
    s.group = old?.view.groupID ?? "";
    draw();
    const key = JSON.stringify([desired.general, desired.cluster]);
    s.pending.set(key, epoch);
    try {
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
    } catch (e) {
      if (epoch === s.opening) {
        s.error = problem(e);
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
        await search(s.query);
      }
    } catch (e) {
      if (group === s.group) s.error = problem(e);
      draw();
    }
  }
  async function remove(id: string) {
    const group = s.group;
    try {
      await api.DeleteChat(id);
      s.sessions.delete(id);
      if (s.last.get(group) === id) s.last.set(group, "");
      if (s.group !== group) return;
      ++s.searchEpoch;
      if (s.selected === id || s.selecting === id) {
        leave();
        s.empty = true;
      }
      if (!anchor()) {
        s.last.delete(group);
        s.group = "";
        s.query = "";
      }
      s.results = s.results.filter((t) => t.threadID !== id);
      draw();
      await search(s.query);
    } catch (e) {
      if (group === s.group) s.error = problem(e);
      draw();
    }
  }
  function edit(fields: Partial<Session>) {
    if (current) {
      current.inspecting = (current.inspecting ?? 0) + 1;
      Object.assign(current, { agent: undefined, evidence: undefined, error: "", payload: undefined, waiting: undefined, ...fields });
      draw();
    }
  }
  async function submit(mode: "preview" | "send" | "retry", confirm = false) {
    const t = current;
    if (!t || t.busy || t.view.activeRequestID || t.view.status === "blocked") return;
    const epoch = s.opening;
    const id = t.view.threadID;
    const turns = t.view.turns ?? [],
      retry = mode === "retry" ? turns[turns.length - 1] : undefined;
    const bound = t.view.target;
    const validHints = () =>
      !bound.general && matches(bound, live.current.target) && bound.cluster.snapshotID === live.current.target.cluster.snapshotID
        ? live.current.hints
        : { target: bound, screen: "", kind: "" };
    const q: Submission = {
      threadID: id,
      question: retry ? "" : t.draft,
      model: retry?.model ?? t.model,
      retryID: retry?.requestID ?? "",
      previewID: "",
      confirmedEndpoint: null,
      hints: validHints(),
    };
    t.busy = true;
    t.error = "";
    t.waiting = undefined;
    draw();
    try {
      const p = await api.PreviewChat(q);
      if (epoch !== s.opening || s.selected !== id || !s.sessions.has(id) || (t.view.status as string) === "blocked") return;
      const changed =
        t.reviewed && (p.body !== t.reviewed.body || p.destination !== t.reviewed.destination || p.model !== t.reviewed.model);
      const needsNotice = p.omitted > 0 && t.reviewed?.omitted !== p.omitted;
      if (mode === "preview" || t.reviewInvalidated || changed || needsNotice || JSON.stringify(validHints()) !== JSON.stringify(q.hints)) {
        t.reviewInvalidated = false;
        t.reviewed = p;
        t.payload = p;
        t.sent = false;
        if (mode !== "preview") t.error = "Review this updated request, then submit again.";
        return;
      }
      const profile = live.current.settings.view?.profiles?.find(
        (v) => v.id === t.view.route.profileID && v.revision === t.view.route.profileRevision,
      );
      if (profile && profile.endpoint.baseURL !== providers[profile.endpoint.provider].baseURL) {
        if (confirm) t.confirmation = profile.endpoint;
        if (!t.confirmation) {
          t.waiting = mode;
          t.payload = p;
          t.reviewed = p;
          t.sent = false;
          return;
        }
        q.confirmedEndpoint = t.confirmation;
      }
      q.previewID = p.reviewID;
      const result = await api.SendChat(q);
      if (!s.sessions.has(id)) return;
      if (!retry) {
        t.depth = "quick";
        t.submitted = { id: result.activeRequestID, draft: q.question };
      }
      t.payload = undefined;
      t.reviewed = undefined;
      merge(t, result.version < t.view.version ? t.view : result);
      await refresh(id);
    } catch (e) {
      t.error = problem(e);
    } finally {
      t.busy = false;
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
    } catch (e) {
      current.error = problem(e);
      draw();
    }
  }
  async function stop() {
    if (!current) return;
    const v = current.view;
    try {
      await api.StopChat(v.threadID, v.activeRequestID);
      await refresh(v.threadID);
    } catch (e) {
      current.error = problem(e);
      draw();
    }
  }
  return {
    current,
    review,
    investigate,
    startInvestigation,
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
    toggleWide: () => edit({ wide: wide ? undefined : sourceKey }),
    toggleSelection: () => edit({ removed: selection ? sourceKey : undefined, wide: undefined }),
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
          : { draft },
      ),
    modelError: current?.error === modelLengthError ? modelLengthError : "",
    model: (model: string) => edit(model.length > 512 ? { error: modelLengthError } : { model }),
    dismiss: () => edit({}),
    retryOpen: () => open(s.wanted),
  };
}
export type ChatController = ReturnType<typeof useChat>;
