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
import { InvestigationPanel } from "./InvestigationPanel";
test("Ask AI opens provider settings without discovery", async () => {
  const host = document.createElement("div"),
    root = createRoot(host),
    onSettings = vi.fn();
  await act(async () => root.render(<InvestigationPanel onClose={vi.fn()} onSettings={onSettings} />));
  expect(host.textContent).toContain("not available");
  host.querySelectorAll("button")[1].click();
  expect(onSettings).toHaveBeenCalledOnce();
  expect(host.querySelector("input")).toBeNull();
  await act(async () => root.unmount());
});
