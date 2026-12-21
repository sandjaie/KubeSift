// @vitest-environment happy-dom
/*
Purpose: Check multi-namespace browsing boundaries.
Used by: Explorer component tests.
Responsibilities: Exercise explicit reads, incomplete discovery and cancellation.
Important: Synthetic targets only.
*/
import { act } from "react";
import { createRoot } from "react-dom/client";
import { test, expect, vi } from "vitest";
import { NamespaceBrowser } from "./NamespaceBrowser";
const { load, cancel } = vi.hoisted(() => ({ load: vi.fn(), cancel: vi.fn() }));
vi.mock("../workloads/inventory", () => ({ readInventory: load }));
const connection = { id: "test", generation: 3 };
test("lists checked namespaces only and opens a concrete target", async () => {
  const host = document.createElement("div"),
    root = createRoot(host),
    onOpen = vi.fn();
  document.body.append(host);
  const resource = { kind: "Pod", namespace: "shop", name: "store", uid: "one", connection, apiVersion: "v1" };
  load.mockImplementation((_c, n) => ({
    promise: Promise.resolve({ page: { nextCursor: "next" }, items: [{ resource: { ...resource, namespace: n } }] }),
    cancel,
  }));
  await act(async () =>
    root.render(
      <NamespaceBrowser
        connection={connection}
        names={["shop", "ops"]}
        complete={true}
        namespace="shop"
        kind="Pod"
        onOpen={onOpen}
        onCancel={vi.fn()}
      />,
    ),
  );
  const click = async (label: string) =>
    act(async () =>
      Array.from(host.querySelectorAll<HTMLElement>("button,label"))
        .find((x) => x.textContent?.trim() === label)!
        .click(),
    );
  expect(load).not.toHaveBeenCalled();
  await click("All namespaces");
  await click("ops");
  await click("Browse");
  expect(load.mock.calls).toEqual([[connection, "shop", "Pod", ""]]);
  for (let i = 0; i < 20; i++) await click("Next");
  expect(host.textContent).toContain("Page limit reached");
  await click("Previous");
  expect(host.textContent).not.toContain("Page limit reached");
  await click("store");
  expect(onOpen).toHaveBeenCalledWith(resource);
  await act(async () => root.unmount());
  host.remove();
});
test("incomplete discovery never claims all and closes pending reads", async () => {
  const host = document.createElement("div"),
    root = createRoot(host);
  document.body.append(host);
  cancel.mockClear();
  load.mockReturnValue({ promise: new Promise(() => {}), cancel });
  await act(async () =>
    root.render(
      <NamespaceBrowser
        connection={connection}
        names={["shop", "ops"]}
        complete={false}
        namespace="shop"
        kind="Pod"
        onOpen={vi.fn()}
        onCancel={vi.fn()}
      />,
    ),
  );
  expect(host.textContent).toContain("All known namespaces");
  await act(async () =>
    Array.from(host.querySelectorAll("button"))
      .find((x) => x.textContent === "Browse")!
      .click(),
  );
  await act(async () => root.unmount());
  expect(cancel).toHaveBeenCalled();
  host.remove();
});
