/*
Purpose: Manage one cluster without opening a connection.
Used by: Workspace settings and cluster navigation.
Responsibilities: Bind each selection to its reviewed source and snapshot.
Important: Unavailable pins may only be disabled.
*/
import { AIModelPicker } from "./AIModelPicker";
import { providers } from "./AIProfileDialog";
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
type ManageProps = Props & {
  entry: CatalogEntry;
  onLabel: (entry: CatalogEntry, label: string) => Promise<void>;
  onClose: () => void;
};

function ProfileChoice({ controller: c, row, onClose, busy }: Props & { row: AIRow; onClose: () => void; busy: boolean }) {
  const [base] = useState(c.view!);
  const [value, setValue] = useState(choice(row));
  const [model, setModel] = useState(row.modelOverride ?? "");
  const [error, setError] = useState("");
  const profile = base.profiles?.find((p) => p.id === value);
  const ep = profile?.endpoint;
  const inherited = base.profiles?.find((p) => p.id === base.defaultID);
  const stale = base.revision !== c.view?.revision || base.sourceRevision !== c.view?.sourceRevision;
  if (stale) return <p role="alert">Settings or sources changed. Close and review again.</p>;
  const locked = busy || c.loading || c.saving;
  async function save() {
    const message = await c.apply({ ...change(row, value), modelOverride: profile ? model : "" }, base);
    if (message) setError(message);
    else onClose();
  }
  return (
    <fieldset disabled={locked}>
      <label>
        AI profile
        <Selector
          view={base}
          row={row}
          value={value}
          disabled={locked}
          onChange={(next) => {
            setValue(next);
            setModel("");
            setError("");
          }}
        />
      </label>
      {row.resolution.status === "review" && <p role="alert">Identity changed. Review the cluster and save your choice.</p>}
      {value === "inherit" && (
        <small>
          {inherited
            ? [inherited.name, inherited.model, inherited.endpoint.baseURL].join(" · ")
            : "No application default. Add a provider in Settings."}
        </small>
      )}
      {profile && ep && (
        <>
          <small>
            {providers[ep.provider]?.name} · {ep.baseURL}
          </small>
          <AIModelPicker
            key={profile.id}
            controller={c}
            ready={!locked}
            model={model}
            setModel={setModel}
            request={{ expectedRevision: base.revision, profileID: profile.id, endpoint: ep, draftKey: "", confirmedEndpoint: null }}
            destination={
              providers[ep.provider]?.baseURL === ep.baseURL
                ? ""
                : ep.baseURL + (ep.provider === "openrouter" ? "/v1/models/user" : "/v1/models")
            }
          />
          <small>{model ? "Only this cluster will use " + model + "." : "Using the profile model · " + profile.model}</small>
          {model && <button onClick={() => setModel("")}>Use profile model</button>}
        </>
      )}
      {error && <p role="alert">{error}</p>}
      <div className="ai-line">
        <button
          className="primary"
          disabled={locked || (!profile && value !== "inherit" && value !== "disabled")}
          onClick={() => void save()}
        >
          Save
        </button>
      </div>
    </fieldset>
  );
}

export function AssignmentDialog({ controller: c, entry, onLabel, onClose }: ManageProps) {
  const [label, setLabel] = useState(entry.environment ?? "");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [saved, setSaved] = useState(false);
  const row = find(c.view, entry);
  const current = c.sources
    .find((s) => s.sourceId === entry.sourceId)
    ?.contexts?.find((e) => e.context === entry.context && e.snapshotId === entry.snapshotId);
  async function saveLabel() {
    setBusy(true);
    setError("");
    try {
      await onLabel(entry, label);
      setSaved(true);
    } catch {
      setError("Could not save the label. Reload the file and try again.");
    } finally {
      setBusy(false);
    }
  }
  return (
    <Modal
      title="Manage cluster"
      onCancel={() => {
        if (!busy && !c.saving) onClose();
      }}
    >
      <div className="ai-form">
        <strong>{entry.context}</strong>
        <small>{entry.sourceDisplay}</small>
        {!current ? (
          <p role="alert">This cluster changed. Close and select it again.</p>
        ) : (
          <>
            <label>
              Custom label
              <input
                aria-label="Custom label"
                maxLength={30}
                value={label}
                disabled={busy || c.saving}
                placeholder="e.g. Development"
                onChange={(e) => {
                  setLabel(e.target.value);
                  setSaved(false);
                }}
              />
            </label>
            <div className="ai-line">
              <button disabled={busy || c.saving} onClick={() => void saveLabel()}>
                Save label
              </button>
              {saved ? (
                <small role="status">Label saved</small>
              ) : (
                current.labelNeedsReview && <small>Identity changed. Review this label.</small>
              )}
            </div>
            {error && <p role="alert">{error}</p>}
            {row ? (
              <ProfileChoice controller={c} row={row} busy={busy} onClose={onClose} />
            ) : (
              <p>{c.loading ? "Loading AI settings…" : "AI settings unavailable. Check Providers in Settings."}</p>
            )}
          </>
        )}
      </div>
    </Modal>
  );
}

export function UnavailableAssignments({ controller: c }: Props) {
  const rows = c.view?.unavailable ?? [];
  const [page, setPage] = useState(0);
  const [editing, setEditing] = useState<{ row: AIRow; base: AIView }>();
  const [error, setError] = useState("");
  if (!rows.length) return null;
  const current = Math.max(0, Math.min(page, Math.ceil(rows.length / 25) - 1));
  function description(row: AIRow, view: AIView) {
    const source = c.sources.find((s) => s.sourceId === row.target.sourceID)?.path || row.target.sourceID;
    const profile = view.profiles?.find((p) => p.id === row.profileID);
    return profile ? [source, profile.name, row.modelOverride || profile.model].join(" · ") : source;
  }
  async function disable() {
    if (!editing) return;
    const message = await c.apply({ action: "disableUnavailable", target: editing.row.target }, editing.base);
    if (message) setError(message);
    else setEditing(undefined);
  }
  return (
    <section className="unavailable-clusters">
      <h2>Unavailable clusters</h2>
      <div className="ai-rows">
        {rows.slice(current * 25, current * 25 + 25).map((row) => (
          <div className="ai-line" key={JSON.stringify(row.target)}>
            <div>
              <strong>{row.target.context}</strong>
              <small>{description(row, c.view!)}</small>
            </div>
            {row.mode === "profile" ? (
              <button
                onClick={() => {
                  setError("");
                  setEditing({ row, base: c.view! });
                }}
              >
                Disable AI
              </button>
            ) : (
              <small>AI unavailable</small>
            )}
          </div>
        ))}
      </div>
      {rows.length > 25 && (
        <div className="ai-line">
          <button disabled={!current} onClick={() => setPage(current - 1)}>
            Previous
          </button>
          <span>
            Page {current + 1} of {Math.ceil(rows.length / 25)}
          </span>
          <button disabled={(current + 1) * 25 >= rows.length} onClick={() => setPage(current + 1)}>
            Next
          </button>
        </div>
      )}
      {editing && (
        <Modal
          title="Disable AI for unavailable cluster?"
          onCancel={() => {
            if (!c.saving) setEditing(undefined);
          }}
        >
          <p>
            {editing.row.target.context} · {description(editing.row, editing.base)}
          </p>
          <p>This removes its assigned profile. AI stays disabled until you review the current context.</p>
          {error && <p role="alert">{error}</p>}
          <button disabled={c.saving || c.loading} onClick={() => void disable()}>
            Confirm
          </button>
        </Modal>
      )}
    </section>
  );
}
