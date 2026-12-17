/*
Purpose: Display local investigation progress and per-step payloads.
Used by: KubeSift read-only investigations.
Responsibilities: Offer single-use decisions and scoped evidence inspection.
Important: Keep private data local and use explicit targets.
*/
import type { Turn } from "../../bindings/internal/ai/models";
import type { ChatController } from "./useChat";
export function RunActivity({ turn, chat }: { turn: Turn; chat: ChatController }) {
  const r = turn.run;
  if (!r) return null;
  const d = r.pending;
  const running = turn.status === "streaming" || !!d;
  const reason = r.stopReason && r.stopReason !== "Completed" ? r.stopReason : "";
  const budget = (
    <small>
      Read-only · {r.depth} · {r.remainingCalls} {r.remainingCalls === 1 ? "read" : "reads"} left · {r.remainingSubmissions}{" "}
      {r.remainingSubmissions === 1 ? "request" : "requests"} left
    </small>
  );
  return (
    <div className="run-activity">
      {reason && <div role={turn.status === "cancelled" ? "status" : "alert"}>{reason}</div>}
      {!reason && !running && turn.status !== "complete" && <small>Reply incomplete</small>}
      <div role="status">
        {!running && !r.readStarted && turn.status === "complete" && <small>No live evidence used</small>}
        {r.partial && !reason.includes("Coverage is incomplete") && <small>Partial coverage</small>}
        {r.unverified && <small>Unverified answer · Missing or unknown evidence reference</small>}
        {running && (
          <>
            {budget}
            {r.deadline && <small>Deadline {new Date(r.deadline).toLocaleTimeString()}</small>}
            {!!r.activity?.length && <small>{r.activity[r.activity.length - 1]}</small>}
          </>
        )}
      </div>
      <details>
        <summary>Investigation details{!running && r.scopeLabel && " · " + r.scopeLabel}</summary>
        {running && <small>{r.scopeLabel}</small>}

        {!running && budget}
        {r.activity?.map((a, i) => (
          <small key={i}>{a}</small>
        ))}
        <div className="ai-line">
          {r.evidenceIDs?.map((id) => (
            <button key={id} className="chat-link" onClick={() => void chat.showEvidence(turn.requestID, id)}>
              Evidence {id}
            </button>
          ))}
        </div>
        <div className="ai-line">
          {Array.from({ length: r.steps }, (_, i) => (
            <button key={i} className="chat-link" onClick={() => void chat.showStep(turn.requestID, i)}>
              Sent {i + 1}
            </button>
          ))}
        </div>
      </details>
      {d && (
        <div className="ai-confirm">
          <strong>
            {d.operation} · {d.target}
          </strong>
          <p>{d.reason}</p>
          <button disabled={!!chat.current?.decision} onClick={() => void chat.decideRead(d.id, true)}>
            Allow once
          </button>
          <button disabled={!!chat.current?.decision} onClick={() => void chat.decideRead(d.id, false)}>
            Decline
          </button>
        </div>
      )}
    </div>
  );
}
