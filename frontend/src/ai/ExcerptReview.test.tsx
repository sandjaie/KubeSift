// @vitest-environment happy-dom
/*
Purpose: Exercise excerpt decisions separately from native approvals.
Used by: Sift UI tests.
Responsibilities: Confirm the exact preview and continue after a decline.
Important: No live backend or external provider is involved.
*/
import { act } from "react";
import { createRoot } from "react-dom/client";
import { expect, test, vi } from "vitest";
import { ExcerptReview } from "./ExcerptReview";
const api = vi.hoisted(() => ({ DecideExcerpt: vi.fn(), ConfirmAction: vi.fn() }));
vi.mock("./api", () => ({ api }));
test("declines sharing without cancelling investigation", async () => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  const host = document.createElement("div");
  const root = createRoot(host);
  const nextRead = vi.fn();
  api.DecideExcerpt.mockImplementation(async () => nextRead());
  const preview = {
    id: "id",
    evidence: "E1",
    source: "event",
    target: "shop",
    model: "model",
    destination: "test.invalid",
    at: "now",
    item: 1,
    first: 1,
    last: 2,
    lines: 3,
    truncated: true,
    text: "<b>untrusted</b>",
  };
  await act(async () => root.render(<ExcerptReview thread="t" request="r" preview={preview} />));
  expect(host.querySelector("pre")?.textContent).toBe(preview.text);
  expect(host.querySelector("b")).toBeNull();
  expect(host.textContent).toContain("test.invalid");
  await act(async () => [...host.querySelectorAll("button")].find((b) => b.textContent === "Decline")!.click());
  expect(api.DecideExcerpt).toHaveBeenCalledWith("t", "r", "id", false);
  expect(nextRead).toHaveBeenCalledTimes(1);
  expect(api.ConfirmAction).not.toHaveBeenCalled();
  await act(async () => root.unmount());
  vi.unstubAllGlobals();
});
