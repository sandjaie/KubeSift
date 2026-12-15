// @vitest-environment happy-dom
/*
Purpose: Verify assignment navigation.
Used by: Phase 2A.1 regression tests.
Responsibilities: Exercise mounted controls with synthetic identities.
Important: Use only synthetic fixtures and isolated storage.
*/
import { act } from "react";
import { createRoot } from "react-dom/client";
import { test, expect, vi } from "vitest";
import { beforeEach, afterEach } from "vitest";
import { useState } from "react";
import { UnavailableAssignments, AssignmentDialog } from "./ClusterAssignments";
import { ClusterList } from "../connections/ClusterList";
import type { CatalogEntry } from "../connections/api";
import { useAISettings } from "../ai/useAISettings";
const bridge = vi.hoisted(() => ({ GetAISettings: vi.fn(), ApplyAIChange: vi.fn(), DiscoverAIModels: vi.fn() }));
vi.mock("../ai/api", () => ({ api: bridge }));
const entry = {
  sourceId: "a",
  snapshotId: "s",
  context: "dev",
  namespace: "default",
  sourceDisplay: "sample",
  environment: "",
  endpoint: "example.invalid",
  labelNeedsReview: false,
};
const sources = [{ sourceId: "a", snapshotId: "s", path: "sample", enabled: true, contexts: [entry], problem: null }];
const row = {
  target: { sourceID: "a", snapshotID: "s", context: "dev" },
  mode: "inherit",
  profileID: "",
  resolution: { status: "configured", profileID: "p", model: "demo" },
};
const view = {
  revision: "1",
  sourceRevision: "s",
  profiles: [
    { id: "p", name: "Office", model: "demo", endpoint: { provider: "openai", baseURL: "https://api.openai.com", auth: "bearer" } },
  ],
  rows: [row],
  unavailable: [],
};
const disabled = { ...row, mode: "disabled", resolution: { status: "disabled" } };
const onSelect = vi.fn(),
  onLabel = vi.fn();
function Harness({ input = sources }: { input?: typeof sources }) {
  const controller = useAISettings(input);
  const [target, setTarget] = useState<CatalogEntry>();
  return (
    <>
      <UnavailableAssignments controller={controller} />
      <ClusterList
        sources={input}
        connections={{}}
        error=""
        loading={false}
        onSelect={onSelect}
        onSettings={() => {}}
        aiView={controller.view}
        onManage={setTarget}
      />
      {target && <AssignmentDialog controller={controller} entry={target} onLabel={onLabel} onClose={() => setTarget(undefined)} />}
    </>
  );
}
let host: HTMLDivElement, root: ReturnType<typeof createRoot>;
beforeEach(() => {
  vi.resetAllMocks();
  host = document.createElement("div");
  document.body.append(host);
  root = createRoot(host);
  bridge.GetAISettings.mockResolvedValue(view);
  bridge.ApplyAIChange.mockResolvedValue({ ...view, revision: "2", rows: [disabled] });
});
afterEach(async () => {
  expect(bridge.DiscoverAIModels).not.toHaveBeenCalled();
  await act(async () => root.unmount());
  host.remove();
});
async function render(input = sources) {
  await act(async () => root.render(<Harness input={input} />));
}
async function click(name: string) {
  await act(async () =>
    Array.from(host.querySelectorAll("button"))
      .find((b) => b.textContent === name)!
      .click(),
  );
}
async function select(value: string, selector = "select") {
  await act(async () => {
    const node = host.querySelector<HTMLSelectElement>(selector)!;
    node.value = value;
    node.dispatchEvent(new Event("change", { bubbles: true }));
  });
}
test("assignments share one revision", async () => {
  await render();
  await click("Manage");
  await select("disabled");
  await click("Save");
  expect(host.querySelector(".cluster-cards")?.textContent).toContain("AI disabled");
  await click("Manage");
  await select("inherit", "dialog select");
  await click("Save");
  expect(bridge.ApplyAIChange.mock.calls[1][0]).toMatchObject({ mode: "inherit", expectedRevision: "2", target: row.target });
});
test("shortcut never connects", async () => {
  await render();
  await click("Manage");
  await click("Cancel");
  const button = host.querySelector<HTMLButtonElement>(".cluster-cards .ai-line button")!;
  button.focus();
  await act(async () => {
    button.dispatchEvent(new MouseEvent("click", { detail: 0, bubbles: true }));
  });
  expect(host.querySelector("dialog")).toBeTruthy();
  expect(onSelect).not.toHaveBeenCalled();
});
test("changed identity requires review", async () => {
  bridge.GetAISettings.mockResolvedValue({ ...view, rows: [{ ...row, resolution: { status: "review" } }] });
  await render();
  await click("Manage");
  expect(host.textContent).toContain("Identity changed");
  expect(bridge.ApplyAIChange).not.toHaveBeenCalled();
  await click("Save");
  expect(bridge.ApplyAIChange.mock.calls[0][0].mode).toBe("inherit");
});
test("unavailable pin can be disabled", async () => {
  bridge.GetAISettings.mockResolvedValue({
    ...view,
    rows: [],
    unavailable: [{ ...row, mode: "profile", profileID: "p", target: { ...row.target, snapshotID: "" } }],
  });
  await render();
  await click("Disable AI");
  expect(bridge.ApplyAIChange).not.toHaveBeenCalled();
  await click("Confirm");
  expect(bridge.ApplyAIChange.mock.calls[0][0].action).toBe("disableUnavailable");
});
test("failure leaves the prior assignment visible", async () => {
  bridge.ApplyAIChange.mockRejectedValue(new Error("Invalid provider configuration."));
  await render();
  await click("Manage");
  await select("disabled");
  await click("Save");
  expect(host.querySelector(".cluster-cards")?.textContent).toContain("Office");
  expect(host.querySelector("[role=alert]")).toBeTruthy();
});
test("older reads cannot overwrite the latest snapshot", async () => {
  let finish!: (v: unknown) => void;
  bridge.GetAISettings.mockImplementationOnce(
    () =>
      new Promise((resolve) => {
        finish = resolve;
      }),
  );
  await render();
  await render([...sources]);
  await act(async () => finish({ ...view, rows: [] }));
  await click("Manage");
  expect(host.querySelector("select")).toBeTruthy();
});
async function typeText(selector: string, value: string) {
  const input = host.querySelector<HTMLInputElement>(selector)!;
  await act(async () => {
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")!.set!.call(input, value);
    input.dispatchEvent(new Event("input", { bubbles: true }));
  });
}
test("manages a custom label and model without connecting", async () => {
  await render();
  await click("Manage");
  await typeText('input[aria-label="Custom label"]', "Development");
  await click("Save label");
  expect(onLabel).toHaveBeenCalledWith(entry, "Development");
  expect(bridge.ApplyAIChange).not.toHaveBeenCalled();
  await select("p");
  await typeText('input[aria-label="Model"]', "team/cluster");
  await click("Save");
  expect(bridge.ApplyAIChange.mock.calls[0][0]).toMatchObject({
    mode: "profile",
    profileID: "p",
    modelOverride: "team/cluster",
    target: row.target,
  });
  expect(onSelect).not.toHaveBeenCalled();
});
test("default wins over its duplicate, distinct files with equal names remain searchable", async () => {
  const copy = { ...sources[0], duplicateDefault: true };
  const def = { ...sources[0], sourceId: "default", contexts: [{ ...entry, sourceId: "default" }] };
  const other = { ...sources[0], sourceId: "other", contexts: [{ ...entry, sourceId: "other", sourceDisplay: "different" }] };
  await render([copy, def, other]);
  expect(host.querySelectorAll(".cluster-card")).toHaveLength(2);
  await act(async () => host.querySelector<HTMLButtonElement>(".cluster-card")!.click());
  expect(onSelect.mock.calls[0][0].sourceId).toBe("default");
  await typeText('[aria-label="Search clusters"]', "different");
  expect(host.querySelectorAll(".cluster-card")).toHaveLength(1);
});
test("unavailable assignments remain paginated", async () => {
  bridge.GetAISettings.mockResolvedValue({
    ...view,
    unavailable: Array.from({ length: 26 }, (_, i) => ({
      ...row,
      mode: "profile",
      profileID: "p",
      target: { ...row.target, snapshotID: "", sourceID: "source-" + i },
    })),
  });
  await render();
  expect(host.querySelectorAll(".ai-rows .ai-line")).toHaveLength(25);
  await click("Next");
  expect(host.querySelectorAll(".ai-rows .ai-line")).toHaveLength(1);
});
test("a duplicate with AI disabled keeps its own identifiable controls", async () => {
  const copy = { ...sources[0], duplicateDefault: true };
  const def = { ...sources[0], sourceId: "default", contexts: [{ ...entry, sourceId: "default" }] };
  bridge.GetAISettings.mockResolvedValue({ ...view, rows: [disabled, { ...row, target: { ...row.target, sourceID: "default" } }] });
  await render([copy, def]);
  expect(host.querySelectorAll(".cluster-card")).toHaveLength(1);
  expect(host.textContent).toContain("Added copy");
  expect(host.textContent).toContain("AI disabled");
  await click("Manage added copy");
  expect(host.querySelector("select")!.value).toBe("disabled");
  expect(onSelect).not.toHaveBeenCalled();
});
test("preview shows the inherited profile and model before saving", async () => {
  bridge.GetAISettings.mockResolvedValue({ ...view, defaultID: "p" });
  await render();
  await click("Manage");
  expect(host.querySelector("dialog")?.textContent).toContain("Office · demo · https://api.openai.com");
});
test("unavailable profiles confirm the matching source for identical names", async () => {
  bridge.GetAISettings.mockResolvedValue({
    ...view,
    unavailable: ["one", "two"].map((sourceID) => ({
      ...row,
      mode: "profile",
      profileID: "p",
      target: { ...row.target, sourceID, snapshotID: "" },
    })),
  });
  await render();
  const buttons = Array.from(host.querySelectorAll("button")).filter((b) => b.textContent === "Disable AI");
  await act(async () => buttons[1].click());
  expect(host.querySelector("dialog")?.textContent).toContain("two");
  expect(host.querySelector("dialog")?.textContent).toContain("Office");
});
