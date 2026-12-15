// @vitest-environment happy-dom
/*
Purpose: Keep Connect bound to the exact snapshot approved by the native guard.
Used by: Settings regression tests.
Responsibilities: Exercise review, successful reload and subsequent external changes.
Important: No real helper, credentials or cluster access.
*/
import { act } from "react";
import { createRoot } from "react-dom/client";
import { test, expect, vi } from "vitest";
import type { ConnectionsController } from "../connections/useConnections";
import { TrustSettings } from "./TrustSettings";
const api = vi.hoisted(() => ({
  TrustedHelpers: vi.fn(async () => []),
  ReviewHelper: vi.fn(async () => ({ id: "ticket", executable: "fixture" })),
  ApproveHelper: vi.fn(async () => "approved"),
}));
vi.mock("../../bindings/internal/desktop", () => ({ ExplorerService: api }));
test("Connect follows only the newly approved snapshot and remains explicit", async () => {
  const host = document.createElement("div"),
    root = createRoot(host);
  document.body.append(host);
  const target = {
    sourceId: "a",
    snapshotId: "old",
    context: "dev",
    sourceDisplay: "test",
    namespace: "ns",
    environment: "",
    endpoint: "https://fake.invalid",
    labelNeedsReview: false,
  };
  const onConnect = vi.fn();
  function render(snapshotId: string) {
    const controller = {
      state: { sources: [{ contexts: [{ ...target, snapshotId }] }] },
      refreshSources: vi.fn(),
      poll: vi.fn(),
    } as unknown as ConnectionsController;
    root.render(<TrustSettings controller={controller} target={target} onConnect={onConnect} />);
  }
  const button = (name: string) => Array.from(host.querySelectorAll("button")).find((b) => b.textContent === name)!;
  try {
    await act(async () => render("old"));
    await act(async () => button("Review helper").click());
    await act(async () => button("Approve helper").click());
    await act(async () => render("approved"));
    expect(onConnect).not.toHaveBeenCalled();
    expect(button("Connect").disabled).toBe(false);
    await act(async () => button("Connect").click());
    expect(onConnect).toHaveBeenCalledWith({ ...target, snapshotId: "approved" });
    await act(async () => render("unrelated"));
    expect(button("Connect").disabled).toBe(true);
  } finally {
    await act(async () => root.unmount());
    host.remove();
  }
});
