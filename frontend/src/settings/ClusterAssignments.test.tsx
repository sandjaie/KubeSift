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
import { ClusterAssignments, AssignmentDialog } from "./ClusterAssignments";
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
const view = { revision: "1", sourceRevision: "s", profiles: [{ id: "p", name: "Office", model: "demo" }], rows: [row], unavailable: [] };
const disabled = { ...row, mode: "disabled", resolution: { status: "disabled" } };
const onSelect = vi.fn();
function Harness({ input = sources }: { input?: typeof sources }) {
  const controller = useAISettings(input);
  const [target, setTarget] = useState<CatalogEntry>();
  return (
    <>
      <ClusterAssignments controller={controller} onClusters={() => {}} />
      <ClusterList
        sources={input}
        connections={{}}
        error=""
        loading={false}
        onSelect={onSelect}
        onSettings={() => {}}
        aiView={controller.view}
        onAISettings={setTarget}
      />
      {target && <AssignmentDialog controller={controller} entry={target} onClose={() => setTarget(undefined)} />}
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
  await select("disabled");
  expect(host.querySelector(".cluster-cards")?.textContent).toContain("AI disabled");
  await click("AI settings");
  await select("inherit", "dialog select");
  await click("Save");
  expect(bridge.ApplyAIChange.mock.calls[1][0]).toMatchObject({ mode: "inherit", expectedRevision: "2", target: row.target });
});
test("shortcut never connects", async () => {
  await render();
  await click("AI settings");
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
  await click("Review");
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
  await select("disabled");
  expect(host.querySelector("select")!.value).toBe("inherit");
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
  expect(host.querySelector("select")).toBeTruthy();
});
test("duplicate names and mixed modes stay searchable across pages", async () => {
  bridge.GetAISettings.mockResolvedValue({
    ...view,
    rows: Array.from({ length: 26 }, (_, i) => ({
      ...[row, disabled, { ...row, mode: "profile", profileID: "p" }][i % 3],
      target: { ...row.target, sourceID: "source-" + i },
    })),
  });
  await render();
  expect(host.querySelectorAll("select")).toHaveLength(25);
  await click("Next");
  expect(host.querySelectorAll("select")).toHaveLength(1);
  const node = host.querySelector<HTMLInputElement>('[aria-label="Search assignments"]')!;
  await act(async () => {
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")!.set!.call(node, "source-17");
    node.dispatchEvent(new Event("input", { bubbles: true }));
  });
  expect(host.querySelector("select")!.value).toBe("p");
});
