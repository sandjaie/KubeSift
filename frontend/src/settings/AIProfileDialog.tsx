/*
Purpose: Add or edit one named profile.
Used by: Workspace settings and cluster navigation.
Responsibilities: Review assignment impact and bind credentials to one endpoint.
Important: Unmounting discards all pending credentials.
*/
import { useState } from "react";
import type { Endpoint, Profile } from "../../bindings/internal/ai/models";
import type { AIView } from "../../bindings/internal/desktop/models";
import type { AIController } from "../ai/useAISettings";
import { Modal } from "../ui/ReviewDialog";
import { AIModelPicker } from "./AIModelPicker";
export const providers: Record<string, { name: string; baseURL: string; auth: string }> = {
  claude: { name: "Claude", baseURL: "https://api.anthropic.com", auth: "apiKey" },
  openai: { name: "OpenAI", baseURL: "https://api.openai.com", auth: "bearer" },
  openrouter: { name: "OpenRouter", baseURL: "https://openrouter.ai/api", auth: "bearer" },
};
function official(provider: string) {
  const { baseURL, auth } = providers[provider];
  return { provider, baseURL, auth };
}
export function impact(view: AIView, id?: string) {
  return [...(view.rows ?? []), ...(view.unavailable ?? [])].filter((row) =>
    row.mode === "inherit" ? !id || id === view.defaultID : !!id && row.mode === "profile" && row.profileID === id,
  );
}
export function Impact({ view, id }: { view: AIView; id?: string }) {
  const rows = impact(view, id);
  return (
    <div>
      Affected clusters ({rows.length})
      <ul className="ai-results">
        {rows.map(({ target: t, mode }) => (
          <li key={JSON.stringify(t)}>
            {t.context} · {t.sourceID} · {mode}
            {!t.snapshotID && " · unavailable"}
          </li>
        ))}
      </ul>
    </div>
  );
}
export function AIProfileDialog({
  controller,
  view,
  profile,
  onClose,
}: {
  controller: AIController;
  view: AIView;
  profile?: Profile;
  onClose: () => void;
}) {
  const [original] = useState(profile);
  const [endpoint, setEndpoint] = useState<Endpoint>(profile?.endpoint ?? official("claude"));
  const [name, setName] = useState<string | null>(profile?.name ?? null);
  const [model, setModel] = useState(profile?.model ?? "");
  const [key, setKey] = useState(""),
    [replace, setReplace] = useState(!profile);
  const [generation, reset] = useState(0),
    [error, setError] = useState("");
  const [confirm, setConfirm] = useState<{ action: string; view: AIView }>();
  const { provider, baseURL, auth } = endpoint,
    defaults = providers[provider];
  const base = baseURL.replace(/\/$/, ""),
    custom = base !== defaults.baseURL;
  const profiles = view.profiles ?? [];
  let generated = defaults.name;
  for (let n = 2; profiles.some((p) => p.name.toLowerCase() === generated.toLowerCase()); n++) generated = defaults.name + " " + n;
  const changed =
    original && (original.endpoint.provider !== provider || original.endpoint.baseURL !== base || original.endpoint.auth !== auth);
  const modified = original && profiles.find((p) => p.id === original.id)?.revision !== original.revision;
  const containsCredential = !!key && [baseURL, model, name ?? ""].some((value) => value.includes(key));
  const ready = !containsCredential && (!replace || !!key) && base.startsWith("https://") && !modified;
  const blocked =
    original && impact(view, original.id).some((r) => r.mode === "profile")
      ? "Reassign or disable pinned contexts first."
      : original && view.defaultID === original.id && profiles.length > 1
        ? "Make another profile the default first."
        : "";
  const busy = controller.saving || controller.loading;
  function credential(value: string) {
    setReplace(true);
    setKey(value);
    reset((v) => v + 1);
    setError("");
  }
  function change(next: Endpoint) {
    setEndpoint(next);
    credential("");
    setModel("");
  }
  async function submit(action: string) {
    if (!confirm && (action === "remove" || changed)) {
      setConfirm({ action, view });
      return;
    }
    if (confirm && (confirm.view.revision !== view.revision || confirm.view.sourceRevision !== view.sourceRevision)) {
      setConfirm(undefined);
      setError("Assignments changed. Review again.");
      return;
    }
    const message = await controller.apply(
      { action, profileID: original?.id ?? "", draft: action === "save" ? { name, model, endpoint, key } : null },
      view,
    );
    if (message) {
      setError(message);
      setConfirm(undefined);
    } else onClose();
  }
  return (
    <Modal
      title={original ? "Edit API Key" : "Add API Key"}
      onCancel={() => {
        if (!controller.saving) onClose();
      }}
    >
      <div className="ai-form">
        {confirm ? (
          <>
            <strong>
              {confirm.action === "remove" ? "Remove " + original?.name + "?" : "Change destination to " + base + " (" + auth + ")?"}
            </strong>
            <Impact view={confirm.view} id={original?.id} />
            <div className="ai-line">
              <button disabled={busy} onClick={() => setConfirm(undefined)}>
                Back
              </button>
              <button disabled={busy || !!modified} onClick={() => void submit(confirm.action)}>
                Confirm
              </button>
            </div>
          </>
        ) : (
          <>
            <fieldset disabled={controller.saving}>
              <label>
                Provider
                <select aria-label="Provider" value={provider} onChange={(e) => change(official(e.target.value))}>
                  {Object.entries(providers).map(([id, p]) => (
                    <option value={id} key={id}>
                      {p.name}
                    </option>
                  ))}
                </select>
              </label>
              {replace ? (
                <label>
                  API key
                  <input
                    aria-label="API key"
                    autoComplete="new-password"
                    type="password"
                    value={key}
                    onChange={(e) => credential(e.target.value)}
                  />
                </label>
              ) : (
                <div className="ai-line">
                  Key stored<button onClick={() => credential("")}>Replace</button>
                </div>
              )}
              <AIModelPicker
                key={generation}
                controller={controller}
                model={model}
                setModel={setModel}
                ready={ready}
                request={{
                  expectedRevision: view.revision,
                  profileID: original?.id ?? "",
                  endpoint,
                  draftKey: key,
                  confirmedEndpoint: null,
                }}
                destination={custom ? base + (provider === "openrouter" ? "/v1/models/user" : "/v1/models") : ""}
              />
              <details open={!!original && original.endpoint.baseURL !== providers[original.endpoint.provider].baseURL}>
                <summary>Advanced settings</summary>
                <label>
                  Profile name
                  <input aria-label="Profile name" placeholder={generated} value={name ?? ""} onChange={(e) => setName(e.target.value)} />
                </label>
                <label>
                  Base URL
                  <input
                    aria-label="Base URL"
                    value={baseURL}
                    onChange={(e) =>
                      change({
                        ...endpoint,
                        baseURL: e.target.value,
                        auth: e.target.value.replace(/\/$/, "") === defaults.baseURL ? defaults.auth : auth,
                      })
                    }
                  />
                </label>
                <small>
                  Use an HTTPS address without credentials or query parameters. Changing the destination clears your key and model.
                </small>
                <label>
                  Authentication
                  <select
                    aria-label="Authentication"
                    disabled={!custom}
                    value={auth}
                    onChange={(e) => change({ ...endpoint, auth: e.target.value })}
                  >
                    <option value="apiKey">API key (x-api-key)</option>
                    <option value="bearer">Bearer token</option>
                  </select>
                </label>
              </details>
            </fieldset>
            {containsCredential && <div role="alert">Remove the API key from other fields.</div>}
            {blocked && <small>{blocked}</small>}
            {(error || modified) && <div role="alert">{modified ? "Profile changed. Close and reopen to review." : error}</div>}
            <div className="ai-line ai-footer">
              {original && (
                <button disabled={!!blocked || busy || !!modified} onClick={() => void submit("remove")}>
                  Remove
                </button>
              )}
              <button
                className="primary"
                disabled={busy || !ready || !model || /\s/.test(model) || (name !== null && !name.trim())}
                onClick={() => void submit("save")}
              >
                Save
              </button>
            </div>
          </>
        )}
      </div>
    </Modal>
  );
}
