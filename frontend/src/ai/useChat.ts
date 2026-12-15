/*
Purpose: Keep in-memory drafts and pinned views across navigation.
Used by: KubeSift Ask AI.
Responsibilities: Reconcile native updates by thread and version and require fresh request review.
Important: Keep credentials and conversation content out of diagnostics.
*/
import { useEffect, useReducer, useRef } from "react";
import { Events } from "@wailsio/runtime";
import { api } from "./api";
import type { AIController } from "./useAISettings";
import type { ChatTarget, ChatView, Hints, Payload, Submission, Endpoint } from "../../bindings/internal/ai/models";
import { providers } from "../settings/AIProfileDialog";
export const general: ChatTarget = { general: true, cluster: { sourceID: "", context: "", snapshotID: "" } };
export function targetName(t: ChatTarget) {
  return t.general ? "General" : t.cluster.context + " · " + t.cluster.sourceID;
}
function matches(a: ChatTarget, b: ChatTarget) {
  return a.general === b.general && a.cluster.context === b.cluster.context && a.cluster.sourceID === b.cluster.sourceID;
}
type Session = {
  view: ChatView;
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
  return /^(Chat |AI is |Set up |Request changed|Shorten |Possible sensitive|Enter a |Confirm this |Invalid provider|Wait for |Settings or sources|No sent |AI configuration)/.test(
    s,
  )
    ? s
    : "Chat unavailable. Review AI Providers and try again.";
}
export function useChat(settings: AIController, target: ChatTarget, hints: Hints) {
  const [, draw] = useReducer((x) => x + 1, 0);
  const state = useRef({
    sessions: new Map<string, Session>(),
    selected: "",
    opening: 0,
    pending: new Map<string, number>(),
    atCapacity: false,
    error: "",
    reads: new Map<string, boolean>(),
    wanted: target,
  });
  const s = state.current;
  const live = useRef({ target, hints, settings });
  live.current = { target, hints, settings };
  const current = s.sessions.get(s.selected);
  function merge(t: Session, v: ChatView) {
    if (v.threadID !== t.view.threadID || v.version < t.view.version || !s.sessions.has(v.threadID)) return;
    t.view = v;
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
        merge(t, await api.ViewChat(id));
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
  async function open(next?: ChatTarget) {
    const epoch = ++s.opening;
    if (!next && s.selected) {
      await refresh(s.selected);
      return;
    }
    const desired = next ?? (s.error ? s.wanted : target);
    s.wanted = desired;
    s.error = "";
    const old = Array.from(s.sessions.values()).find((t) => matches(t.view.target, desired));
    s.selected = old?.view.threadID ?? "";
    draw();
    if (old) {
      await refresh(s.selected);
      return;
    }
    // Keep background opens addressable, but ignore superseded opens for the same target.
    const key = JSON.stringify([desired.general, desired.cluster.sourceID, desired.cluster.context]);
    s.pending.set(key, epoch);
    try {
      const v = await api.OpenChat(desired);
      if (s.pending.get(key) !== epoch) return;
      if (!s.sessions.has(v.threadID)) s.sessions.set(v.threadID, { view: v, draft: "", model: v.model, busy: false, error: "" });
      if (epoch === s.opening) s.selected = v.threadID;
    } catch (e) {
      if (epoch === s.opening) {
        s.error = problem(e);
        if (s.error.startsWith("Chat capacity reached")) s.atCapacity = true;
      }
    } finally {
      if (s.pending.get(key) === epoch) s.pending.delete(key);
    }
    draw();
  }
  async function reset() {
    if (!current) return;
    const id = current.view.threadID;
    current.busy = true;
    draw();
    try {
      await api.ResetChat(id);
      s.sessions.delete(id);
      const freeSlot = s.atCapacity;
      s.atCapacity = false;
      if (s.selected === id) {
        s.selected = "";
        s.wanted = matches(current.view.target, live.current.target) ? live.current.target : current.view.target;
        if (freeSlot) s.error = "Chat cleared. Choose another target or try again to reopen this chat.";
        else await open(s.wanted);
      }
    } catch (e) {
      current.error = problem(e);
    } finally {
      current.busy = false;
      draw();
    }
  }
  function edit(fields: Partial<Session>) {
    if (current) {
      Object.assign(current, { error: "", payload: undefined, waiting: undefined, ...fields });
      draw();
    }
  }
  async function submit(mode: "preview" | "send" | "retry", confirm = false) {
    const t = current;
    if (!t || t.busy || t.view.activeRequestID || t.view.status === "blocked") return;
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
      if (s.selected !== id || !s.sessions.has(id) || (t.view.status as string) === "blocked") return;
      const changed =
        t.reviewed && (p.body !== t.reviewed.body || p.destination !== t.reviewed.destination || p.model !== t.reviewed.model);
      const needsNotice = p.omitted > 0 && t.reviewed?.omitted !== p.omitted;
      if (mode === "preview" || changed || needsNotice || JSON.stringify(validHints()) !== JSON.stringify(q.hints)) {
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
      if (!retry) t.submitted = { id: result.activeRequestID, draft: q.question };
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
      const p = await api.SentChat(current.view.threadID, req);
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
    open,
    reset,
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
    model: (model: string) => edit(model.length > 512 ? { error: "Enter a shorter model ID." } : { model }),
    dismiss: () => edit({}),
    retryOpen: () => open(s.wanted),
  };
}
export type ChatController = ReturnType<typeof useChat>;
