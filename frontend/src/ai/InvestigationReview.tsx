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
  const gateway = r.needsGateway;
  const p = q.scope?.selection;
  return (
    <Modal title="Review message" onCancel={chat.dismiss}>
      <p>{q.question}</p>
      <div className="frozen-target">
        {targetName(chat.current.view.target)} ·{" "}
        {!q.scope ? "No cluster reads" : q.scope.clusterWide ? "Entire cluster" : q.scope.namespace || "Selected object only"}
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
        Tools {r.state.capabilities?.tools ?? "unknown"} · Streaming {r.state.capabilities?.streaming ?? "unknown"} · Text{" "}
        {r.state.capabilities?.text ?? "unknown"} · Multiple calls {r.state.capabilities?.multiple ?? "unknown"} · Structured output{" "}
        {r.state.capabilities?.structured ?? "unknown"}
      </p>
      {q.allowReads && (
        <>
          <p>
            Context hints ·{" "}
            {[
              q.context.platform,
              q.context.view,
              q.context.container && "Selected container",
              q.context.window && "Last " + q.context.window,
            ]
              .filter(Boolean)
              .join(" · ") || "None"}
          </p>
          <p>Each change needs its own confirmation. Sharing a redacted log or event excerpt requires a separate decision.</p>
          <p>{depths[chat.depth]} maximum. Each page holds up to 50 entries. Each result is limited to 8 KiB.</p>
        </>
      )}
      <p>
        {r.state.included} earlier exchanges included · {r.state.omitted} omitted {r.state.omissionReason}
      </p>
      <details>
        <summary>First request</summary>
        <pre>{r.payload.body}</pre>
      </details>
      {q.allowReads && <p>Later requests depend on the model’s reads. Inspect each sent request in the conversation.</p>}
      {gateway && (
        <label>
          <input type="checkbox" checked={confirmed} onChange={(e) => set(e.target.checked)} /> Confirm this gateway for{" "}
          {q.allowReads ? "cluster reads" : "messages without reads"} in this chat using{" "}
          {r.endpoint.auth === "bearer" ? "Bearer" : "x-api-key"} authentication
        </label>
      )}
      <div className="ai-line">
        <button className="primary" disabled={chat.current.busy || (gateway && !confirmed)} onClick={() => void chat.confirm(confirmed)}>
          Confirm and send
        </button>
      </div>
    </Modal>
  );
}
