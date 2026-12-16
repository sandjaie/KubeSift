// @vitest-environment happy-dom
/*
Purpose: Verify setup navigation.
Used by: KubeSift Ask AI regression tests.
Responsibilities: Open the panel without provider traffic.
Important: Keep credentials and conversation content out of diagnostics.
*/
import { act } from "react";
import { createRoot } from "react-dom/client";
import { test, expect, vi } from "vitest";
import { InvestigationPanel } from "./InvestigationPanel";
import { useChat, general } from "./useChat";
import type { AIController } from "./useAISettings";
const api = vi.hoisted(() => ({
  OpenChat: vi.fn().mockRejectedValue(new Error("Set up a default AI profile in Settings.")),
  CheckChatTarget: vi.fn(),
  CheckTurn: vi.fn(async () => ({ code: "ready" })),
  StartTurn: vi.fn(),
  DiscoverAIModels: vi.fn(),
}));
vi.mock("./api", () => ({ api }));
vi.mock("@wailsio/runtime", () => ({ Events: { On: vi.fn() } }));
test("opens without provider traffic", async () => {
  const host = document.createElement("div"),
    root = createRoot(host),
    onSettings = vi.fn();
  api.CheckChatTarget.mockResolvedValue({ code: "missingProfile", message: "Set up a default AI profile in Settings." });
  const settings = {} as AIController;
  function Harness() {
    const chat = useChat(settings, general, { target: general, screen: "", kind: "" });
    return (
      <>
        <button onClick={() => void chat.open()}>Ask</button>
        <InvestigationPanel chat={chat} settings={settings} onClose={vi.fn()} onSettings={onSettings} />
      </>
    );
  }
  await act(async () => root.render(<Harness />));
  await act(async () => host.querySelector("button")!.click());
  expect(host.textContent).toContain("No live cluster access");
  Array.from(host.querySelectorAll("button"))
    .find((b) => b.textContent === "AI Providers")!
    .click();
  expect(onSettings).toHaveBeenCalledOnce();
  expect(api.StartTurn).not.toHaveBeenCalled();
  expect(api.DiscoverAIModels).not.toHaveBeenCalled();
  await act(async () => root.unmount());
});

test("keeps an unavailable target selected after its tab closes", async () => {
  const host = document.createElement("div"),
    root = createRoot(host);
  api.CheckChatTarget.mockResolvedValue({ code: "missingProfile", message: "Set up a default AI profile in Settings." });
  const settings = {} as AIController;
  function Harness() {
    const chat = useChat(settings, general, { target: general, screen: "", kind: "" });
    return (
      <>
        <button onClick={() => void chat.open({ general: false, cluster: { sourceID: "source", context: "test-a", snapshotID: "old" } })}>
          Ask
        </button>
        <InvestigationPanel chat={chat} settings={settings} onClose={vi.fn()} onSettings={vi.fn()} />
      </>
    );
  }
  api.CheckChatTarget.mockResolvedValueOnce({ code: "disabled", message: "AI is disabled", actions: ["manage"] });
  await act(async () => root.render(<Harness />));
  await act(async () => host.querySelector("button")!.click());
  expect(host.textContent).toContain("AI is disabled");
  const select = host.querySelector("select")!;
  expect(select.options[select.selectedIndex]?.textContent).toBe("test-a · source");
  await act(async () => root.unmount());
});
