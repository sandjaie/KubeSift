/*
Purpose: Review the exact initial request before starting a read-only investigation.
Used by: KubeSift read-only investigations.
Responsibilities: Show scope, destination, billable limits and a separate gateway confirmation.
Important: Keep private data local and use explicit targets.
*/
import { useState } from "react";
import { Modal } from "../ui/ReviewDialog";
import { depths, targetName, type ChatController } from "./useChat";
export function InvestigationReview({ chat, profileName }: { chat: ChatController; profileName?: string }) {
  const [confirmed, set] = useState(false);
  if (!chat.review || !chat.current) return null;
  const { review: r, request: q } = chat.review;
  const gateway = !!chat.review.gateway && chat.review.gateway !== chat.current.confirmedGateway;
  const p = q.scope.selection;
  return (
    <Modal title="Review investigation" onCancel={chat.dismiss}>
      <p>{q.question}</p>
      <div className="frozen-target">
        {targetName(chat.current.view.target)} · {q.scope.clusterWide ? "Entire cluster" : q.scope.namespace || "Selected object only"}
        {p && (
          <div>
            {p.apiVersion} · {p.kind} · {p.namespace ? p.namespace + "/" : ""}
            {p.name}
          </div>
        )}
      </div>
      <p>
        {profileName && profileName + " · "}
        {r.endpoint.provider} · {q.model}
        <br />
        {r.payload.destination}
      </p>
      <p>{r.sharing}</p>
      <p>
        Tools {r.capabilities?.tools ?? "unknown"} · Streaming {r.capabilities?.streaming ?? "unknown"} · Text{" "}
        {r.capabilities?.text ?? "unknown"} · Multiple calls {r.capabilities?.multiple ?? "unknown"} · Structured output{" "}
        {r.capabilities?.structured ?? "unknown"}
      </p>
      <p>
        Context hints ·{" "}
        {[q.hints.platform, q.hints.view, q.hints.container && "Selected container", q.hints.window && "Last " + q.hints.window]
          .filter(Boolean)
          .join(" · ") || "None"}
      </p>
      <p>{depths[chat.depth]} maximum. Each page holds up to 50 entries. Each result is limited to 8 KiB.</p>
      <details>
        <summary>First request</summary>
        <pre>{r.payload.body}</pre>
      </details>
      <p>Later requests depend on the model’s reads. Inspect each sent request in the conversation.</p>
      {gateway && (
        <label>
          <input type="checkbox" checked={confirmed} onChange={(e) => set(e.target.checked)} /> Confirm this gateway for investigations in
          this chat using {r.endpoint.auth === "bearer" ? "Bearer" : "x-api-key"} authentication
        </label>
      )}
      <div className="ai-line">
        <button
          className="primary"
          disabled={chat.current.busy || (gateway && !confirmed)}
          onClick={() => void chat.startInvestigation(confirmed)}
        >
          Investigate once
        </button>
      </div>
    </Modal>
  );
}
