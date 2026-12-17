/*
Purpose: Select a catalog model or enter an exact ID.
Used by: Workspace settings and cluster navigation.
Responsibilities: Handle explicit catalog requests and local keyboard filtering.
Important: Discard obsolete requests and require consent for a custom destination.
*/
import { useId, useEffect, useRef, useState } from "react";
import type { Catalog, DiscoveryRequest } from "../../bindings/internal/ai/models";
import { failure, type AIController } from "../ai/useAISettings";
export function AIModelPicker({
  controller: { discover, cancel },
  request,
  model,
  setModel,
  destination,
  ready,
}: {
  controller: AIController;
  request: DiscoveryRequest;
  model: string;
  setModel: (id: string) => void;
  destination: string;
  ready: boolean;
}) {
  const prefix = useId();
  const [catalog, setCatalog] = useState<Catalog>();
  const [open, setOpen] = useState(false),
    [loading, setLoading] = useState(false);
  const [error, setError] = useState(""),
    [index, setIndex] = useState(-1);
  const [consent, setConsent] = useState(false),
    [ask, setAsk] = useState(false);
  const seq = useRef(0),
    active = useRef("");
  function stop() {
    ++seq.current;
    if (active.current) void cancel(active.current).catch(() => {});
    active.current = "";
  }
  useEffect(() => stop, [cancel]);
  async function list(confirmed = false) {
    if (!ready) return;
    if (destination && !confirmed && !consent) {
      setAsk(true);
      return;
    }
    setConsent(true);
    setAsk(false);
    stop();
    const current = seq.current,
      id = crypto.randomUUID();
    active.current = id;
    setOpen(true);
    setLoading(true);
    setError("");
    setCatalog(undefined);
    setIndex(-1);
    try {
      const result = await discover(id, { ...request, confirmedEndpoint: destination ? request.endpoint : null });
      if (seq.current === current) setCatalog(result);
    } catch (e) {
      if (seq.current === current) setError(failure(e));
    } finally {
      if (seq.current === current) {
        active.current = "";
        setLoading(false);
      }
    }
  }
  const query = model.toLowerCase();
  const results = (catalog?.models ?? []).filter((m) => (m.id + " " + m.name).toLowerCase().includes(query));
  function choose(id: string) {
    setModel(id);
    setOpen(false);
    setIndex(-1);
  }
  function show() {
    setOpen(true);
    if (!catalog && !loading && !error) void list();
  }
  return (
    <div>
      <label htmlFor={prefix + "-model"}>Model</label>
      <div className="ai-line">
        <input
          id={prefix + "-model"}
          aria-label="Model"
          role="combobox"
          aria-expanded={open}
          aria-controls={prefix + "-results"}
          aria-autocomplete="list"
          aria-activedescendant={open && results[index] ? prefix + "-option-" + index : undefined}
          placeholder="Search or enter a model ID"
          value={model}
          onChange={(e) => {
            setModel(e.target.value);
            setIndex(-1);
            setOpen(true);
          }}
          onClick={show}
          onKeyDown={(e) => {
            if (e.key === "Escape" && (open || ask)) {
              e.preventDefault();
              e.stopPropagation();
              setOpen(false);
              setAsk(false);
            }
            if (e.key === "ArrowDown" || e.key === "ArrowUp") {
              e.preventDefault();
              if (!open) show();
              const next = Math.max(0, Math.min(results.length - 1, index + (e.key === "ArrowDown" ? 1 : -1)));
              setIndex(next);
              document.getElementById(prefix + "-option-" + next)?.scrollIntoView?.({ block: "nearest" });
            }
            if (e.key === "Enter" && open && results[index]) {
              e.preventDefault();
              choose(results[index].id);
            }
          }}
        />
        {model && <button onClick={() => choose("")}>Clear</button>}
        <button disabled={!ready} onClick={() => void list()}>
          Refresh
        </button>
      </div>
      {ask && (
        <div className="ai-confirm">
          Send the key for {request.endpoint.provider} to {destination} using {request.endpoint.auth === "bearer" ? "Bearer" : "x-api-key"}?
          <div className="ai-line">
            <button onClick={() => void list(true)}>List models</button>
            <button onClick={() => setAsk(false)}>Enter manually</button>
          </div>
        </div>
      )}
      {loading && <span role="status">Loading models…</span>}
      {error && <p role="alert">{error}</p>}
      <div id={prefix + "-results"} role="listbox" className="ai-results" hidden={!open}>
        {results.map((m, i) => (
          <button
            id={prefix + "-option-" + i}
            key={m.id}
            tabIndex={-1}
            role="option"
            aria-selected={index === i}
            onClick={() => choose(m.id)}
          >
            {m.id} {m.name !== m.id && m.name}
          </button>
        ))}
      </div>
      {open && catalog && !results.length && <small>No matching models. Enter an ID manually.</small>}
      {catalog?.truncated && <small>Partial list. Enter a missing ID manually.</small>}
      <small>Manual IDs are unverified. Saving never runs a model.</small>
    </div>
  );
}
