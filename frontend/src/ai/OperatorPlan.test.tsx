// @vitest-environment happy-dom
/*
Purpose: Exercise the native review across both chat layouts.
Used by: Sift desktop UI tests.
Responsibilities: Preserve one dialog and send a handle only once.
Important: Use a synthetic bridge and never contact a real provider.
*/
import { act, useState } from "react";
import { createRoot } from "react-dom/client";
import { expect, test, vi } from "vitest";
import { OperatorPlan } from "./OperatorPlan";
import { ActionReview } from "./ActionReview";
import type { PlanView } from "../../bindings/internal/ai/models";

const api = vi.hoisted(() => ({
  ActionResultID: vi.fn(),
  OpenAction: vi.fn(),
  PrepareAction: vi.fn(),
  ConfirmAction: vi.fn(),
  RevokeAction: vi.fn(),
  DismissAction: vi.fn(),
}));
const manualExecute = vi.hoisted(() => vi.fn());
vi.mock("./api", () => ({ api }));
vi.mock("../../bindings/internal/desktop", () => ({
  ExplorerService: { ExecuteScale: manualExecute, CancelWorkloadRead: vi.fn(async () => {}) },
}));
vi.mock("../workspace/ResourceOverview", () => ({
  overviewObject: (source: { objectJSON: string }) => JSON.parse(source.objectJSON),
  evidenceTime: String,
}));
vi.mock("../connections/api", () => ({ message: String }));

test("shows one plan and one native approval across layout changes", async () => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  const host = document.createElement("div");
  document.body.append(host);
  const root = createRoot(host);
  const key = { threadID: "a", requestID: "run", stepID: "one", revision: 1 };
  const resource = {
    connection: { id: "c", generation: 1 },
    apiVersion: "apps/v1",
    kind: "Deployment",
    namespace: "shop",
    name: "web",
    uid: "uid",
  };
  const plan = {
    key,
    goal: "Restore web",
    outline: ["Inspect workload", "Change desired replicas", "Check readiness"],
    steps: [{ summary: "Scale web", state: "Review needed" }],
    action: "scale",
    current: 0,
    target: "Deployment shop/web",
    canReview: true,
    canReject: true,
  } as PlanView;
  api.OpenAction.mockResolvedValue({ action: "scale", resource, version: "7", desired: 1, replicas: 2 });
  api.PrepareAction.mockResolvedValue({
    scale: {
      resource,
      sourceVersion: "7",
      token: "handle",
      before: 1,
      after: 2,
      impact: {},
      expiresAt: new Date(Date.now() + 60000).toISOString(),
    },
  });
  api.ConfirmAction.mockResolvedValue({ scale: { state: "accepted" } });
  function Harness({ expanded }: { expanded: boolean }) {
    const [review, setReview] = useState(false);
    return (
      <>
        <section key={String(expanded)}>
          <OperatorPlan plan={plan} onReview={() => setReview(true)} onReject={vi.fn()} />
        </section>
        {review && <ActionReview step={key} cluster="kind-dev-local-a" onClose={() => setReview(false)} onResult={vi.fn()} />}
      </>
    );
  }
  const button = (label: string) => Array.from(host.querySelectorAll("button")).find((b) => b.textContent === label)!;
  await act(async () => root.render(<Harness expanded={false} />));
  await act(async () => button("Review change").click());
  expect(host.textContent).toContain("Current desired replicas: 1");
  await act(async () => host.querySelector<HTMLButtonElement>("dialog .primary")!.click());
  await act(async () => root.render(<Harness expanded />));
  expect(host.querySelectorAll("dialog")).toHaveLength(1);
  expect(api.OpenAction).toHaveBeenCalledTimes(1);
  expect(host.textContent).toContain("Fewer replicas can terminate Pods");
  expect(host.textContent).toContain("Expect 1 Pod to start");
  expect(host.textContent).toContain("Suggested steps · no actions queued");
  expect(host.querySelectorAll('[aria-current="step"]')).toHaveLength(1);
  const confirm = button("Confirm scale");
  await act(async () => {
    confirm.click();
    confirm.click();
  });
  expect(confirm.disabled || !confirm.isConnected).toBe(true);
  expect(api.ConfirmAction).toHaveBeenCalledTimes(1);
  expect(api.ConfirmAction).toHaveBeenCalledWith(key, "handle", "");
  expect(manualExecute).not.toHaveBeenCalled();
  expect(api.DismissAction).not.toHaveBeenCalled();
  await act(async () => root.unmount());
  host.remove();
  vi.unstubAllGlobals();
});

test("retires scale review instructions after the native decision", async () => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  const host = document.createElement("div");
  const root = createRoot(host);
  const plan = { action: "scale", reason: "Review the proposed count", canReview: true } as PlanView;
  await act(async () => root.render(<OperatorPlan plan={plan} />));
  expect(host.textContent).toContain(plan.reason);
  for (const state of ["Rejected", "accepted"]) {
    await act(async () => root.render(<OperatorPlan plan={{ ...plan, state, canReview: false }} />));
    expect(host.textContent).not.toContain(plan.reason);
  }
  await act(async () => root.unmount());
  vi.unstubAllGlobals();
});

test("links only submitted steps to their original result after a revision", async () => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  const host = document.createElement("div");
  const root = createRoot(host);
  const results = vi.fn();
  const plan = { state: "Ended", steps: [{ state: "Ended", summary: "Scale" }] } as PlanView;
  await act(async () => root.render(<OperatorPlan plan={plan} onResults={results} />));
  expect(host.textContent).not.toContain("Results");
  const revised = {
    ...plan,
    submitted: true,
    steps: [
      { state: "accepted", summary: "Scale", reason: "", effect: "observed", resultID: "local-scale" },
      { state: "Rejected", summary: "Restart", reason: "", effect: "" },
    ],
  };
  await act(async () => root.render(<OperatorPlan plan={revised} onResults={results} />));
  expect(host.querySelectorAll("button")).toHaveLength(1);
  await act(async () => host.querySelector("button")!.click());
  expect(results.mock.calls[0]?.[0]).toBe("local-scale");
  await act(async () => root.unmount());
  vi.unstubAllGlobals();
});

test("resolves the submitted step after navigation without opening unrelated results", async () => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  const host = document.createElement("div");
  document.body.append(host);
  const root = createRoot(host);
  const results = vi.fn();
  const key = { threadID: "a", requestID: "run", stepID: "two", revision: 2 };
  const plan = {
    key,
    state: "Check Results",
    target: "Deployment shop/web",
    submitted: true,
    current: 1,
    steps: [
      { state: "accepted", summary: "Scale web", resultID: "first" },
      { state: "Check Results", summary: "Restart web" },
    ],
  } as PlanView;
  api.ActionResultID.mockResolvedValueOnce("").mockResolvedValueOnce("second");
  await act(async () => root.render(<OperatorPlan plan={plan} onResults={results} />));
  await act(async () => host.querySelectorAll("button")[1].click());
  expect(results).not.toHaveBeenCalled();
  expect(host.textContent).toContain("not available yet");
  await act(async () => root.render(null));
  await act(async () => root.render(<OperatorPlan plan={plan} onResults={results} />));
  await act(async () => host.querySelectorAll("button")[1].click());
  expect(api.ActionResultID).toHaveBeenCalledWith(key);
  expect(results).toHaveBeenCalledWith("second");
  await act(async () => root.unmount());
  host.remove();
  vi.unstubAllGlobals();
});
