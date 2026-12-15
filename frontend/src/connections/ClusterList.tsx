/*
Purpose: Let users find and explicitly open configured Kubernetes contexts.
Used by: Product entry and cluster selector.
Responsibilities: Distinguish source groups and show safe catalog failures without connecting at startup.
Important: Configuration actions belong in Settings, never inline credential forms.
*/
import { useState } from "react";
import type { CatalogEntry, SourceResult } from "./api";
import type { ConnectionTab } from "./model";
import { tabKey } from "./state";
import { ConnectionStatus } from "./ConnectionStatus";
import type { AIView } from "../../bindings/internal/desktop/models";
import { cardAssignment } from "../settings/ClusterAssignments";
export function ClusterList({
  aiView,
  onManage,
  sources,
  connections,
  onSelect,
  onSettings,
  loading,
  error,
}: {
  aiView?: AIView;
  onManage?: (entry: CatalogEntry) => void;
  sources: SourceResult[];
  connections: Record<string, ConnectionTab>;
  onSelect: (entry: CatalogEntry) => void;
  onSettings: () => void;
  loading: boolean;
  error: string;
}) {
  const [query, setQuery] = useState("");
  const defaults = new Map(sources.find((s) => s.sourceId === "default")?.contexts?.map((e) => [e.context, e]));
  // Never collapse a context just because its name matches another file.
  const copies = new Map<string, CatalogEntry[]>();
  const entries = sources.flatMap((source) =>
    (source.contexts ?? []).filter((entry) => {
      const primary = defaults.get(entry.context);
      if (!source.duplicateDefault || !primary || primary.endpoint !== entry.endpoint || primary.namespace !== entry.namespace) return true;
      const list = copies.get(entry.context) ?? [];
      list.push(entry);
      copies.set(entry.context, list);
      return false;
    }),
  );
  const matches = (entry: CatalogEntry) =>
    [entry.context, entry.sourceDisplay, entry.environment].join(" ").toLowerCase().includes(query.trim().toLowerCase());
  const aliases = (entry: CatalogEntry) => (entry.sourceId === "default" ? (copies.get(entry.context) ?? []) : []);
  const filtered = entries
    .sort(
      (a, b) =>
        a.context.localeCompare(b.context) ||
        Number(b.sourceId === "default") - Number(a.sourceId === "default") ||
        a.sourceDisplay.localeCompare(b.sourceDisplay),
    )
    .filter((e) => matches(e) || aliases(e).some(matches));
  return (
    <main className="cluster-list">
      <div className="section-heading">
        <div>
          <h1>Clusters</h1>
          <p className="muted">Select a cluster to connect. Choose Manage to edit its label or AI model.</p>
        </div>
        <button onClick={onSettings}>Kubeconfig files</button>
      </div>
      <input
        spellCheck={false}
        autoCorrect="off"
        autoCapitalize="none"
        autoComplete="off"
        aria-label="Search clusters"
        placeholder="Search clusters, files or labels…"
        value={query}
        onChange={(e) => setQuery(e.target.value)}
      />
      {error && <p role="alert">{error}</p>}
      {sources
        .filter((s) => s.problem)
        .map((s) => (
          <p className="settings-error" role="alert" key={s.sourceId}>
            {s.path || s.sourceId}: {s.problem!.message} <button onClick={onSettings}>Open Settings</button>
          </p>
        ))}
      {loading ? (
        <p>Loading local sources…</p>
      ) : filtered.length === 0 ? (
        <p>{query ? "No matching contexts." : "No contexts available. Add or restore a source in Settings."}</p>
      ) : (
        <div className="cluster-cards">
          {filtered.map((entry) => {
            const t = connections[tabKey(entry)];
            return (
              <div className="cluster-choice" key={tabKey(entry)}>
                <button className="cluster-card" onClick={() => onSelect(entry)}>
                  <span className="section-heading">
                    <strong>{entry.context}</strong>
                    <ConnectionStatus view={t?.view ?? null} unknown={t?.pollFailed} />
                  </span>
                  <span>
                    Namespace: {entry.namespace}
                    {entry.environment && ` · ${entry.environment}`}
                  </span>
                  <span className="muted">{entry.endpoint}</span>
                  <span className="source-path">
                    {entry.sourceId === "default" && "Default · "}
                    {entry.sourceDisplay}
                  </span>
                  {entry.labelNeedsReview && <span className="warning">Review the label in Manage</span>}
                </button>
                {onManage && (
                  <div className="ai-line">
                    <small>{cardAssignment(aiView, entry)}</small>
                    <button onClick={() => onManage(entry)}>Manage</button>
                  </div>
                )}
                {onManage &&
                  aliases(entry).map((copy) => {
                    const profile = cardAssignment(aiView, copy);
                    const separate =
                      copy.labelNeedsReview ||
                      copy.environment ||
                      connections[tabKey(copy)] ||
                      aiView?.rows?.some(
                        (r) =>
                          r.target.sourceID === copy.sourceId &&
                          r.target.context === copy.context &&
                          (r.mode !== "inherit" || r.resolution.status === "review"),
                      );
                    if (!separate) return null;
                    return (
                      <div className="ai-line" key={tabKey(copy)}>
                        <small>
                          Added copy · {copy.environment && copy.environment + " · "}
                          {profile}
                        </small>
                        <button onClick={() => onManage(copy)}>Manage added copy</button>
                      </div>
                    );
                  })}
              </div>
            );
          })}
        </div>
      )}
    </main>
  );
}
