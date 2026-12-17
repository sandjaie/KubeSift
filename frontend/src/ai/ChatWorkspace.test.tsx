// @vitest-environment happy-dom
/*
Purpose: Exercise the real app shell and chat in both layouts.
Used by: Conversation experience regression tests.
Responsibilities: Check navigation, keyboard control and preservation of mounted state.
Important: Mock desktop services and use synthetic resources only.
*/
import { act } from "react";
import { createRoot } from "react-dom/client";
import { test, expect, vi, beforeEach, afterEach } from "vitest";
import App from "../App";
const fixture = vi.hoisted(() => {
  const entry = { sourceId: "source", sourceDisplay: "fixture", snapshotId: "snap", context: "test-cluster" };
  const target = { general: false, cluster: { sourceID: "source", snapshotID: "snap", context: "test-cluster" } };
  const state = {
    sources: [{ sourceId: "source", path: "fixture", contexts: [entry] }],
    active: "tab",
    tabs: { tab: { entry, namespace: "test", view: { state: "failed", problem: { code: "trust_required" } } } },
  };
  const view = {
    threadID: "a",
    groupID: "g",
    target,
    model: "model",
    route: { profileID: "p", profileRevision: "r" },
    status: "ready",
    version: 1,
    turns: [],
    activeRequestID: "pending",
  };
  const api = {
    OpenChat: vi.fn(async () => view),
    ViewChat: vi.fn(async () => view),
    ListChats: vi.fn(async () => [{ threadID: "a", title: "Chat 1", status: "streaming" }]),
    StopChat: vi.fn(),
    CheckChatTarget: vi.fn(async () => ({ code: "ready" })),
    CheckTurn: vi.fn(async () => ({ code: "ready" })),
    StartTurn: vi.fn(),
    DiscoverAIModels: vi.fn(),
    GetAISettings: vi.fn(async () => ({
      profiles: [],
      rows: [{ target: target.cluster, mode: "inherit", resolution: { status: "noDefault" } }],
      unavailable: [],
    })),
  };
  const listeners = new Map<string, (event: unknown) => void>();
  return { state, api, view, listeners, commit: vi.fn(), connect: vi.fn(), save: vi.fn() };
});
vi.mock("@wailsio/runtime", () => ({
  Events: {
    On: (k: string, cb: (e: unknown) => void) => {
      fixture.listeners.set(k, cb);
      return () => {
        fixture.listeners.delete(k);
      };
    },
  },
}));
vi.mock("../../bindings/internal/desktop", () => {
  const mock = new Proxy({}, { get: () => async () => [] });
  return {
    AIService: fixture.api,
    PreferencesService: { GetPreferences: async () => ({ aiWidth: 354, appearance: "light" }), SetPreferences: fixture.save },
    Service: mock,
    ExplorerService: mock,
  };
});
vi.mock("../connections/useConnections", () => ({ useConnections: () => fixture }));
vi.mock("../openshift/useProjects", () => ({
  useProjects: () => ({ workflows: { resources: [{ group: "route.openshift.io" }] } }),
}));
vi.mock("../workspace/Workspace", () => ({
  Workspace: ({ onWorkflow }: { onWorkflow: (name: string) => void }) => (
    <>
      <button onClick={() => onWorkflow("Routes")}>Routes</button>
      <button aria-pressed="true" id="selection">
        Pod · api
      </button>
    </>
  ),
}));
vi.mock("../sessions/InteractiveSessions", () => ({
  InteractiveSessions: ({ expanded, onToggle }: { expanded: boolean; onToggle: () => void }) => (
    <button id="dock" aria-expanded={expanded} onClick={onToggle}>
      Sessions
    </button>
  ),
}));
let root: ReturnType<typeof createRoot>, host: HTMLDivElement;
const button = (label: string) =>
  Array.from(host.querySelectorAll("button")).find((b) => b.getAttribute("aria-label") === label || b.textContent === label)!;
const click = (label: string) =>
  act(async () => {
    const b = button(label);
    if (!b) throw Error("missing " + label);
    b.focus();
    b.click();
  });
const esc = () =>
  act(() => {
    document.activeElement?.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true, cancelable: true }));
  });
beforeEach(async () => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  vi.clearAllMocks();
  host = document.createElement("div");
  document.body.append(host);
  root = createRoot(host);
  await act(async () => root.render(<App />));
  await click("test-cluster");
  await click("Sessions");
  await click("Ask AI");
});
afterEach(async () => {
  await act(async () => root.unmount());
  host.remove();
});
test("expansion preserves workspace identity", async () => {
  const page = host.querySelector(".page-body")!,
    panel = host.querySelector("#ai-investigation-panel"),
    selected = host.querySelector("#selection"),
    dock = host.querySelector("#dock");
  const expandButton = button("Expand chat");
  await click("Expand chat");
  expect(page.hasAttribute("inert")).toBe(true);
  expect(host.querySelector(".main-columns")?.classList.contains("chat-expanded")).toBe(true);
  expect(host.querySelector('[aria-label="AI panel width"]')).toBeNull();
  expect(button("Stop")).toBeTruthy();
  esc();
  expect(host.querySelector(".page-body")).toBe(page);
  expect(page.hasAttribute("inert")).toBe(false);
  expect(host.querySelector("#ai-investigation-panel")).toBe(panel);
  expect(host.querySelector("#selection")).toBe(selected);
  expect(host.querySelector("#dock")).toBe(dock);
  expect(dock?.getAttribute("aria-expanded")).toBe("true");
  expect(host.querySelector<HTMLElement>(".product")?.style.getPropertyValue("--ai-width")).toBe("354px");
  expect(fixture.api.StopChat).not.toHaveBeenCalled();
  expect(fixture.save).not.toHaveBeenCalled();
  expect(document.activeElement).toBe(expandButton);
});
test("history opens on demand without replacing the conversation or active controls", async () => {
  const transcript = host.querySelector(".chat-history");
  await click("Expand chat");
  expect(button("History").getAttribute("aria-expanded")).toBe("false");
  expect(host.querySelector<HTMLElement>(".chat-navigation")?.hidden).toBe(true);
  await click("History");
  expect(host.querySelector<HTMLElement>(".chat-navigation")?.hidden).toBe(false);
  await click("History");
  expect(host.querySelector(".chat-history")).toBe(transcript);
  expect(button("Stop")).toBeTruthy();
  expect(host.querySelector('header [aria-label="Chat target"]')).toBeTruthy();
});
test("nested Escape closes only the dialog", async () => {
  await click("Expand chat");
  await click("History");
  await click("Delete Chat 1");
  const dialog = host.querySelector("dialog")!;
  esc();
  expect(host.querySelector(".chat-expanded")).toBeTruthy();
  await act(async () => {
    dialog.dispatchEvent(new Event("cancel", { cancelable: true }));
  });
  expect(host.querySelector("dialog")).toBeNull();
  expect(button("Restore sidebar")).toBeTruthy();
});
test("restores scroll after background chunks", async () => {
  const history = host.querySelector<HTMLElement>(".chat-history")!;
  Object.defineProperties(history, { scrollHeight: { value: 800, configurable: true }, clientHeight: { value: 160 } });
  history.scrollTop = 80;
  history.dispatchEvent(new Event("scroll", { bubbles: true }));
  await click("Expand chat");
  await click("Hide AI");
  expect(document.activeElement).toBe(button("Ask AI"));
  history.scrollTop = 0;
  fixture.api.ViewChat.mockResolvedValue({ ...fixture.view, version: 2 });
  await act(async () => fixture.listeners.get("ai-chat-changed")?.({ data: { threadID: "a", version: 2 } }));
  await click("Ask AI");
  expect(host.querySelector(".chat-expanded")).toBeNull();
  expect(history.scrollTop).toBe(80);
  fixture.api.ViewChat.mockResolvedValue(fixture.view);
});
test("opens settings from expanded chat", async () => {
  await click("Expand chat");
  await click("AI Providers");
  await act(async () => new Promise<void>((resolve) => requestAnimationFrame(() => resolve())));
  expect(host.querySelectorAll("#ai-providers")).toHaveLength(1);
  expect(document.activeElement).toBe(host.querySelector("#ai-providers"));
  expect(host.querySelector("#ai-providers h3")?.textContent).toBe("Providers");
  expect(host.querySelector(".chat-expanded")).toBeNull();
  expect(fixture.api.DiscoverAIModels).not.toHaveBeenCalled();
});
test("wordmark opens clusters once", async () => {
  await click("Expand chat");
  expect(host.querySelectorAll('button[aria-label="KubeSift clusters"]')).toHaveLength(1);
  await click("KubeSift clusters");
  expect(host.querySelectorAll(".cluster-list")).toHaveLength(1);
  expect(host.querySelector(".chat-expanded")).toBeNull();
  expect(host.textContent).not.toContain("Choose cluster");
  await click("Manage");
  expect(host.querySelector('dialog select[aria-label^="AI profile for test-cluster"]')).toBeTruthy();
  await click("Cancel");
  expect(document.activeElement).toBe(button("Manage"));
  expect(fixture.connect).not.toHaveBeenCalled();
  expect(fixture.api.StartTurn).not.toHaveBeenCalled();
});
test("menu reaches settings from expanded chat", async () => {
  await click("Expand chat");
  await act(async () => fixture.listeners.get("open-settings")?.({}));
  expect(host.querySelector(".chat-expanded")).toBeNull();
  expect(host.querySelector(".settings-page h2")?.textContent).toBe("AI");
  expect(fixture.connect).not.toHaveBeenCalled();
  expect(fixture.api.StartTurn).not.toHaveBeenCalled();
});

test("repeating Settings preserves the current helper review", async () => {
  await click("Review helper");
  const selected = host.querySelector(".helper-target")!;
  expect(selected.textContent).toContain("test-cluster");
  await click("Expand chat");
  await act(async () => fixture.listeners.get("open-settings")?.({}));
  expect(host.querySelector(".chat-expanded")).toBeNull();
  expect(selected.isConnected).toBe(true);
  expect(selected.textContent).toContain("test-cluster");
  expect(fixture.connect).not.toHaveBeenCalled();
});

test("Back to release reveals the workspace and keeps the pending chat", async () => {
  await click("Routes");
  await click("Expand chat");
  await click("Back to release");
  expect(host.querySelector(".page-body")?.hasAttribute("inert")).toBe(false);
  expect(button("Back to release")).toBeUndefined();
  expect(button("Stop")).toBeTruthy();
  expect(fixture.api.StopChat).not.toHaveBeenCalled();
});

test("View clusters beside Settings and in Settings opens the one cluster page", async () => {
  expect(button("Settings").previousElementSibling?.textContent).toBe("View clusters");
  await click("Settings");
  const page = host.querySelector(".settings-page")!;
  expect(page.textContent).not.toMatch(/Cluster labels|Cluster assignments|Context to review|Review helper|test-cluster/);
  const shortcuts = Array.from(page.querySelectorAll("button")).filter((b) => b.textContent === "View clusters");
  expect(shortcuts).toHaveLength(1);
  await act(async () => shortcuts[0].click());
  expect(host.querySelector(".cluster-list")).toBeTruthy();
  expect(fixture.connect).not.toHaveBeenCalled();
});
