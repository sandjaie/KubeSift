/*
Purpose: Browse one resource kind across explicitly selected namespaces.
Used by: NamespaceControl on namespaced explorer pages.
Responsibilities: Bound concurrent lists and keep per-namespace paging and failures independent.
Important: Opening a concrete row returns to the ordinary single-namespace workspace.
*/
import { useEffect, useState } from "react";
import type { ConnectionRef } from "../bridge";
import { message } from "../connections/api";
import { Modal } from "../ui/ReviewDialog";
import { readInventory } from "../workloads/inventory";
import type { ResourceRef, ResourceKind } from "../workloads/model";

export type BrowseTarget = {
  connection: ConnectionRef;
  kind: Exclude<ResourceKind, "APIResources">;
  onOpen: (resource: ResourceRef) => void;
};
type Props = BrowseTarget & { names: string[]; namespace: string; complete: boolean; onCancel: () => void };
const batchSize = 4;

export function NamespaceBrowser({ names, namespace, complete, onCancel, ...target }: Props) {
  const options = [...new Set([...names, namespace])].filter(Boolean).sort();
  const [selected, setSelected] = useState([namespace]);
  const [query, setQuery] = useState("");
  const [batch, setBatch] = useState<number | null>(null);
  const all = options.every((n) => selected.includes(n));
  return (
    <Modal title={`Browse ${target.kind} resources`} onCancel={onCancel} closeLabel="Close">
      <div className="namespace-browser">
        {batch === null ? (
          <>
            <label>
              <input type="checkbox" checked={all} onChange={() => setSelected(all ? [] : options)} />
              {complete ? "All namespaces" : "All known namespaces"}
            </label>
            {!complete && <small>Namespace discovery is incomplete.</small>}
            <input
              type="search"
              aria-label="Filter namespaces"
              placeholder="Filter namespaces"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
            />
            <div className="namespace-choices">
              {options
                .filter((n) => n.includes(query.trim().toLowerCase()))
                .map((n) => (
                  <label key={n}>
                    <input
                      type="checkbox"
                      checked={selected.includes(n)}
                      onChange={() => setSelected((old) => (old.includes(n) ? old.filter((x) => x !== n) : [...old, n]))}
                    />
                    {n}
                  </label>
                ))}
            </div>
            <div className="ai-line">
              <small>{selected.length} selected · Read only</small>
              <button className="primary" disabled={!selected.length} onClick={() => setBatch(0)}>
                Browse
              </button>
            </div>
          </>
        ) : (
          <>
            <div className="ai-line">
              <button onClick={() => setBatch(null)}>Edit selection</button>
              {selected.length > batchSize && (
                <>
                  <button disabled={!batch} onClick={() => setBatch(batch - batchSize)}>
                    Previous namespaces
                  </button>
                  <span>
                    {batch + 1}–{Math.min(batch + batchSize, selected.length)} of {selected.length}
                  </span>
                  <button disabled={batch + batchSize >= selected.length} onClick={() => setBatch(batch + batchSize)}>
                    Next namespaces
                  </button>
                </>
              )}
            </div>
            <small>Opening a resource switches to its namespace.</small>
            {selected.slice(batch, batch + batchSize).map((n) => (
              <Group key={n} {...target} namespace={n} />
            ))}
          </>
        )}
      </div>
    </Modal>
  );
}
function Group(props: BrowseTarget & { namespace: string }) {
  const [pages, setPages] = useState([""]);
  return (
    <section>
      <strong>{props.namespace}</strong>
      <Page
        key={pages.length}
        {...props}
        cursor={pages[pages.length - 1]}
        depth={pages.length - 1}
        previous={() => setPages(pages.slice(0, -1))}
        next={(cursor) => setPages([...pages, cursor])}
      />
    </section>
  );
}
function Page({
  connection,
  kind,
  namespace,
  cursor,
  depth,
  previous,
  next,
  onOpen,
}: BrowseTarget & { namespace: string; cursor: string; depth: number; previous: () => void; next: (cursor: string) => void }) {
  const [result, setResult] = useState<{ refs: ResourceRef[]; next: string } | null>(null);
  const [error, setError] = useState("");
  useEffect(() => {
    let active = true;
    const request = readInventory(connection, namespace, kind, cursor);
    void request.promise
      .then((page) => {
        if (!active) return;
        const refs = (page.items ?? []).map((row) => row.resource);
        if (
          refs.some(
            (r) =>
              r.namespace !== namespace ||
              r.kind !== kind ||
              !r.uid ||
              r.connection.id !== connection.id ||
              r.connection.generation !== connection.generation,
          )
        )
          throw Error("Resource changed. Reopen the list.");
        setResult({ refs, next: page.page.nextCursor });
      })
      .catch((e) => {
        if (active) setError(message(e));
      });
    return () => {
      active = false;
      request.cancel();
    };
  }, [connection.id, connection.generation, namespace, kind, cursor]);
  return (
    <>
      {error ? (
        <p role="alert">{error}</p>
      ) : !result ? (
        <p>Loading…</p>
      ) : !result.refs.length ? (
        <p>No resources on this page.</p>
      ) : (
        <div className="namespace-results">
          {result.refs.map((r) => (
            <button key={r.uid} onClick={() => onOpen(r)}>
              {r.name}
            </button>
          ))}
        </div>
      )}
      {depth > 0 && <button onClick={previous}>Previous</button>}
      {result?.next && (depth >= 20 ? <small>Page limit reached.</small> : <button onClick={() => next(result.next)}>Next</button>)}
    </>
  );
}
