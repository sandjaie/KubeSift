/*
Purpose: Manage local provider profiles.
Used by: Workspace settings and cluster navigation.
Responsibilities: Show defaults, cleanup warnings and explicit changes.
Important: Default changes always review the captured assignments.
*/
import { useState } from "react";
import { responsibility } from "../ai/OperatorPlan";
import type { AIController } from "../ai/useAISettings";
import type { AIView } from "../../bindings/internal/desktop/models";
import type { Profile } from "../../bindings/internal/ai/models";
import { Modal } from "../ui/ReviewDialog";
import { AIProfileDialog, Impact, providers } from "./AIProfileDialog";
export function AIProvidersSettings({ controller: c }: { controller: AIController }) {
  const [editor, setEditor] = useState<{ profile?: Profile }>();
  const [pending, setPending] = useState<{ profile: Profile; view: AIView }>();
  const [error, setError] = useState("");
  const { view } = c;
  async function makeDefault() {
    if (!pending) return;
    const message = await c.apply({ action: "makeDefault", profileID: pending.profile.id }, pending.view);
    setError(message);
    setPending(undefined);
  }
  return (
    <section id="ai-providers" tabIndex={-1}>
      <div className="ai-line">
        <h3>Providers</h3>
        <button className="primary ai-add" disabled={!view || c.loading || c.saving} onClick={() => setEditor({})}>
          Add API Key
        </button>
      </div>
      <p className="muted">
        {view?.profiles?.length
          ? "Choose the default profile for clusters that inherit it."
          : "Your first profile becomes the application default."}{" "}
        API keys are stored in macOS Keychain.
      </p>
      <p className="muted">{responsibility}</p>
      {(error || c.error) && (
        <p role="alert">
          {c.error || error}{" "}
          <button
            onClick={() => {
              setError("");
              void c.refresh();
            }}
          >
            Retry
          </button>
        </p>
      )}
      {view?.warnings?.map((w) => (
        <p role="status" key={w}>
          {w}
        </p>
      ))}
      <div className="ai-rows">
        {view?.profiles?.map((p) => {
          const def = providers[p.endpoint.provider];
          return (
            <div className="ai-line" key={p.id}>
              <div>
                <strong>{p.name}</strong> {p.id === view.defaultID && <span className="ai-badge">Default</span>}
                <small>
                  {def.name} · {p.model}
                  {def.baseURL !== p.endpoint.baseURL && " · Custom gateway · " + p.endpoint.baseURL.slice("https://".length).split("/")[0]}
                </small>
              </div>
              {p.id !== view.defaultID && (
                <button
                  onClick={() => {
                    setError("");
                    setPending({ view, profile: p });
                  }}
                >
                  Make default
                </button>
              )}
              <button onClick={() => setEditor({ profile: p })}>Edit</button>
            </div>
          );
        })}
      </div>
      {editor && view && <AIProfileDialog controller={c} view={view} profile={editor.profile} onClose={() => setEditor(undefined)} />}
      {pending && (
        <Modal
          title={"Make " + pending.profile.name + " the default?"}
          onCancel={() => {
            if (!c.saving) setPending(undefined);
          }}
        >
          <Impact view={pending.view} />
          <button disabled={c.saving || c.loading} onClick={() => void makeDefault()}>
            Confirm
          </button>
        </Modal>
      )}
    </section>
  );
}
