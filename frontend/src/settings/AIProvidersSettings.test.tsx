// @vitest-environment happy-dom
/*
Purpose: Exercise profile editing from mounted Settings.
Used by: Phase 2A.1 regression tests.
Responsibilities: Prove discovery stays explicit and draft secrets expire.
Important: Use only synthetic fixtures and isolated storage.
*/
import "../ui/textEntry";
import { readFileSync } from "node:fs";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { test, expect, vi, beforeEach, afterEach } from "vitest";
import { AIProvidersSettings } from "./AIProvidersSettings";
import { useAISettings } from "../ai/useAISettings";
import type { AIView } from "../../bindings/internal/desktop/models";
const bridge = vi.hoisted(() => ({
  GetAISettings: vi.fn(),
  ApplyAIChange: vi.fn(),
  DiscoverAIModels: vi.fn(),
  CancelAIDiscovery: vi.fn(),
}));
vi.mock("../ai/api", () => ({ api: bridge }));
const sources: never[] = [];
function Harness() {
  return <AIProvidersSettings controller={useAISettings(sources)} />;
}
const sentinel = "synthetic-provider-secret";
let host: HTMLDivElement, root: ReturnType<typeof createRoot>;
const view: AIView = { revision: "one", sourceRevision: "a", defaultID: "", profiles: [], warnings: [], rows: [], unavailable: [] };
beforeEach(() => {
  vi.resetAllMocks();
  host = document.createElement("div");
  document.body.append(host);
  root = createRoot(host);
  bridge.GetAISettings.mockResolvedValue(view);
  bridge.ApplyAIChange.mockResolvedValue(view);
  bridge.CancelAIDiscovery.mockResolvedValue(undefined);
  bridge.DiscoverAIModels.mockResolvedValue({ models: [{ id: "org/model", name: "Friendly" }], truncated: false });
});
afterEach(async () => {
  await act(async () => root.unmount());
  host.remove();
});
const button = (label: string) => Array.from(host.querySelectorAll("button")).find((b) => b.textContent?.trim() === label)!;
const field = (label: string) => host.querySelector<HTMLInputElement>('[aria-label="' + label + '"]')!;
async function click(label: string) {
  await act(async () => button(label).click());
}
async function type(label: string, value: string) {
  const node = field(label);
  await act(async () => {
    Object.getOwnPropertyDescriptor(
      node instanceof HTMLSelectElement ? HTMLSelectElement.prototype : HTMLInputElement.prototype,
      "value",
    )!.set!.call(node, value);
    node.dispatchEvent(new Event(node instanceof HTMLSelectElement ? "change" : "input", { bubbles: true }));
  });
}
async function open() {
  await act(async () => root.render(<Harness />));
  button("Add API Key").focus();
  await click("Add API Key");
}
test("global text entry rules apply to the model picker in a new dialog", async () => {
  await open();
  const style = document.createElement("style");
  style.textContent = readFileSync("src/styles.css", "utf8");
  document.head.append(style);
  try {
    const model = field("Model");
    const border = getComputedStyle(model).border;
    model.focus();
    expect(model.getAttribute("autocorrect")).toBe("off");
    expect(model.getAttribute("autocapitalize")).toBe("none");
    expect(model.getAttribute("autocomplete")).toBe("off");
    expect(model.getAttribute("spellcheck")).toBe("false");
    await type("Model", "lun");
    expect(model.value).toBe("lun");
    expect(getComputedStyle(model).outlineStyle).toBe("none");
    expect(getComputedStyle(model).boxShadow).toBe("none");
    expect(getComputedStyle(model).border).toBe(border);
    expect(bridge.DiscoverAIModels).not.toHaveBeenCalled();
  } finally {
    style.remove();
  }
});
test("first profile saves only after explicit selection", async () => {
  await open();
  await type("API key", sentinel);
  expect(bridge.DiscoverAIModels).not.toHaveBeenCalled();
  expect(button("Save").disabled).toBe(true);
  await act(async () => field("Model").click());
  await type("Model", "friendly");
  expect(bridge.DiscoverAIModels).toHaveBeenCalledTimes(1);
  expect(host.textContent).not.toContain(sentinel);
  await act(async () => {
    field("Model").dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowDown", bubbles: true }));
  });
  await act(async () => {
    field("Model").dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true }));
  });
  expect(field("Model").value).toBe("org/model");
  await click("Save");
  expect(bridge.ApplyAIChange.mock.calls[0][0].draft.model).toBe("org/model");
  expect(document.activeElement).toBe(button("Add API Key"));
});
test("manual gateway works after listing denied", async () => {
  await open();
  await type("Base URL", "https://gateway.invalid/team");
  await type("Authentication", "bearer");
  await type("API key", sentinel);
  bridge.DiscoverAIModels.mockRejectedValue(new Error("Model listing denied. Enter a model ID manually."));
  await click("Refresh");
  expect(bridge.DiscoverAIModels).not.toHaveBeenCalled();
  expect(host.textContent).toContain("https://gateway.invalid/team/v1/models");
  await click("List models");
  expect(host.textContent).toContain("denied");
  await type("Model", "team/example");
  expect(button("Save").disabled).toBe(false);
  await click("Save");
  expect(bridge.ApplyAIChange).toHaveBeenCalledTimes(1);
});
test("stale discovery cannot replace the next draft", async () => {
  let finish!: (v: unknown) => void;
  bridge.DiscoverAIModels.mockImplementation(
    () =>
      new Promise((resolve) => {
        finish = resolve;
      }),
  );
  await open();
  await type("API key", sentinel);
  await click("Refresh");
  const id = bridge.DiscoverAIModels.mock.calls[0][0];
  await click("Cancel");
  expect(bridge.CancelAIDiscovery).toHaveBeenCalledWith(id);
  await click("Add API Key");
  await act(async () => finish({ models: [{ id: "late" }] }));
  expect(host.textContent).not.toContain("late");
  expect(field("API key").value).toBe("");
});
test("endpoint change never reuses a key", async () => {
  await open();
  await type("API key", sentinel);
  await type("Model", "old");
  await type("Base URL", "https://other.invalid");
  expect(field("API key").value).toBe("");
  expect(field("Model").value).toBe("");
  expect(button("Save").disabled).toBe(true);
});
test("edit preserves stored credential and sends no replacement", async () => {
  bridge.GetAISettings.mockResolvedValue({
    ...view,
    defaultID: "p",
    profiles: [
      {
        id: "p",
        name: "Office",
        revision: "r",
        model: "demo",
        endpoint: { provider: "claude", baseURL: "https://api.anthropic.com", auth: "apiKey" },
      },
    ],
  });
  await act(async () => root.render(<Harness />));
  await click("Edit");
  expect(host.textContent).toContain("Key stored");
  await type("Model", "new");
  await click("Save");
  expect(bridge.ApplyAIChange.mock.calls[0][0].draft.key).toBe("");
});
test("unavailable pins prevent removal and native Escape restores focus", async () => {
  bridge.GetAISettings.mockResolvedValue({
    ...view,
    defaultID: "p",
    profiles: [
      {
        id: "p",
        name: "Office",
        revision: "r",
        model: "demo",
        endpoint: { provider: "claude", baseURL: "https://api.anthropic.com", auth: "apiKey" },
      },
    ],
    unavailable: [{ target: { sourceID: "absent", context: "context" }, mode: "profile", profileID: "p" }],
  });
  await act(async () => root.render(<Harness />));
  button("Edit").focus();
  await click("Edit");
  expect(button("Remove").disabled).toBe(true);
  await act(async () => {
    host.querySelector("dialog")!.dispatchEvent(new Event("cancel", { cancelable: true }));
  });
  expect(document.activeElement).toBe(button("Edit"));
  expect(bridge.ApplyAIChange).not.toHaveBeenCalled();
});
import { SettingsPage } from "./SettingsPage";
test("provider edits leave appearance unchanged", async () => {
  const change = vi.fn();
  await act(async () =>
    root.render(
      <SettingsPage
        ai={<Harness />}
        preferences={{
          version: 2,
          appearance: "dark",
          window: null,
          navigationWidth: 220,
          aiWidth: 360,
          dockHeight: 220,
          detailWidthPercent: 50,
          detailHeightPercent: 50,
        }}
        saving={false}
        error=""
        onChange={change}
        onReset={vi.fn()}
      />,
    ),
  );
  await click("Add API Key");
  await type("API key", sentinel);
  await type("Model", "manual");
  await click("Save");
  expect(change).not.toHaveBeenCalled();
  expect(host.querySelector('[aria-pressed="true"]')?.textContent).toContain("Dark");
});
test("renders the native gateway authority without reinterpreting numeric labels", async () => {
  bridge.GetAISettings.mockResolvedValue({
    ...view,
    defaultID: "p",
    profiles: [
      {
        id: "p",
        name: "Office",
        revision: "r",
        model: "demo",
        endpoint: { provider: "claude", baseURL: "https://foo.123/path", auth: "apiKey" },
      },
    ],
  });
  await act(async () => root.render(<Harness />));
  expect(host.textContent).toContain("foo.123");
});
test("a credential embedded in the gateway cannot be confirmed or saved", async () => {
  await open();
  await type("Base URL", "https://gateway.invalid/" + sentinel);
  await type("API key", sentinel);
  await type("Model", "example");
  expect(button("Refresh").disabled).toBe(true);
  expect(button("Save").disabled).toBe(true);
  expect(host.textContent).not.toContain(sentinel);
  expect(bridge.DiscoverAIModels).not.toHaveBeenCalled();
});
