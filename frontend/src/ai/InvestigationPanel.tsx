/*
Purpose: Present pinned Ask AI conversations in the existing right panel.
Used by: KubeSift Ask AI.
Responsibilities: Support model choice, payload review, cancellation and deliberate target changes.
Important: Keep credentials and conversation content out of diagnostics.
*/
import { useState, useEffect, useLayoutEffect, useRef } from "react";
import { depths, general, targetName, type ChatController } from "./useChat";
import type { AIController } from "./useAISettings";
import { ChatMessage } from "./ChatMessage";
import { AIModelPicker } from "../settings/AIModelPicker";
import { providers } from "../settings/AIProfileDialog";
import { InvestigationReview } from "./InvestigationReview";
import { RunActivity } from "./RunActivity";
import { Modal } from "../ui/ReviewDialog";
import { ChatHistory } from "./ChatHistory";
function fitQuestion(input: HTMLTextAreaElement) {
  input.style.height = "auto";
  input.style.height = input.scrollHeight + "px";
}

export function InvestigationPanel({
  visible = true,
  expanded = false,
  onExpand,
  onClose,
  onResults,
  onSettings,
  onRecover,
  chat,
  settings,
}: {
  visible?: boolean;
  expanded?: boolean;
  onExpand?: (expanded: boolean) => void;
  onClose: () => void;
  onResults?: (resultID?: string) => void;
  onSettings: () => void;
  onRecover?: (action: string) => void;
  chat: ChatController;
  settings: AIController;
}) {
  const [listing, setListing] = useState(false);
  const [showSettings, setShowSettings] = useState(false);
  const t = chat.current,
    v = t?.view,
    turns = v?.turns ?? [],
    last = turns[turns.length - 1];
  useEffect(() => {
    setShowSettings(false);
    setListing(false);
  }, [visible, v?.threadID]);
  const question = useRef<HTMLTextAreaElement>(null);
  const history = useRef<HTMLDivElement>(null);
  const expand = useRef<HTMLButtonElement>(null);
  useLayoutEffect(() => {
    const input = question.current;
    if (!visible || !input) return;
    let width = input.clientWidth;
    const observer = new ResizeObserver(() => {
      if (input.clientWidth !== width) {
        width = input.clientWidth;
        fitQuestion(input);
      }
    });
    observer.observe(input);
    return () => observer.disconnect();
  }, [visible, v?.threadID]);
  useLayoutEffect(() => {
    if (!visible) return;
    if (question.current) fitQuestion(question.current);
  }, [visible, v?.threadID, t?.draft]);
  useLayoutEffect(() => {
    if (!visible) return;
    const pane = history.current;
    if (t && pane) pane.scrollTop = t.scroll ?? pane.scrollHeight;
  }, [visible, expanded, listing, v?.threadID, v?.version, t?.draft]);
  useEffect(() => {
    if (!expanded) return;
    function escape(e: KeyboardEvent) {
      if (e.key !== "Escape" || e.isComposing || e.defaultPrevented || document.querySelector("dialog[open]")) return;
      e.preventDefault();
      e.stopPropagation();
      onExpand?.(false);
      expand.current?.focus();
    }
    document.addEventListener("keydown", escape);
    return () => document.removeEventListener("keydown", escape);
  }, [expanded, onExpand]);
  const profile = settings.view?.profiles?.find((p) => p.id === v?.route.profileID && p.revision === v?.route.profileRevision);
  const ep = profile?.endpoint;
  const active = !!v?.activeRequestID,
    disabled = t?.busy || active || v?.status === "blocked" || !profile;
  const bytes = new TextEncoder().encode(t?.draft ?? "").length;
  const selected = v?.target ?? chat.wanted;
  const options = [chat.target, general, ...chat.sessions.map((s) => s.view.target), selected].filter(
    (x, i, list) =>
      list.findIndex(
        (y) =>
          y.general === x.general &&
          y.cluster.sourceID === x.cluster.sourceID &&
          y.cluster.context === x.cluster.context &&
          y.cluster.snapshotID === x.cluster.snapshotID,
      ) === i,
  );
  const scope = chat.scope;
  const issue = t?.failure ?? (chat.state && chat.state.code !== "ready" && chat.state.code !== "empty" ? chat.state : undefined);
  const ready = !disabled && !!t?.draft.trim() && !chat.review && !chat.modelError && !chat.unavailable;
  const recovery: Record<string, [string, () => void]> = {
    returnToChat: ["Return to " + selected.cluster.context, () => onRecover?.("returnToChat")],
    newHere: ["New chat here", () => void chat.newHere()],
    readsOff: ["Turn off cluster reads", chat.toggleReads],
    originalScope: ["Use original scope", chat.originalScope],
    useScope: ["Use current scope", chat.useScope],
    providers: ["AI Providers", onSettings],
    manage: ["Manage cluster", () => onRecover?.("manage")],
    project: ["Select another project", () => onRecover?.("reselect")],
    reconnect: ["Reconnect", () => onRecover?.("reconnect")],
    reselect: ["Review selection", () => onRecover?.("reselect")],
    newChat: ["New chat", () => void chat.newChat()],
    model: ["Choose model", () => setShowSettings(true)],
    edit: ["Edit question", () => question.current?.focus()],
    history: ["History", () => setListing(true)],
    preview: ["Preview message", () => void chat.submit("preview")],
  };
  const rejected = v?.failure?.code === "noTools" || v?.failure?.code === "noStream";
  const resolved = rejected && (t?.model !== v?.model || (v?.failure?.code === "noTools" && !chat.reads));
  const actions = chat.actions ?? issue?.actions ?? (resolved ? undefined : v?.failure?.actions) ?? chat.setup?.actions;
  const notice = chat.unavailable || issue?.message || (!resolved && (v?.failure?.message || v?.problem));
  const controls = actions?.map((id) => {
    const item = recovery[id];
    return (
      item && (
        <button className="chat-link" key={id} disabled={t?.busy} onClick={item[1]}>
          {item[0]}
        </button>
      )
    );
  });
  // A submitted request keeps its ID until a matching turn arrives. It can fail before then.
  const rejectedHere = rejected && !resolved && !issue && chat.actions?.includes("model");
  const problemInTurn = !t?.submitted?.id && !!v?.problem && last?.run?.stopReason === v.problem && (notice === v.problem || rejectedHere);
  const expandLabel = expanded ? "Restore sidebar" : "Expand chat";
  const pending = chat.sessions.filter((s) => s.view.activeRequestID).length;
  return (
    <aside className="ai-panel chat-panel" tabIndex={-1} aria-label="Ask AI">
      <header>
        <h2>Ask AI</h2>
        {pending > 0 && <small>{pending} active</small>}
        <div className="chat-context">
          <select
            aria-label="Chat target"
            title={targetName(selected)}
            value={options.findIndex(
              (o) =>
                o.general === selected.general &&
                o.cluster.context === selected.cluster.context &&
                o.cluster.snapshotID === selected.cluster.snapshotID &&
                o.cluster.sourceID === selected.cluster.sourceID,
            )}
            onChange={(e) => void chat.open(options[Number(e.target.value)])}
          >
            {options.map((o, i) => (
              <option key={i} value={i}>
                {targetName(o)}
                {options.some((other) => other !== o && targetName(other) === targetName(o)) && o !== chat.target ? " (earlier)" : ""}
              </option>
            ))}
          </select>
          {profile && t && v?.status !== "blocked" && (
            <button
              className="chat-model-picker"
              aria-label="Chat settings"
              aria-haspopup="dialog"
              aria-expanded={showSettings}
              disabled={active}
              aria-disabled={active || t.busy}
              title={`Chat settings · ${profile.name} · ${t.model}`}
              onClick={() => !t.busy && setShowSettings(true)}
            >
              <span>{t.model || "Choose model"}</span> ▾
            </button>
          )}
        </div>
        <button aria-label="History" title="History" aria-expanded={listing} onClick={() => setListing(!listing)}>
          <svg viewBox="0 0 24 24" aria-hidden="true">
            <path d="M3 5v5h5M3.5 10a9 9 0 1 1 2 8M12 7v5l3 2" />
          </svg>
          <span>History</span>
        </button>
        <button aria-label="New chat" title="New chat" disabled={chat.creating} onClick={() => void chat.newChat()}>
          <svg viewBox="0 0 24 24" aria-hidden="true">
            <path d="M12 4v16M4 12h16" />
          </svg>
          <span>New chat</span>
        </button>
        <button aria-label={expandLabel} title={expandLabel} ref={expand} onClick={() => onExpand?.(!expanded)}>
          <svg viewBox="0 0 24 24" aria-hidden="true">
            <path d={expanded ? "M3 9h6V3m6 18v-6h6M9 9 3 3m12 12 6 6" : "M9 3H3v6m12 12h6v-6M3 3l6 6m6 6 6 6"} />
          </svg>
        </button>
        <button aria-label="Close AI panel" title="Close AI panel" onClick={onClose}>
          <svg viewBox="0 0 24 24" aria-hidden="true">
            <path d="m5 5 14 14M19 5 5 19" />
          </svg>
        </button>
      </header>
      <div className="chat-layout">
        <div className="ai-content chat-navigation" hidden={!listing}>
          <ChatHistory key={chat.group} chat={chat} />
        </div>
        <div className="ai-content chat-body">
          {chat.empty && <p>Select a conversation from History or start a new chat.</p>}
          {!v || v.target.general ? <small>No live cluster access</small> : null}
          {chat.error && (
            <div role="alert">
              {chat.error} {chat.setup?.actions?.includes("manage") && controls}{" "}
              <button onClick={() => void chat.retryOpen()}>Try again</button>
            </div>
          )}
          {(!profile || v?.status === "blocked") && (
            <>
              {v && (
                <div>
                  {profile?.name ?? v.route.provider} · {v.route.origin}
                  <small>{v.route.destination}</small>
                </div>
              )}
              <button className="chat-link" onClick={onSettings}>
                AI Providers
              </button>
            </>
          )}
          {t && v && (
            <>
              {visible && showSettings && profile && ep && v.status !== "blocked" && (
                <Modal title="Chat settings" closeLabel="Done" onCancel={() => setShowSettings(false)}>
                  <div className="ai-line">
                    <div>
                      {profile.name} · {v.route.origin}
                      <small>{v.route.destination}</small>
                    </div>
                    <button
                      className="chat-link"
                      onClick={() => {
                        setShowSettings(false);
                        onSettings();
                      }}
                    >
                      AI Providers
                    </button>
                  </div>
                  <fieldset disabled={active || t.busy} className="ai-form chat-settings">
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
                    {chat.modelError && <div role="alert">{chat.modelError}</div>}
                    <label className="chat-hints">
                      <input type="checkbox" checked={!!t.exclude} onChange={chat.toggleExclude} />
                      Exclude earlier messages
                    </label>
                    {!v.target.general && (
                      <label className="chat-hints">
                        <input type="checkbox" checked={chat.reads} onChange={chat.toggleReads} />
                        Allow cluster reads
                      </label>
                    )}
                    {chat.reads && (
                      <>
                        <small>
                          Tools {chat.caps?.tools ?? "unknown"} · Streaming {chat.caps?.streaming ?? "unknown"}
                        </small>
                        <label>
                          Investigation depth
                          <select aria-label="Investigation depth" value={chat.depth} onChange={(e) => chat.setDepth(e.target.value)}>
                            {Object.entries(depths).map(([id, label]) => (
                              <option key={id} value={id}>
                                {label}
                              </option>
                            ))}
                          </select>
                        </label>
                        <small>
                          Limits apply per question. Deeper runs may cost more. Names and status may be shared. Log and event text stay
                          local unless you approve an excerpt.
                        </small>
                        {(scope?.selection || scope?.projectUID) && (
                          <div>
                            <label className="chat-hints">
                              <input type="checkbox" checked={chat.includeHints} onChange={chat.toggleHints} />
                              Include context hints
                            </label>
                            {chat.includeHints && (
                              <small>
                                {[chat.context.platform, chat.context.view, chat.context.container && "Selected container"]
                                  .filter(Boolean)
                                  .join(" · ")}
                              </small>
                            )}
                            {chat.includeHints && chat.canSetWindow && (
                              <label>
                                Time window
                                <select
                                  aria-label="Time window"
                                  value={chat.context.window}
                                  onChange={(e) => chat.setWindow(e.target.value)}
                                >
                                  <option value="">No time hint</option>
                                  {["1h", "6h", "24h"].map((v) => (
                                    <option key={v} value={v}>
                                      Last {v}
                                    </option>
                                  ))}
                                </select>
                              </label>
                            )}
                          </div>
                        )}
                      </>
                    )}
                    <button
                      type="button"
                      className="chat-link"
                      disabled={!ready}
                      onClick={() => {
                        setShowSettings(false);
                        void chat.submit("preview");
                      }}
                    >
                      Preview message
                    </button>
                  </fieldset>
                </Modal>
              )}
              <div
                ref={history}
                onScroll={(e) => {
                  if (!visible) return;
                  const el = e.currentTarget;
                  t.scroll = el.scrollHeight - el.clientHeight - el.scrollTop <= 4 ? null : el.scrollTop;
                }}
                className="chat-history"
                aria-label="Conversation"
                tabIndex={0}
              >
                {!turns.length && (
                  <p className="chat-empty muted">
                    {scope ? "Ask about resources in this scope." : "Ask about KubeSift, Kubernetes or cloud operations."}
                  </p>
                )}
                {turns.map((turn) => (
                  <div key={turn.requestID}>
                    <ChatMessage turn={turn} cite={(id) => void chat.showEvidence(turn.requestID, id)} />
                    <div className="chat-footnote">
                      {turn.investigation ? (
                        <RunActivity turn={turn} chat={chat} onResults={onResults} />
                      ) : (
                        <>
                          {turn.status === "complete" && <small>No live evidence used</small>}
                          <button className="chat-link" onClick={() => void chat.sent(turn.requestID)}>
                            View sent payload
                          </button>
                        </>
                      )}
                      {!active && turn === last && turn.retryable && v.status !== "blocked" && (
                        <button
                          className="chat-link chat-retry"
                          title={turn.investigation ? "Retry with the original question, scope and model" : "Retry this message"}
                          disabled={disabled || !!chat.unavailable || !!turn.investigation !== chat.reads}
                          onClick={() => void chat.submit("retry")}
                        >
                          Retry
                        </button>
                      )}
                    </div>
                  </div>
                ))}
              </div>
              {notice && !active && !t.error && !problemInTurn && <p role="alert">{notice}</p>}
              {!active && actions?.length ? <div className="chat-recovery">{controls}</div> : null}
              {chat.review && <InvestigationReview key={chat.review.review.id} chat={chat} profileName={profile?.name} />}
              {t.evidence && (
                <div className="chat-payload">
                  <strong>
                    {t.evidence.id} · {t.evidence.source}
                  </strong>
                  <small>
                    {t.evidence.target} · {t.evidence.at}
                    {t.evidence.partial ? " · Partial coverage" : ""}
                  </small>
                  <pre>{t.evidence.body}</pre>
                  {t.evidence.local && (
                    <>
                      <small>Local log excerpt · Never sent</small>
                      <pre>{t.evidence.local}</pre>
                    </>
                  )}
                  <button onClick={chat.dismiss}>Close evidence</button>
                </div>
              )}
              {t.payload && (
                <div className="chat-payload">
                  <strong>{t.sent ? "Sent payload" : "Redacted payload"}</strong>
                  <small>{t.payload.destination}</small>
                  {t.payload.omitted > 0 && (
                    <small>
                      {t.payload.omitted} earlier {t.payload.omitted === 1 ? "exchange" : "exchanges"} omitted
                    </small>
                  )}
                  <pre>{t.payload.body}</pre>
                  <button onClick={chat.dismiss}>Close payload</button>
                </div>
              )}
              {t.error && !showSettings && <div role="alert">{t.error}</div>}
              <div className="chat-compose">
                {!active && chat.state?.code === "ready" && (chat.state.included > 0 || chat.state.omitted > 0) && (
                  <small>
                    {chat.state.included} earlier exchanges included
                    {chat.state.omitted > 0 && " · " + chat.state.omitted + " omitted · " + chat.state.omissionReason}
                  </small>
                )}
                {!active && scope && chat.depth !== "quick" && <small>{depths[chat.depth]}</small>}
                <div className="chat-input">
                  <textarea
                    ref={question}
                    aria-label="Question"
                    rows={1}
                    autoCorrect="off"
                    autoCapitalize="none"
                    autoComplete="off"
                    spellCheck={false}
                    placeholder="Ask a question…"
                    onKeyDown={(e) => {
                      if (e.key !== "Enter" || e.shiftKey || e.nativeEvent.isComposing || e.repeat) return;
                      e.preventDefault();
                      if (ready) void chat.submit("send");
                    }}
                    disabled={active || t.busy || v.status === "blocked"}
                    value={t.draft}
                    onChange={(e) => chat.draft(e.target.value)}
                  />
                  {bytes >= 60 * 1024 && <small>{bytes} / 65536 bytes</small>}
                  <div className="chat-actions">
                    {!active && scope && (
                      <div className="agent-scope">
                        {!scope.clusterWide && (
                          <small>
                            {scope.namespace ? "Namespace " + scope.namespace : scope.selection ? "Selected only" : "Choose a scope"}
                          </small>
                        )}
                        {scope.selection && (
                          <small>
                            {scope.selection.kind} {scope.selection.name}
                          </small>
                        )}
                        {chat.hasSelection && (
                          <button className="chat-link" disabled={disabled} onClick={chat.toggleSelection}>
                            {scope.selection ? "Remove selection" : "Use selection"}
                          </button>
                        )}
                        <label>
                          <input type="checkbox" disabled={disabled} checked={scope.clusterWide} onChange={chat.toggleWide} /> Entire
                          cluster
                        </label>
                      </div>
                    )}
                    {active && last?.run && last.requestID === v.activeRequestID && <small>Investigating · {last.run.scopeLabel}</small>}
                    <div className="chat-send">
                      {active ? (
                        <button className="primary" onClick={() => void chat.stop()}>
                          Stop
                        </button>
                      ) : (
                        <>
                          {t.draft.trim() && (
                            <button className="chat-link" disabled={!ready} onClick={() => void chat.submit("preview")}>
                              Preview
                            </button>
                          )}
                          <button className="primary" disabled={!ready} onClick={() => void chat.submit("send")}>
                            Send
                          </button>
                        </>
                      )}
                    </div>
                  </div>
                </div>
                <small className="chat-notice">
                  {chat.reads && profile
                    ? `Each change needs approval. Shares evidence with ${profile.name}, including names in scope. Keep secrets out of chat.`
                    : `${profile ? profile.name + " · " : ""}No cluster reads. Keep secrets out of chat.`}
                </small>
              </div>
            </>
          )}
        </div>
      </div>
    </aside>
  );
}
