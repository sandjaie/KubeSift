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
const api = vi.hoisted(() => ({ PreviewExcerpt: vi.fn(), DecideExcerpt: vi.fn(), ConfirmAction: vi.fn() }));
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
    eventItems: [1, 2],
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

test("a different event must be reviewed before sharing", async () => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  const host = document.createElement("div");
  const root = createRoot(host);
  const preview = {
    id: "old",
    evidence: "E1",
    source: "event",
    target: "shop",
    model: "model",
    destination: "test.invalid",
    at: "now",
    item: 1,
    eventItems: [1, 2],
    first: 1,
    last: 1,
    lines: 1,
    truncated: false,
    text: "Old message",
  };
  try {
    await act(async () => root.render(<ExcerptReview thread="t" request="r" preview={preview} />));
    const select = host.querySelector<HTMLSelectElement>('[aria-label="Event item"]')!;
    expect(select).toBeTruthy();
    await act(async () => {
      select.value = "2";
      select.dispatchEvent(new Event("change", { bubbles: true }));
    });
    expect(host.querySelector("pre")).toBeNull();
    expect([...host.querySelectorAll("button")].find((b) => b.textContent === "Share for this run")?.disabled).toBe(true);
    await act(async () => [...host.querySelectorAll("button")].find((b) => b.textContent === "Update preview")!.click());
    expect(api.PreviewExcerpt).toHaveBeenCalledWith("t", "r", "E1", 2, 1, 20);
    expect(api.DecideExcerpt).not.toHaveBeenCalledWith("t", "r", "old", true);
    const failed = { ...preview, id: "decline-only", item: 2, lines: 0, text: "", unavailable: true };
    await act(async () => root.render(<ExcerptReview key={failed.id} thread="t" request="r" preview={failed} />));
    expect(host.querySelector('[role="alert"]')?.textContent).toContain("unavailable");
    expect(host.querySelector("pre")).toBeNull();
    const button = (label: string) => [...host.querySelectorAll("button")].find((b) => b.textContent === label)!;
    expect(button("Share for this run").disabled).toBe(true);
    expect(button("Update preview").disabled).toBe(false);
    await act(async () => button("Decline").click());
    expect(api.DecideExcerpt).toHaveBeenCalledWith("t", "r", failed.id, false);
  } finally {
    await act(async () => root.unmount());
    vi.unstubAllGlobals();
  }
});
