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
  return (
    <div className="run-activity">
      <strong>{r.scopeLabel}</strong>
      <small role="status">
        Read-only · {r.depth} · {r.remainingCalls} {r.remainingCalls === 1 ? "read" : "reads"} left · {r.remainingSubmissions}{" "}
        {r.remainingSubmissions === 1 ? "request" : "requests"} left{r.partial ? " · Partial coverage" : ""}
      </small>
      {r.stopReason ? <small>{r.stopReason}</small> : r.deadline && <small>Deadline {new Date(r.deadline).toLocaleTimeString()}</small>}
      {r.activity?.map((a, i) => (
        <small key={i}>{a}</small>
      ))}
      {r.unverified && <small>Unverified answer · Missing or unknown evidence reference</small>}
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
