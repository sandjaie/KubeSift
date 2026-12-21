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
import { NamespaceControl } from "./NamespaceControl";
const { load, cancel } = vi.hoisted(() => ({ load: vi.fn(), cancel: vi.fn() }));
vi.mock("../workloads/inventory", () => ({ readInventory: load }));
vi.mock("../connections/api", () => ({ message: String }));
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

test("the browse button survives mouse-down with search focused and preserves keyboard dismissal", async () => {
  const host = document.createElement("div");
  document.body.append(host);
  const root = createRoot(host);
  const onSelect = vi.fn();
  try {
    await act(async () =>
      root.render(
        <NamespaceControl
          namespace="shop"
          names={["shop", "ops"]}
          complete
          disabled={false}
          onSelect={onSelect}
          browse={{ connection, kind: "Pod", onOpen: vi.fn() }}
        />,
      ),
    );
    const trigger = host.querySelector<HTMLButtonElement>(".namespace-trigger")!;
    const open = async () => {
      await act(async () => trigger.click());
      const input = host.querySelector<HTMLInputElement>('[role="combobox"]')!;
      expect(document.activeElement).toBe(input);
      return input;
    };
    const first = await open();
    await act(async () => {
      first.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
    });
    expect(host.querySelector(".namespace-popover")).toBeNull();
    await open();
    const browse = host.querySelector<HTMLButtonElement>(".namespace-browse")!;
    await act(async () => {
      browse.focus();
      browse.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true, isComposing: true }));
    });
    expect(browse.isConnected).toBe(true);
    await act(async () => {
      browse.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
    });
    expect(host.querySelector(".namespace-popover")).toBeNull();
    expect(document.activeElement).toBe(trigger);
    const input = await open();
    const button = host.querySelector<HTMLButtonElement>(".namespace-browse")!;
    await act(async () => {
      // WebKit blurs search with a null relatedTarget before a button click.
      if (button.dispatchEvent(new MouseEvent("mousedown", { bubbles: true, cancelable: true }))) input.blur();
    });
    expect(button.isConnected).toBe(true);
    await act(async () => {
      button.dispatchEvent(new MouseEvent("mouseup", { bubbles: true }));
      button.click();
    });
    expect(host.querySelector("dialog")?.textContent).toContain("All namespaces");
    expect(onSelect).not.toHaveBeenCalled();
  } finally {
    await act(async () => root.unmount());
    host.remove();
  }
});
