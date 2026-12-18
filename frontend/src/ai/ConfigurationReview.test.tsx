// @vitest-environment happy-dom
/*
Purpose: Verify Sift uses the native YAML editor without replacing manual drafts.
Used by: Ask AI configuration tests.
Responsibilities: Check edits, token binding and independent local state.
Important: All bridge methods return synthetic data.
*/
import { act } from "react";
import { createRoot } from "react-dom/client";
import { expect, test, vi } from "vitest";
import { ActionReview } from "./ActionReview";
import { EditDialog } from "../operations/EditDialog";
const api = vi.hoisted(() => ({
  OpenAction: vi.fn(),
  OpenActionDraft: vi.fn(),
  PrepareAction: vi.fn(),
  RevokeAction: vi.fn(),
  ConfirmAction: vi.fn(),
}));
const native = vi.hoisted(() => ({
  closeApply: vi.fn(),
  closeCreate: vi.fn(),
  openEdit: vi.fn(),
  closeEdit: vi.fn(),
  prepareEdit: vi.fn(),
  revokeEdit: vi.fn(),
}));
vi.mock("./api", () => ({ api }));
vi.mock("../operations/api", () => native);
vi.mock("../connections/api", () => ({ message: String }));
vi.mock("@wailsio/runtime", () => ({}));
vi.mock("../workloads/api", () => ({
  readRequest: (f: (s: string) => Promise<unknown>) => ({ promise: f("req"), cancel: vi.fn() }),
  workloadAPI: {},
}));
test("preserves another draft and reviews the actual local change", async () => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  const host = document.createElement("div");
  document.body.append(host);
  const root = createRoot(host);
  const key = { threadID: "a", requestID: "r", stepID: "s", revision: 1 };
  const resource = {
    connection: { id: "test", generation: 1 },
    namespace: "demo",
    name: "web",
    uid: "uid",
    apiVersion: "review.test/v1",
    kind: "Widget",
  };
  const target = { ...resource, group: "review.test", version: "v1", resource: "widgets" };
  const base = { target, cluster: "test", resourceVersion: "1", yaml: "original" };
  native.openEdit.mockReturnValue({ promise: Promise.resolve({ ...base, id: "manual" }), cancel: vi.fn() });
  api.OpenAction.mockResolvedValue({ action: "edit", resource });
  api.OpenActionDraft.mockResolvedValue({ edit: { ...base, id: "sift" }, suggested: "suggested" });
  let confirmedValue = "";
  api.PrepareAction.mockImplementation(async (_id, _key, { edit }) => ({
    edit: {
      target,
      expiresAt: new Date(Date.now() + 60000).toISOString(),
      token: "handle",
      beforeYAML: "original",
      proposedYAML: edit.yaml,
    },
  }));
  api.ConfirmAction.mockImplementation(async () => {
    confirmedValue = api.PrepareAction.mock.calls[0][2].edit.yaml;
    return {};
  });
  const render = (sift: boolean) =>
    root.render(
      <>
        <EditDialog
          target={target}
          context="test"
          connection={target.connection}
          suspended={sift}
          closing={false}
          reveal={false}
          onCancelClose={vi.fn()}
          onSuspend={vi.fn()}
          onClose={vi.fn()}
          onConfirm={vi.fn()}
        />
        {sift && <ActionReview step={key} cluster="test" onClose={vi.fn()} onResult={vi.fn()} />}
      </>,
    );
  const change = async (text: string) =>
    act(async () => {
      const input = host.querySelector("textarea")!;
      Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, "value")!.set!.call(input, text);
      input.dispatchEvent(new Event("input", { bubbles: true }));
    });
  const click = async (label: string) =>
    act(async () => [...host.querySelectorAll("button")].find((b) => b.textContent === label)!.click());
  const originalDraft = "unsaved manual draft",
    localOverride = "local value";
  await act(async () => render(false));
  await change(originalDraft);
  await act(async () => render(true));
  expect(host.querySelector("textarea")?.value).toBe("suggested");
  await change(localOverride);
  await click("Review changes");
  await click("Confirm");
  expect(api.ConfirmAction).toHaveBeenCalledWith(key, "handle", "");
  expect(confirmedValue).toBe(localOverride);
  expect(native.prepareEdit).not.toHaveBeenCalled();
  await act(async () => render(false));
  const existingDraft = host.querySelector("textarea")?.value;
  expect(existingDraft).toEqual(originalDraft);
  await act(async () => root.unmount());
  host.remove();
  vi.unstubAllGlobals();
});

test.each(["create", "apply", "changed"])("keeps %s reconciliation local to the submitting editor", async (mode) => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  const host = document.createElement("div");
  document.body.append(host);
  const root = createRoot(host);
  const key = { threadID: "one", requestID: "r", stepID: "first", revision: 1 };
  const resource = {
    connection: { id: "a", generation: 1 },
    namespace: "demo",
    name: "web",
    uid: "one",
    kind: "ConfigMap",
    apiVersion: "v1",
  };
  const target = { ...resource, group: "", version: "v1", resource: "configmaps" };
  const action = mode === "create" ? "create" : "apply";
  api.OpenAction.mockResolvedValue({ action, resource });
  api.OpenActionDraft.mockResolvedValue({ [action]: { id: "draft", target, yaml: "initial" }, suggested: "private-edited-value" });
  api.PrepareAction.mockResolvedValue({
    [action]: {
      target,
      expiresAt: new Date(Date.now() + 60000).toISOString(),
      token: "handle",
      beforeYAML: "old",
      proposedYAML: "desired",
      serverYAML: "server",
      force: false,
    },
  });
  let finish!: (r: unknown) => void;
  api.ConfirmAction.mockImplementationOnce(
    () =>
      new Promise((resolve) => {
        finish = resolve;
      }),
  );
  const close = vi.fn();
  const render = async (suspended: boolean) =>
    act(async () => root.render(<ActionReview step={key} cluster="test" suspended={suspended} onClose={close} onResult={vi.fn()} />));
  const click = async (label: string) =>
    act(async () => [...host.querySelectorAll("button")].find((b) => b.textContent === label)!.click());
  await render(false);
  await render(true);
  expect(host.querySelector("textarea")).toBeNull();
  await render(false);
  expect(host.querySelector("textarea")?.value).toBe("private-edited-value");
  await click(action === "create" ? "Review create" : "Review changes");
  await click(action === "create" ? "Confirm create" : "Confirm");
  await render(true);
  await act(async () =>
    finish(
      mode === "changed"
        ? { apply: { resource, state: "accepted", responseChanged: true, observedYAML: "private-response" } }
        : { [action === "create" ? "operation" : "apply"]: { resource, state: "unknown" } },
    ),
  );
  expect(host.textContent).toBe("");
  expect(close).not.toHaveBeenCalled();
  await render(false);
  if (mode === "changed") {
    expect(host.textContent).toContain("private-response");
  } else {
    expect(host.querySelector("textarea")?.value).toBe("private-edited-value");
    expect(host.querySelector("textarea")?.readOnly).toBe(true);
    expect(host.textContent).not.toContain("Confirm");
  }
  await act(async () => root.unmount());
  host.remove();
  vi.unstubAllGlobals();
});
