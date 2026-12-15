/*
Purpose: Present pinned Ask AI conversations in the existing right panel.
Used by: KubeSift Ask AI.
Responsibilities: Support model choice, payload review, cancellation and deliberate target changes.
Important: Keep credentials and conversation content out of diagnostics.
*/
import { useState, useEffect, useRef } from "react";
import { general, targetName, type ChatController } from "./useChat";
import type { AIController } from "./useAISettings";
import { ChatMessage } from "./ChatMessage";
import { AIModelPicker } from "../settings/AIModelPicker";
import { providers } from "../settings/AIProfileDialog";
import { Modal } from "../ui/ReviewDialog";
export function InvestigationPanel({
  onClose,
  onSettings,
  chat,
  settings,
}: {
  onClose: () => void;
  onSettings: () => void;
  chat: ChatController;
  settings: AIController;
}) {
  const [confirm, setConfirm] = useState(false);
  const t = chat.current,
    v = t?.view,
    turns = v?.turns ?? [],
    last = turns[turns.length - 1];
  const history = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (history.current) history.current.scrollTop = history.current.scrollHeight;
  }, [v?.threadID, turns.length]);
  const profile = settings.view?.profiles?.find((p) => p.id === v?.route.profileID && p.revision === v?.route.profileRevision);
  const ep = profile?.endpoint;
  const active = !!v?.activeRequestID,
    disabled = t?.busy || active || v?.status === "blocked" || !profile;
  const bytes = new TextEncoder().encode(t?.draft ?? "").length;
  const selected = v?.target ?? chat.wanted;
  const options = [chat.target, general, ...chat.sessions.map((s) => s.view.target), selected].filter(
    (x, i, list) =>
      list.findIndex(
        (y) => y.general === x.general && y.cluster.sourceID === x.cluster.sourceID && y.cluster.context === x.cluster.context,
      ) === i,
  );
  const pending = chat.sessions.filter((s) => s.view.activeRequestID).length;
  return (
    <aside className="ai-panel chat-panel" tabIndex={-1} aria-label="Ask AI">
      <header>
        <h2>Ask AI</h2>
        {pending > 0 && <small>{pending} active</small>}
        <button aria-label="Close AI panel" onClick={onClose}>
          ×
        </button>
      </header>
      <div className="ai-content chat-body">
        <div className="ai-line">
          <select
            aria-label="Chat target"
            value={options.findIndex(
              (o) =>
                o.general === selected.general &&
                o.cluster.context === selected.cluster.context &&
                o.cluster.sourceID === selected.cluster.sourceID,
            )}
            onChange={(e) => void chat.open(options[Number(e.target.value)])}
          >
            {options.map((o, i) => (
              <option key={i} value={i}>
                {targetName(o)}
              </option>
            ))}
          </select>
          {t && (
            <button
              disabled={t.busy}
              onClick={() => {
                if (turns.length || t.draft || active) setConfirm(true);
                else void chat.reset();
              }}
            >
              New chat
            </button>
          )}
        </div>
        <small className="muted">No live cluster access</small>
        {chat.error && (
          <div role="alert">
            {chat.error} <button onClick={() => void chat.retryOpen()}>Try again</button>
          </div>
        )}
        {v && (
          <div>
            {profile?.name ?? v.route.provider} · {v.route.origin}
            <small>{v.route.destination}</small>
          </div>
        )}
        <button className="chat-link" onClick={onSettings}>
          AI Providers
        </button>
        {t && v && (
          <>
            {profile && ep && v.status !== "blocked" && (
              <fieldset disabled={active || t.busy} className="ai-form">
                <AIModelPicker
                  key={v.threadID + v.route.profileRevision}
                  controller={settings}
                  ready={!active}
                  model={t.model}
                  setModel={chat.model}
                  request={{
                    expectedRevision: settings.view!.revision,
                    profileID: profile.id,
                    endpoint: ep,
                    draftKey: "",
                    confirmedEndpoint: null,
                  }}
                  destination={
                    ep.baseURL === providers[ep.provider].baseURL
                      ? ""
                      : ep.baseURL + (ep.provider === "openrouter" ? "/v1/models/user" : "/v1/models")
                  }
                />
              </fieldset>
            )}
            <div ref={history} className="chat-history" aria-label="Conversation" tabIndex={0}>
              {!turns.length && <p className="muted">Ask about KubeSift, Kubernetes or cloud operations.</p>}
              {turns.map((turn) => (
                <div key={turn.requestID}>
                  <ChatMessage turn={turn} />
                  <button className="chat-link" onClick={() => void chat.sent(turn.requestID)}>
                    View sent payload
                  </button>
                </div>
              ))}
            </div>
            {v.problem && <p role="alert">{v.problem}</p>}
            {v.status === "blocked" && <p>Start a new chat after reviewing the assignment.</p>}
            {t.payload && (
              <div className="chat-payload">
                <strong>{t.sent ? "Sent payload" : "Redacted payload"}</strong>
                <small>{t.payload.destination}</small>
                <pre>{t.payload.body}</pre>
                <button onClick={chat.dismiss}>Close payload</button>
              </div>
            )}
            {!!(t.payload?.omitted ?? v.omitted) && <p>{t.payload?.omitted ?? v.omitted} earlier exchanges omitted from this request.</p>}
            {t.error && <div role="alert">{t.error}</div>}
            {t.waiting && ep && (
              <div className="ai-confirm">
                Send this conversation to {t.payload?.destination} using {ep.auth === "bearer" ? "Bearer" : "x-api-key"}?
                <button disabled={disabled} onClick={() => void chat.submit(t.waiting!, true)}>
                  Confirm and send
                </button>
                <button onClick={chat.dismiss}>Cancel</button>
              </div>
            )}
            <div className="chat-compose">
              <small>Keep secrets out of chat. Detection is limited.</small>
              <textarea
                aria-label="Question"
                placeholder="Ask a question…"
                disabled={active || t.busy || v.status === "blocked"}
                value={t.draft}
                onChange={(e) => chat.draft(e.target.value)}
              />
              <small>{bytes} / 65536 bytes</small>
              <div className="ai-line">
                {active ? (
                  <button className="primary" onClick={() => void chat.stop()}>
                    Stop
                  </button>
                ) : (
                  <>
                    <button
                      className="chat-link"
                      disabled={disabled || !t.draft.trim() || !t.model}
                      onClick={() => void chat.submit("preview")}
                    >
                      View redacted payload
                    </button>
                    {last && last.status !== "complete" && (
                      <button disabled={disabled} onClick={() => void chat.submit("retry")}>
                        Retry
                      </button>
                    )}
                    <button
                      disabled={disabled || !t.draft.trim() || !t.model || !!t.waiting}
                      className="primary"
                      onClick={() => void chat.submit("send")}
                    >
                      Send
                    </button>
                  </>
                )}
              </div>
            </div>
            {confirm && (
              <Modal title="Start a new chat?" onCancel={() => setConfirm(false)}>
                <p>Stop any reply and clear this local conversation and draft. This cannot change provider retention.</p>
                <button
                  onClick={() => {
                    setConfirm(false);
                    void chat.reset();
                  }}
                >
                  Clear chat
                </button>
              </Modal>
            )}
          </>
        )}
      </div>
    </aside>
  );
}
