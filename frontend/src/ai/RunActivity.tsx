/*
Purpose: Display local investigation progress and per-step payloads.
Used by: KubeSift chat.
Responsibilities: Offer single-use decisions and scoped evidence inspection.
Important: Keep private data local and use explicit targets.
*/
import type { Turn } from "../../bindings/internal/ai/models";
import { ExcerptReview } from "./ExcerptReview";
import { OperatorPlan } from "./OperatorPlan";
import { depths, type ChatController } from "./useChat";
export function RunActivity({ turn, chat, onResults }: { turn: Turn; chat: ChatController; onResults?: (resultID?: string) => void }) {
  const r = turn.run;
  if (!r) return null;
  const turns = chat.current?.view.turns;
  const last = turns?.[turns.length - 1]?.requestID === turn.requestID;
  const d = r.pending;
  const running = turn.status === "streaming" || !!d;
  const reason = r.stopReason && r.stopReason !== "Completed" ? r.stopReason : "";
  const budget = (
    <small>
      {r.depth} · {r.remainingCalls} {r.remainingCalls === 1 ? "tool" : "tools"} left · {r.remainingSubmissions}{" "}
      {r.remainingSubmissions === 1 ? "request" : "requests"} left
    </small>
  );
  return (
    <div className="run-activity">
      {reason && <div role={turn.status === "cancelled" ? "status" : "alert"}>{reason}</div>}
      {!reason && !running && turn.status !== "complete" && <small>Reply incomplete</small>}
      <div role="status">
        {!running && !r.plan && !r.readStarted && turn.status === "complete" && <small>No live evidence used</small>}
        {r.partial && !reason.includes("Coverage is incomplete") && <small>Partial coverage</small>}
        {r.unverified && <small>Unverified answer · Missing, unknown or mismatched evidence reference</small>}
        {running && (
          <>
            {budget}
            {r.deadline && (
              <small>
                {r.excerpt ? "Investigation paused · Review expires" : "Deadline"} {new Date(r.deadline).toLocaleTimeString()}
              </small>
            )}
            {!!r.activity?.length && <small>{r.activity[r.activity.length - 1]}</small>}
          </>
        )}
      </div>
      {r.plan && (
        <OperatorPlan
          plan={r.plan}
          onReview={last ? chat.reviewAction : undefined}
          onReject={last ? chat.rejectAction : undefined}
          onContinue={last ? chat.continueAction : undefined}
          limits={depths[chat.depth]}
          onResults={onResults}
        />
      )}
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
      {r.excerpt &&
        last &&
        chat.current &&
        (chat.canReviewExcerpt ? (
          <ExcerptReview key={r.excerpt.id} preview={r.excerpt} thread={chat.current.view.threadID} request={turn.requestID} />
        ) : (
          <p role="status">Return to the original scope and model to review this excerpt, or stop the run.</p>
        ))}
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
