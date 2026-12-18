// @vitest-environment happy-dom
/*
Purpose: Exercise scoped OpenShift navigation and reviewed controls with a mounted workspace.
Used by: Workflow UI contract checks.
Responsibilities: Confirm controlled projections, explicit logs and revocation on navigation.
Important: Bridge responses are synthetic and never connected to a cluster.
*/
import { act } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, expect, test, vi } from "vitest";
import type { OperationResult } from "../operations/api";
import { WorkflowWorkspace } from "./WorkflowWorkspace";
import type { WorkflowItem, APIResourceDescriptor, WorkflowQuery } from "../../bindings/internal/kube/models";
import type { LogSessionsController } from "../sessions/useLogSessions";
const api = vi.hoisted(() => ({
  ReadWorkflow: vi.fn(),
  ReadRouteService: vi.fn(),
  PrepareRoute: vi.fn(),
  RevokeRoute: vi.fn(),
  PrepareBuildAction: vi.fn(),
  RevokeBuildAction: vi.fn(),
  PrepareOperator: vi.fn(),
  RevokeOperator: vi.fn(),
}));
vi.mock("../workloads/api", () => ({
  readRequest: (fn: (id: string) => Promise<unknown>) => ({ promise: fn("fixture"), cancel: () => {} }),
}));
vi.mock("../connections/api", () => ({ api, message: String }));
afterEach(() => {
  vi.clearAllMocks();
  vi.unstubAllGlobals();
});
const connection = { id: "origin", generation: 2 };
async function mount(kind: string, fields: object, results: OperationResult[] = []) {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  const group =
    kind === "Route"
      ? "route.openshift.io"
      : kind === "Subscription" || kind === "ClusterServiceVersion"
        ? "operators.coreos.com"
        : "build.openshift.io";
  const descriptor = (k: string): APIResourceDescriptor => ({
    group,
    version: "v1",
    resource: k.toLowerCase() + "s",
    kind: k,
    namespaced: true,
    list: true,
    get: true,
    patch: true,
    delete: true,
    create: true,
    mode: "generic",
    reason: "",
    handle: k,
  });
  const item: WorkflowItem = {
    resource: { connection, namespace: "team", apiVersion: group + "/v1", kind, name: "demo", uid: "one" },
    version: "3",
    fields: JSON.stringify(fields),
  };
  api.ReadWorkflow.mockImplementation(async (_id: string, q: WorkflowQuery) => {
    expect(q.connection).toEqual(connection);
    expect(q.namespace).toBe("team");
    expect(q.projectUID).toBe("project-one");
    return { items: [item], next: "" };
  });
  const open = vi.fn(async () => {});
  const submit = vi.fn(),
    host = document.body.appendChild(document.createElement("div")),
    root = createRoot(host);
  const render = async (ns = "team") =>
    act(async () =>
      root.render(
        <WorkflowWorkspace
          connection={connection}
          key={ns}
          namespace={ns}
          projectUID="project-one"
          resources={
            kind === "Subscription"
              ? [
                  descriptor(kind),
                  descriptor("InstallPlan"),
                  descriptor("OperatorGroup"),
                  descriptor("PackageManifest"),
                  descriptor("CatalogSource"),
                ]
              : [descriptor(kind)]
          }
          split={{ widthPercent: 45, heightPercent: 45, onResize: vi.fn(), onCommit: vi.fn() }}
          results={results}
          openGeneric={vi.fn()}
          actions={{ "buildconfigs/instantiate": true, "builds/clone": true, "builds/log": true }}
          logs={{ store: { open }, sessions: [] } as unknown as LogSessionsController}
          submit={submit}
        />,
      ),
    );
  await render();
  const click = async (name: string) => {
    const b = [...host.querySelectorAll("button")].find((b) => b.textContent === name);
    expect(b, name).toBeTruthy();
    await act(async () => b!.click());
  };
  const close = async () => {
    await act(async () => root.unmount());
    host.remove();
  };
  return { host, click, close, submit, open, render, item };
}
test("Route lookup opens the current Service, returns to the source and revokes its reviewed deletion", async () => {
  const v = await mount("Route", { spec: { to: { name: "backend" }, alternateBackends: [] }, status: { ingress: [] } });
  try {
    api.ReadRouteService.mockResolvedValue({ resource: { name: "backend", uid: "service-one" }, type: "ClusterIP", ports: ["web 80/TCP"] });
    api.PrepareRoute.mockResolvedValue({ cluster: "origin", token: "review", typed: true, name: "demo" });
    await v.click("demo");
    await v.click("backend");
    expect(v.host.textContent).toContain("web 80/TCP");
    await v.click("Back to Route");
    await v.click("Delete Route");
    await v.click("Review change");
    expect(v.host.querySelector("dialog")?.textContent).toContain("Type demo");
    await v.click("Cancel");
    expect(api.RevokeRoute).toHaveBeenCalledWith("delete-route", "review");
    expect(v.submit).not.toHaveBeenCalled();
  } finally {
    await v.close();
  }
});
test("Build logs open only on request and a pending cancel review revokes on departure", async () => {
  const v = await mount("Build", { phase: "Running", sourceType: "Git" });
  api.PrepareBuildAction.mockResolvedValue({ token: "build-token", name: "demo" });
  await v.click("demo");
  expect(v.open).not.toHaveBeenCalled();
  await v.click("Open logs");
  const signal = v.open.mock.calls[v.open.mock.calls.length - 1] as unknown as [unknown, string, string, AbortSignal];
  expect(signal[3].aborted).toBe(false);
  await v.click("Close logs");
  expect(signal[3].aborted).toBe(true);
  await v.click("Open logs");
  const reopened = v.open.mock.calls[v.open.mock.calls.length - 1] as unknown as [unknown, string, string, AbortSignal];
  const visibility = vi.spyOn(document, "hidden", "get").mockReturnValue(true);
  try {
    await act(async () => {
      document.dispatchEvent(new Event("visibilitychange"));
    });
    expect(reopened[3].aborted).toBe(true);
  } finally {
    visibility.mockRestore();
  }
  await v.click("Cancel build");
  await v.close();
  expect(api.RevokeBuildAction).toHaveBeenCalledWith("cancel-build", "build-token");
  expect(v.submit).not.toHaveBeenCalled();
});
test("Operator plan approval shows full impact and requires explicit acknowledgement", async () => {
  const v = await mount("Subscription", { approval: "Manual", plan: { name: "plan" } });
  try {
    api.PrepareOperator.mockResolvedValue({
      token: "plan-token",
      name: "plan",
      before: "cluster-wide ClusterRole demo-reader",
      typed: true,
    });
    await v.click("demo");
    await v.click("Review InstallPlan approval");
    await v.click("Review impact");
    expect(v.host.querySelector("dialog")?.textContent).toContain("cluster-wide ClusterRole demo-reader");
    const confirm = [...v.host.querySelectorAll("button")].find((b) => b.textContent === "Confirm approve-plan");
    expect(confirm?.disabled).toBe(true);
    await v.click("Cancel");
    expect(api.RevokeOperator).toHaveBeenCalledWith("approve-plan", "plan-token");
  } finally {
    await v.close();
  }
});

test("Create Route starts empty after inspecting reencrypt, and table includes path and each router", async () => {
  const v = await mount("Route", {
    spec: { host: "existing.test", path: "/blue", tls: { termination: "reencrypt" }, to: { name: "old-service" } },
    status: {
      ingress: [
        { routerName: "a", conditions: [{ type: "Admitted", status: "True" }] },
        { routerName: "b", conditions: [{ type: "Admitted", status: "False" }] },
      ],
    },
  });
  try {
    expect(v.host.querySelector("table")?.textContent).toContain("existing.test/blue");
    expect(v.host.querySelector("table")?.textContent).toContain("b False");
    await v.click("demo");
    await v.click("Create Route");
    expect([...v.host.querySelectorAll("dialog input")].every((i) => (i as HTMLInputElement).value === "")).toBe(true);
    expect((v.host.querySelector("dialog select") as HTMLSelectElement).value).toBe("");
  } finally {
    await v.close();
  }
});
test("an obsolete Project detail cannot replace a same-name selection after scope change", async () => {
  const v = await mount("Build", { phase: "Running" });
  try {
    let finish!: (p: unknown) => void;
    api.ReadWorkflow.mockImplementationOnce(() => new Promise((r) => (finish = r)));
    await v.click("demo");
    const other = { ...v.item, resource: { ...v.item.resource, namespace: "second", uid: "second-uid" } };
    api.ReadWorkflow.mockResolvedValue({ items: [other], next: "" });
    await v.render("second");
    await v.click("demo");
    await act(async () => finish({ items: [v.item], next: "" }));
    expect(v.host.querySelector(".detail-pane")?.textContent).toContain("second-uid");
    expect(v.host.querySelector(".detail-pane")?.textContent).not.toContain("· one ·");
  } finally {
    await v.close();
  }
});
test("second-stage CSV removal requires a matching receipt and a fresh permitted review", async () => {
  const receipt = {
    action: "remove-subscription",
    state: "accepted",
    operationID: "prior",
    installedCSV: { connection, namespace: "team", uid: "one", name: "demo" },
  } as OperationResult;
  const v = await mount("ClusterServiceVersion", { phase: "Succeeded" }, [receipt]);
  try {
    await v.click("demo");
    await v.click("Remove installed CSV");
    api.PrepareOperator.mockRejectedValueOnce(new Error("Dependent inventory forbidden"));
    await v.click("Review impact");
    expect(api.PrepareOperator.mock.calls[0][1].removalID).toBe("prior");
    expect(v.host.querySelector("dialog")?.textContent).toContain("Dependent inventory forbidden");
    expect(v.submit).not.toHaveBeenCalled();
  } finally {
    await v.close();
  }
});

test("keeps Route inputs local", async () => {
  const { RouteAction } = await import("./RouteAction");
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  const host = document.body.appendChild(document.createElement("div")),
    root = createRoot(host);
  const target = { connection, kind: "Route", name: "web", namespace: "team", projectUID: "project-one", uid: "", cursor: "" };
  const confirmAction = vi.fn();
  const adapter = {
    revoke: vi.fn(),
    prepareRoute: vi.fn(() => ({ promise: Promise.reject(new Error("Project changed")), cancel: vi.fn() })),
  };
  try {
    await act(async () =>
      root.render(<RouteAction action="create-route" target={target} adapter={adapter} close={vi.fn()} submit={confirmAction} />),
    );
    const input = [...host.querySelectorAll("input")].find((i) => i.closest("label")?.textContent?.includes("Host"))!;
    await act(async () => {
      Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")!.set!.call(input, "private.example");
      input.dispatchEvent(new Event("input", { bubbles: true }));
      const service = [...host.querySelectorAll("input")].find((i) => i.closest("label")?.textContent?.includes("Primary Service"))!;
      Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")!.set!.call(service, "web");
      service.dispatchEvent(new Event("input", { bubbles: true }));
    });
    await act(async () => [...host.querySelectorAll("button")].find((b) => b.textContent === "Review change")!.click());
    expect(adapter.prepareRoute).toHaveBeenCalledWith(
      expect.objectContaining({ target, fields: expect.objectContaining({ host: "private.example" }) }),
    );
    expect(host.textContent).toContain("Project changed");
    expect(api.PrepareRoute).not.toHaveBeenCalled();
    expect(confirmAction).not.toHaveBeenCalled();
  } finally {
    await act(async () => root.unmount());
    host.remove();
  }
});

test("requires a separate review for CSV removal", async () => {
  const { OperatorReview } = await import("./OperatorControls");
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  const host = document.body.appendChild(document.createElement("div")),
    root = createRoot(host);
  const confirmAction = vi.fn();
  const adapter = { revoke: vi.fn(), prepareOperator: vi.fn() };
  const click = async (label: string) =>
    act(async () => [...host.querySelectorAll("button")].find((b) => b.textContent === label)!.click());
  try {
    for (const action of ["remove-subscription", "remove-csv"] as const) {
      const csv = action === "remove-csv",
        name = csv ? "demo.v1" : "demo";
      const resource = {
        connection,
        kind: csv ? "ClusterServiceVersion" : "Subscription",
        namespace: "team",
        apiVersion: "operators.coreos.com/v1alpha1",
        name,
        uid: name + "-uid",
      };
      const target = { ...resource, projectUID: "project-one", cursor: "" };
      const item = { resource, version: "3", fields: "{}" };
      adapter.prepareOperator.mockReturnValue({
        promise: Promise.resolve({ token: action + "-token", name, typed: true, impact: "independent impact" }),
        cancel: vi.fn(),
      });
      await act(async () =>
        root.render(
          <OperatorReview
            key={action}
            action={action}
            item={item}
            target={target}
            adapter={adapter}
            close={vi.fn()}
            submit={confirmAction}
            removalID={csv ? "prior" : ""}
          />,
        ),
      );
      await click("Review impact");
      expect(confirmAction).toHaveBeenCalledTimes(csv ? 1 : 0);
      await act(async () => host.querySelector<HTMLInputElement>('input[type="checkbox"]')!.click());
      const input = host.querySelectorAll("input")[1];
      await act(async () => {
        Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")!.set!.call(input, name);
        input.dispatchEvent(new Event("input", { bubbles: true }));
      });
      await click("Confirm " + action);
    }
    expect(confirmAction).toHaveBeenCalledTimes(2);
    expect(confirmAction).toHaveBeenLastCalledWith("remove-csv", "remove-csv-token", "demo.v1");
  } finally {
    await act(async () => root.unmount());
    host.remove();
  }
});
