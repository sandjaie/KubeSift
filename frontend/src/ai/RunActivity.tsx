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
  const finished = turn.status === "complete" && !d;
  const budget = (
    <small>
      Read-only · {r.depth} · {r.remainingCalls} {r.remainingCalls === 1 ? "read" : "reads"} left · {r.remainingSubmissions}{" "}
      {r.remainingSubmissions === 1 ? "request" : "requests"} left
    </small>
  );
  return (
    <div className="run-activity">
      <div role="status">
        {!finished && <strong>{r.scopeLabel}</strong>}
        {!finished && budget}
        {r.partial && <small>Partial coverage</small>}
        {r.unverified && <small>Unverified answer · Missing or unknown evidence reference</small>}
        {r.stopReason && r.stopReason !== "Completed" && <small>{r.stopReason}</small>}
        {!r.stopReason && r.deadline && <small>Deadline {new Date(r.deadline).toLocaleTimeString()}</small>}
        {!finished && r.activity?.length ? <small>{r.activity[r.activity.length - 1]}</small> : null}
      </div>
      <details>
        <summary>Investigation details{finished && " · " + r.scopeLabel}</summary>
        {finished && budget}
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
