/*
Purpose: Show cluster assignments in both entry points.
Used by: Workspace settings and cluster navigation.
Responsibilities: Bind each selection to its reviewed source and snapshot.
Important: Unavailable pins may only be disabled.
*/
import { useState } from "react";
import type { AIRow, AIView } from "../../bindings/internal/desktop/models";
import type { CatalogEntry } from "../connections/api";
import type { AIController } from "../ai/useAISettings";
import { Modal } from "../ui/ReviewDialog";
type Props = { controller: AIController };
function find(view: AIView | undefined, entry: CatalogEntry) {
  return view?.rows?.find(
    ({ target: t }) => t.sourceID === entry.sourceId && t.snapshotID === entry.snapshotId && t.context === entry.context,
  );
}
function effective(view?: AIView, row?: AIRow) {
  const r = row?.resolution;
  if (r?.status === "configured") {
    const p = view?.profiles?.find((p) => p.id === r.profileID);
    if (p) return (row?.mode === "inherit" ? "Default · " : "") + p.name + " · " + r.model;
  }
  return (
    (
      {
        review: "Identity changed · Review required",
        disabled: "AI disabled",
        noDefault: "No application default",
        invalidPin: "Assigned profile unavailable",
      } as Record<string, string>
    )[r?.status ?? ""] ?? "AI unavailable"
  );
}
export function cardAssignment(view: AIView | undefined, entry: CatalogEntry) {
  return effective(view, find(view, entry));
}
function choice(row: AIRow) {
  return row.mode === "profile" ? row.profileID : row.mode;
}
function change(row: AIRow, value: string) {
  const profile = value !== "disabled" && value !== "inherit";
  return { action: "assign", target: row.target, mode: profile ? "profile" : value, profileID: profile ? value : "" };
}
function Selector({
  view,
  row,
  value,
  onChange,
  disabled,
}: {
  view: AIView;
  row: AIRow;
  value: string;
  onChange: (value: string) => void;
  disabled: boolean;
}) {
  return (
    <select
      aria-label={"AI profile for " + row.target.context + " · " + row.target.sourceID}
      value={value}
      disabled={disabled}
      onChange={(e) => onChange(e.target.value)}
    >
      <option value="inherit">Application default</option>
      {view.profiles?.map((p) => (
        <option value={p.id} key={p.id}>
          {p.name} · {p.model}
        </option>
      ))}
      <option value="disabled">Disable AI</option>
    </select>
  );
}
function Edit({ controller: c, row, onClose, absent = false }: Props & { row: AIRow; onClose: () => void; absent?: boolean }) {
  const [base] = useState(c.view!),
    [value, setValue] = useState(choice(row)),
    [error, setError] = useState("");
  const stale = base.revision !== c.view?.revision || base.sourceRevision !== c.view?.sourceRevision;
  async function save() {
    const message = await c.apply(absent ? { action: "disableUnavailable", target: row.target } : change(row, value), base);
    if (message) setError(message);
    else onClose();
  }
  return (
    <Modal
      title={absent ? "Disable AI for unavailable context?" : "AI settings"}
      onCancel={() => {
        if (!c.saving) onClose();
      }}
    >
      <div className="ai-form">
        <strong>{row.target.context}</strong>
        <small>{row.target.sourceID}</small>
        {stale ? (
          <p role="alert">Settings or sources changed. Close and review again.</p>
        ) : (
          <>
            {absent ? (
              <p>This removes the pin. AI stays disabled until you review the current context.</p>
            ) : (
              <>
                <p>{effective(base, row)}</p>
                <Selector view={base} row={row} value={value} onChange={setValue} disabled={c.saving} />
              </>
            )}
            {error && <p role="alert">{error}</p>}
            <button disabled={c.saving || c.loading} className="primary" onClick={() => void save()}>
              {absent ? "Confirm" : "Save"}
            </button>
          </>
        )}
      </div>
    </Modal>
  );
}
export function AssignmentDialog({ controller, entry, onClose }: Props & { entry: CatalogEntry; onClose: () => void }) {
  const row = find(controller.view, entry);
  return row ? (
    <Edit controller={controller} row={row} onClose={onClose} />
  ) : (
    <Modal title="AI settings" onCancel={onClose}>
      Context unavailable. Refresh sources and try again.
    </Modal>
  );
}
function Group({ controller: c, rows, absent = false }: Props & { rows: AIRow[]; absent?: boolean }) {
  const [page, setPage] = useState(0),
    [editing, setEditing] = useState<AIRow>(),
    [error, setError] = useState("");
  const view = c.view!;
  const current = Math.max(0, Math.min(page, Math.ceil(rows.length / 25) - 1));
  async function assign(row: AIRow, value: string) {
    setError(await c.apply(change(row, value), view));
  }
  return (
    <>
      <div className="ai-rows">
        {rows.slice(current * 25, current * 25 + 25).map((row) => {
          const t = row.target;
          return (
            <div className="ai-line" key={JSON.stringify(t)}>
              <div>
                <strong>{t.context}</strong>
                <small>
                  {c.sources.find((s) => s.sourceId === t.sourceID)?.path} · {t.sourceID}
                </small>
                <small>
                  {absent
                    ? row.mode === "profile"
                      ? "Pinned · " + (view.profiles?.find((p) => p.id === row.profileID)?.name ?? "Unavailable")
                      : row.mode === "disabled"
                        ? "AI disabled"
                        : "Application default"
                    : effective(view, row)}
                </small>
              </div>
              {absent ? (
                row.mode === "profile" && <button onClick={() => setEditing(row)}>Disable AI</button>
              ) : row.resolution.status === "review" ? (
                <button onClick={() => setEditing(row)}>Review</button>
              ) : (
                <Selector
                  disabled={c.loading || c.saving || row.resolution.status === "unavailable"}
                  row={row}
                  view={view}
                  value={choice(row)}
                  onChange={(v) => void assign(row, v)}
                />
              )}
            </div>
          );
        })}
      </div>
      {rows.length > 25 && (
        <div className="ai-line">
          <span>
            Page {current + 1} of {Math.ceil(rows.length / 25)}
          </span>
          <button disabled={!current} onClick={() => setPage(current - 1)}>
            Previous
          </button>
          <button disabled={(current + 1) * 25 >= rows.length} onClick={() => setPage(current + 1)}>
            Next
          </button>
        </div>
      )}
      {error && <p role="alert">{error}</p>}
      {editing && <Edit row={editing} absent={absent} controller={c} onClose={() => setEditing(undefined)} />}
    </>
  );
}
export function ClusterAssignments({ controller: c, onClusters }: Props & { onClusters: () => void }) {
  const [query, setQuery] = useState("");
  const view = c.view;
  function match(row: AIRow) {
    const t = row.target;
    return [t.context, t.sourceID, c.sources.find((s) => s.sourceId === t.sourceID)?.path, effective(view, row)]
      .join(" ")
      .toLowerCase()
      .includes(query.toLowerCase());
  }
  const rows = view?.rows?.filter(match) ?? [],
    absent = view?.unavailable?.filter(match) ?? [];
  return (
    <section>
      <div className="ai-line">
        <h2>Cluster assignments</h2>
        <button onClick={onClusters}>View clusters →</button>
      </div>
      <p className="muted">Use the application default, choose a profile or disable AI for a cluster.</p>
      <input
        aria-label="Search assignments"
        placeholder="Search contexts or sources…"
        value={query}
        onChange={(e) => setQuery(e.target.value)}
      />
      {view && (
        <>
          <Group controller={c} rows={rows} key={"current" + query} />
          {!rows.length && <p>{query ? "No matching contexts." : "No current contexts."}</p>}
          {absent.length > 0 && (
            <>
              <h3>Unavailable contexts</h3>
              <Group controller={c} rows={absent} absent key={"absent" + query} />
            </>
          )}
        </>
      )}
    </section>
  );
}
