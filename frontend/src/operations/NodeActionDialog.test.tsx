// @vitest-environment happy-dom
/*
Purpose: Verify Node review ownership and consent with the real mounted dialog.
Used by: The workspace frontend regression suite.
Responsibilities: Check typed acknowledgement, settings invalidation and blocked reviews.
Important: The bridge returns only synthetic fixture data.
*/
import { act } from "react";
import { createRoot } from "react-dom/client";
import { test, expect, vi } from "vitest";
import { NodeActionDialog } from "./NodeActionDialog";
import type { ResourceDetail } from "../workloads/model";
import { OperatorPlan } from "../ai/OperatorPlan";
import type { PlanView } from "../../bindings/internal/ai/models";
import { ActionReview } from "../ai/ActionReview";
import { OperationResults } from "./OperationResults";
import type { OperationResult } from "./api";
const chat = vi.hoisted(() => ({
  OpenAction: vi.fn(),
  PrepareAction: vi.fn(),
  ConfirmAction: vi.fn(),
  RevokeAction: vi.fn(async () => {}),
}));
vi.mock("../ai/api", () => ({ api: chat }));
const api = vi.hoisted(() => ({ cancelDrain: vi.fn(async () => {}), prepareNode: vi.fn(), revokeNode: vi.fn() }));
vi.mock("./api", async (original) => ({ ...(await original<typeof import("./api")>()), ...api }));
vi.mock("../metrics/HistoricalUsage", () => ({ HistoricalUsage: () => null }));
vi.mock("@wailsio/runtime", () => ({}));
test("changing wait revokes consent and a blocked Pod cannot be confirmed", async () => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  const host = document.createElement("div");
  document.body.append(host);
  const root = createRoot(host);
  const source = {
    resource: { kind: "Node", apiVersion: "v1", name: "test-node", uid: "captured", namespace: "", connection: { id: "a", generation: 1 } },
    resourceVersion: "7",
  } as ResourceDetail;
  const execute = vi.fn(),
    preview = {
      rows: [],
      counts: {},
      typed: true,
      cordoned: false,
      expiresAt: new Date(Date.now() + 60000).toISOString(),
      token: "approved",
    };
  api.prepareNode.mockReturnValueOnce({ promise: Promise.resolve(preview), cancel: vi.fn() }).mockReturnValueOnce({
    promise: Promise.resolve({
      ...preview,
      token: "",
      counts: { blocked: 1 },
      rows: [{ state: "blocked", namespace: "other", name: "pod", uid: "p", reason: "Temporary Pod storage (emptyDir)" }],
    }),
    cancel: vi.fn(),
  });
  const button = (name: string) => Array.from(document.querySelectorAll("button")).find((b) => b.textContent === name);
  try {
    await act(async () =>
      root.render(<NodeActionDialog source={source} cluster="A" action="drain" onDismiss={() => {}} onExecute={execute} />),
    );
    await act(async () => button("Prepare review")!.click());
    expect(document.body.textContent).toContain("across all namespaces");
    expect(document.body.textContent).toContain("stays cordoned");
    expect(button("Confirm Drain")!.disabled).toBe(true);
    const input = document.querySelector("input")!;
    await act(async () => {
      Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")!.set!.call(input, "test-node");
      input.dispatchEvent(new Event("input", { bubbles: true }));
    });
    expect(button("Confirm Drain")!.disabled).toBe(false);
    const select = document.querySelector("select")!;
    await act(async () => {
      select.value = "2";
      select.dispatchEvent(new Event("change", { bubbles: true }));
    });
    expect(api.revokeNode).toHaveBeenCalledWith("approved");
    expect(button("Confirm Drain")).toBeUndefined();
    await act(async () => button("Prepare review")!.click());
    expect(api.prepareNode).toHaveBeenLastCalledWith(
      expect.objectContaining({ waitPreset: 2, sourceVersion: "7", resource: source.resource }),
    );
    expect(document.body.textContent).toContain("other/pod");
    expect(document.body.textContent).toContain("emptyDir");
    expect(button("Confirm Drain")).toBeUndefined();
    expect(execute).not.toHaveBeenCalled();
  } finally {
    await act(async () => root.unmount());
    host.remove();
    vi.unstubAllGlobals();
  }
});

test("same-name connection switch revokes a late review and stale detail has no Node menu", async () => {
  const { ResourceDetail: Detail } = await import("../workspace/ResourceDetail");
  const { emptyKind } = await import("../workloads/state");
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  const host = document.createElement("div");
  document.body.append(host);
  const root = createRoot(host);
  const render = (id: string, stale = false) => {
    const resource = { kind: "Node", apiVersion: "v1", name: "same", uid: id, namespace: "", connection: { id, generation: 1 } },
      data = { resource, resourceVersion: "7", objectJSON: '{"spec":{}}' };
    const controller = {
      selection: { resource },
      activeSection: "Overview",
      sections: { Overview: { data } },
      inventory: emptyKind(),
    } as unknown as import("../workloads/useWorkloads").WorkloadController;
    root.render(<Detail controller={controller} context={id} stale={stale} canReviewOperation={!stale} onOperation={vi.fn()} />);
  };
  let resolve!: (v: { token: string }) => void;
  const cancel = vi.fn();
  api.prepareNode.mockReturnValueOnce({
    promise: new Promise((r) => {
      resolve = r;
    }),
    cancel,
  });
  try {
    await act(async () => render("a"));
    const menu = host.querySelector<HTMLSelectElement>('select[aria-label="Node actions"]')!;
    expect([...menu.options].map((o) => o.value)).toEqual(["", "cordon", "drain"]);
    await act(async () => {
      menu.value = "drain";
      menu.dispatchEvent(new Event("change", { bubbles: true }));
    });
    await act(async () => [...host.querySelectorAll("button")].find((b) => b.textContent === "Prepare review")!.click());
    await act(async () => render("b"));
    expect(cancel).toHaveBeenCalledOnce();
    await act(async () => resolve({ token: "late-a" }));
    expect(api.revokeNode).toHaveBeenCalledWith("late-a");
    expect(host.querySelector("dialog")).toBeNull();
    await act(async () => render("b", true));
    expect(host.querySelector('[aria-label="Node actions"]')).toBeNull();
  } finally {
    await act(async () => root.unmount());
    host.remove();
    vi.unstubAllGlobals();
  }
});

test("keeps a ten minute drain after Quick expires", async () => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  vi.useFakeTimers();
  const host = document.createElement("div");
  document.body.append(host);
  const root = createRoot(host);
  const step = { threadID: "thread", requestID: "run", stepID: "step", revision: 1 };
  const resource = { kind: "Node", apiVersion: "v1", name: "web", uid: "uid", namespace: "", connection: { id: "a", generation: 1 } };
  const row = {
    operationID: "native",
    action: "node",
    state: "running",
    resource,
    cluster: "test",
    startedAt: "",
    finishedAt: null,
    problem: null,
    scale: null,
    restart: null,
    delete: null,
    node: { action: "drain", cordoned: true, counts: { candidate: 1 }, detailsExpired: false, reason: "", updatedAt: "" },
  } satisfies OperationResult;
  const { cancelDrain } = api;
  const executeNode = chat.ConfirmAction;
  chat.OpenAction.mockResolvedValue({ action: "drain", resource, version: "7" });
  chat.PrepareAction.mockResolvedValue({
    node: { resource, token: "handle", typed: true, rows: [], counts: {}, expiresAt: new Date(Date.now() + 60000).toISOString() },
  });
  executeNode.mockResolvedValue({ operation: row });
  const button = (name: string) => [...document.querySelectorAll("button")].find((b) => b.textContent === name)!;
  const showResults = () =>
    root.render(
      <OperationResults
        selectedID="native"
        results={[row]}
        pending={0}
        error=""
        onClose={vi.fn()}
        onRefresh={vi.fn()}
        onTarget={vi.fn()}
        canOpen={() => false}
      />,
    );
  try {
    await act(async () => root.render(<ActionReview step={step} cluster="test" onClose={showResults} onResult={vi.fn()} />));
    expect(document.body.textContent).toContain("across all namespaces");
    await act(async () => {
      const select = document.querySelector("select")!;
      select.value = "10";
      select.dispatchEvent(new Event("change", { bubbles: true }));
    });
    await act(async () => button("Prepare review").click());
    expect(chat.PrepareAction).toHaveBeenCalledWith(expect.any(String), step, {
      node: expect.objectContaining({ waitPreset: 10, resource }),
    });
    await act(async () => {
      const input = document.querySelector("input")!;
      Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")!.set!.call(input, "web");
      input.dispatchEvent(new Event("input", { bubbles: true }));
    });
    await act(async () => button("Confirm Drain").click());
    await act(async () => vi.advanceTimersByTime(120000));
    expect(cancelDrain).not.toHaveBeenCalled();
    await act(async () =>
      root.render(<OperatorPlan plan={{ key: step, action: "drain", canContinue: true } as PlanView} onContinue={showResults} />),
    );
    await act(async () => button("Continue").click());
    expect(executeNode).toHaveBeenCalledTimes(1);
    expect(executeNode).toHaveBeenCalledWith(step, "handle", "web");
    await act(async () => button("Cancel drain").click());
    expect(cancelDrain).toHaveBeenCalledWith("native");
    expect(document.body.textContent).toContain("cordoned");
  } finally {
    await act(async () => root.unmount());
    host.remove();
    vi.useRealTimers();
    vi.unstubAllGlobals();
  }
});
