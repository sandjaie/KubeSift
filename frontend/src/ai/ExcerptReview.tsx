/*
Purpose: Review an exact diagnostic excerpt in the current conversation.
Used by: RunActivity while the native agent waits for consent.
Responsibilities: Display the destination, selection and screened text before sharing.
Important: Only the native preview ID authorizes submission.
*/
import { useRef, useState } from "react";
import type { ExcerptPreview } from "../../bindings/internal/ai/models";
import { api } from "./api";

export function ExcerptReview({ thread, request, preview: p }: { thread: string; request: string; preview: ExcerptPreview }) {
  const [item, setItem] = useState(p.item);
  const [first, setFirst] = useState(String(p.first));
  const [last, setLast] = useState(String(p.last));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState(false);
  const claimed = useRef(false);
  const changed = p.unavailable || item !== p.item || Number(first) !== p.first || Number(last) !== p.last;
  const knownRange = item === p.item && !p.unavailable;
  const valid =
    Number.isInteger(Number(first)) &&
    Number.isInteger(Number(last)) &&
    Number(first) > 0 &&
    Number(last) >= Number(first) &&
    (!knownRange || Number(first) <= p.lines) &&
    Number(last) <= 16384;
  async function submit(allow?: boolean) {
    if (claimed.current) return;
    claimed.current = true;
    setBusy(true);
    setError(false);
    try {
      if (allow === undefined) await api.PreviewExcerpt(thread, request, p.evidence, item, Number(first), Number(last));
      else await api.DecideExcerpt(thread, request, p.id, allow);
    } catch {
      claimed.current = false;
      setBusy(false);
      setError(true);
    }
  }
  return (
    <div className="ai-confirm">
      <strong>Share diagnostic excerpt?</strong>
      <p>
        {p.source} · {p.evidence} · item {p.item} · {p.target} · {p.at}
      </p>
      <p>
        {p.model} · {p.destination}
      </p>
      <div className="ai-line">
        {p.eventItems && p.eventItems.length > 1 && (
          <label>
            Event item
            <select
              aria-label="Event item"
              value={item}
              disabled={busy}
              onChange={(event) => {
                setItem(Number(event.target.value));
                setFirst("1");
                setLast("20");
              }}
            >
              {p.eventItems.map((index) => (
                <option key={index} value={index}>
                  {index}
                </option>
              ))}
            </select>
          </label>
        )}
        <label>
          First line{" "}
          <input
            type="number"
            min={1}
            max={knownRange ? p.lines : 16384}
            value={first}
            disabled={busy}
            onChange={(e) => setFirst(e.target.value)}
          />
        </label>
        <label>
          Last line{" "}
          <input
            type="number"
            min={1}
            max={knownRange ? p.lines : 16384}
            value={last}
            disabled={busy}
            onChange={(e) => setLast(e.target.value)}
          />
        </label>
        {changed && (
          <button disabled={busy || !valid} onClick={() => void submit()}>
            Update preview
          </button>
        )}
      </div>
      {changed ? (
        <p>Update the preview before sharing.</p>
      ) : (
        <>
          {p.truncated && <small>Truncated · up to 20 lines or 4 KiB</small>}
          <pre className="yaml-view" tabIndex={0}>
            {p.text}
          </pre>
        </>
      )}
      <p>Only this text will be shared. It may be sent again in later requests during this run. Decline to continue with metadata.</p>
      {(error || p.unavailable) && (
        <p role="alert">This preview is unavailable. Check the event or line range and update the preview, or decline.</p>
      )}
      <div className="ai-line">
        <button disabled={busy || changed || error || !p.id} onClick={() => void submit(true)}>
          Share for this run
        </button>
        <button disabled={busy} onClick={() => void submit(false)}>
          Decline
        </button>
      </div>
    </div>
  );
}
