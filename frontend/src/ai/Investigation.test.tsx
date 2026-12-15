// @vitest-environment happy-dom
/*
Purpose: Verify reviewed investigations in the mounted conversation panel.
Used by: Frontend tests.
Responsibilities: Keep ordinary sends, selection, decisions and citations separate.
Important: Use synthetic identities and mocked bridge calls.
*/
import { act } from "react";
import { createRoot } from "react-dom/client";
import { test, expect, vi, beforeEach, afterEach } from "vitest";
import { InvestigationPanel } from "./InvestigationPanel";
import { general, useChat, type ChatController } from "./useChat";
import type { AIController } from "./useAISettings";
const api = vi.hoisted(() => ({
  OpenChat: vi.fn(),
  ViewChat: vi.fn(),
  ListChats: vi.fn(),
  PreviewChat: vi.fn(),
  SendChat: vi.fn(),
  ReviewInvestigation: vi.fn(),
  StartInvestigation: vi.fn(),
  DecideRead: vi.fn(),
  Evidence: vi.fn(),
}));
vi.mock("./api", () => ({ api }));
vi.mock("@wailsio/runtime", () => ({ Events: { On: vi.fn() } }));
const target = { general: false, cluster: { sourceID: "s", context: "A", snapshotID: "snap" } };
const connection = { id: "one", generation: 1 };
const scope = {
  connection,
  namespace: "shop",
  projectUID: "",
  selectionPlural: "",
  clusterWide: false,
  selection: { connection, namespace: "shop", kind: "Pod", name: "web", uid: "uid", apiVersion: "v1" },
};
const endpoint = { provider: "openai", baseURL: "https://api.openai.com", auth: "bearer" };
const settings = {
  discover: vi.fn(),
  view: { profiles: [{ id: "p", name: "Team", revision: "rev", endpoint }] },
} as unknown as AIController;
const view = {
  target,
  threadID: "a",
  groupID: "g",
  model: "m",
  version: 1,
  status: "ready",
  route: { profileID: "p", profileRevision: "rev", destination: endpoint.baseURL, origin: "inherit" },
  activeRequestID: "",
  turns: [],
};
let root: ReturnType<typeof createRoot>, chat: ChatController, host: HTMLDivElement;
function Harness({ generation = 1 }) {
  chat = useChat(settings, target, { target, kind: "Pod", screen: "Overview" }, { ...scope, connection: { id: "one", generation } });
  return <InvestigationPanel chat={chat} settings={settings} onClose={vi.fn()} onSettings={vi.fn()} />;
}
const click = async (label: string) =>
  act(async () => {
    Array.from(host.querySelectorAll("button"))
      .find((b) => b.textContent === label)!
      .click();
  });
beforeEach(async () => {
  vi.stubGlobal("IS_REACT_ACT_ENVIRONMENT", true);
  vi.resetAllMocks();
  host = document.createElement("div");
  document.body.append(host);
  root = createRoot(host);
  api.OpenChat.mockResolvedValue(view);
  api.ViewChat.mockResolvedValue(view);
  api.ListChats.mockResolvedValue([]);
  api.ReviewInvestigation.mockImplementation(async (q) => ({
    id: "review",
    scope: q.scope,
    endpoint,
    sharing: "Fields",
    payload: { body: "first", destination: "https://api.openai.com", model: "m" },
  }));
  api.PreviewChat.mockResolvedValue({ reviewID: "ordinary" });
  api.SendChat.mockResolvedValue(view);
  await act(async () => root.render(<Harness />));
  await act(async () => chat.open());
  await act(async () => chat.draft("why?"));
});
afterEach(async () => {
  await act(async () => root.unmount());
  host.remove();
  vi.unstubAllGlobals();
});
const enter = async () => {
  await act(async () => {
    host.querySelector("textarea")!.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true }));
  });
};
test("model settings are collapsed and preserve the draft without starting discovery", async () => {
  expect(host.textContent).not.toMatch(/Refresh|Manual IDs|api.openai.com/);
  expect(host.querySelector(".agent-scope")?.textContent).toContain("shop");
  const toggle = host.querySelector<HTMLButtonElement>('[aria-label="Chat settings"]')!;
  expect(toggle.getAttribute("aria-expanded")).toBe("false");
  await act(async () => toggle.click());
  expect(host.textContent).toContain("Team · inherit");
  expect(host.textContent).toContain("https://api.openai.com");
  expect(host.textContent).toContain("Refresh");
  await act(async () => toggle.click());
  expect(host.textContent).not.toContain("Refresh");
  expect(chat.current?.draft).toBe("why?");
  expect(settings.discover).not.toHaveBeenCalled();
  expect(api.SendChat).not.toHaveBeenCalled();
});
test("Enter on a Pod screen reviews a deployment question without sending or widening scope", async () => {
  await click("Remove selection");
  await act(async () => chat.draft("What deployments are failing?"));
  await enter();
  expect(api.ReviewInvestigation).toHaveBeenCalledWith(
    expect.objectContaining({
      question: "What deployments are failing?",
      scope: expect.objectContaining({ namespace: "shop", clusterWide: false, selection: null }),
    }),
  );
  expect(host.querySelector("dialog")?.textContent).toContain("Team");
  expect(api.SendChat).not.toHaveBeenCalled();
  expect(api.StartInvestigation).not.toHaveBeenCalled();
});
test("Enter never falls back to sending text on a stale cluster", async () => {
  await act(async () => root.render(<Harness generation={3} />));
  await enter();
  expect(api.SendChat).not.toHaveBeenCalled();
  expect(api.ReviewInvestigation).not.toHaveBeenCalled();
});
test("Text only sends ordinary chat", async () => {
  await click("Text only");
  expect(api.SendChat).toHaveBeenCalledOnce();
  expect(api.ReviewInvestigation).not.toHaveBeenCalled();
});
test("Enter keeps General text chat", async () => {
  api.OpenChat.mockResolvedValue({ ...view, threadID: "general", groupID: "gg", target: general });
  await act(async () => chat.open(general));
  await act(async () => chat.draft("explain deployments"));
  await act(async () => {
    host.querySelector("textarea")!.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true }));
  });
  expect(api.SendChat).toHaveBeenCalledOnce();
  expect(api.ReviewInvestigation).not.toHaveBeenCalled();
});
test("review makes no request and dismiss keeps draft", async () => {
  await click("Investigate");
  expect(api.StartInvestigation).not.toHaveBeenCalled();
  expect(host.textContent).toContain("Investigate once");
  await click("Cancel");
  expect(chat.current?.draft).toBe("why?");
});
test("selection removal keeps namespace", async () => {
  await click("Remove selection");
  await click("Investigate");
  expect(api.ReviewInvestigation.mock.calls[0][0].scope).toMatchObject({ selection: null, namespace: "shop", clusterWide: false });
});
test("changed connection closes a stale review", async () => {
  await click("Investigate");
  await act(async () => root.render(<Harness generation={2} />));
  expect(host.textContent).not.toContain("Investigate once");
});
test("one decision per call and late citation stays with its turn", async () => {
  const v = {
    ...view,
    version: 2,
    activeRequestID: "run",
    turns: [
      {
        requestID: "run",
        investigation: true,
        question: "why?",
        status: "streaming",
        answer: "[E1] [E9] `[E1]`",
        run: {
          scopeLabel: "Namespace shop · Pod web",
          activity: [],
          steps: 1,
          evidenceIDs: ["E1"],
          pending: { id: "permit", target: "Node" },
        },
      },
    ],
  };
  api.ViewChat.mockResolvedValue(v);
  api.StartInvestigation.mockResolvedValue(v);
  await click("Investigate");
  await click("Investigate once");
  await act(async () => root.render(<Harness generation={3} />));
  expect(host.textContent).toContain("Namespace shop · Pod web");
  await click("Decline");
  expect(api.DecideRead).toHaveBeenCalledWith("a", "run", "permit", false);
  expect(host.querySelectorAll(".chat-turn button")).toHaveLength(1);
  api.Evidence.mockResolvedValue({ id: "E1", body: "snapshot" });
  await click("[E1]");
  expect(api.Evidence).toHaveBeenCalledWith("a", "run", "E1");
});
test("multiline stays local and an explicit cluster scope is reviewed", async () => {
  await act(async () => {
    host.querySelector("textarea")!.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", shiftKey: true, bubbles: true }));
  });
  expect(api.SendChat).not.toHaveBeenCalled();
  await act(async () => chat.toggleWide());
  await click("Investigate");
  expect(api.ReviewInvestigation.mock.calls[0][0].scope).toMatchObject({ clusterWide: true, namespace: "" });
});
test("stale selection disables investigation", async () => {
  await act(async () => root.render(<Harness generation={3} />));
  expect(Array.from(host.querySelectorAll("button")).find((b) => b.textContent === "Investigate")?.disabled).toBe(true);
});
test("a pending request never inherits the prior turn's scope label", async () => {
  const pending = {
    ...view,
    version: 2,
    activeRequestID: "new",
    turns: [
      {
        requestID: "prior",
        investigation: true,
        question: "previous question",
        status: "complete",
        answer: "done",
        run: { scopeLabel: "Namespace previous", activity: [], steps: 1, evidenceIDs: [] },
      },
    ],
  };
  api.ViewChat.mockResolvedValue(pending);
  api.StartInvestigation.mockResolvedValue(pending);
  await click("Investigate");
  await click("Investigate once");
  expect(host.querySelector(".run-activity")?.textContent).toContain("Namespace previous");
  expect(host.querySelector(".chat-compose")?.textContent).not.toContain("Namespace previous");
});
