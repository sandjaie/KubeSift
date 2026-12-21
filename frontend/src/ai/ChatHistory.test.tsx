// @vitest-environment happy-dom
/*
Purpose: Verify independent session chat controls.
Used by: Mounted panel tests.
Responsibilities: Exercise switching, delayed results and confirmed removal.
Important: Synthetic views only.
*/
import { act } from "react";
import { createRoot } from "react-dom/client";
import { test, expect, vi, beforeEach, afterEach } from "vitest";
import { InvestigationPanel } from "./InvestigationPanel";
import { useChat, general, type ChatController } from "./useChat";
import type { AIController } from "./useAISettings";
const api = vi.hoisted(() => ({
  OpenChat: vi.fn(),
  ViewChat: vi.fn(),
  NewChat: vi.fn(),
  ListChats: vi.fn(),
  RenameChat: vi.fn(),
  DeleteChat: vi.fn(),
  CheckChatTarget: vi.fn(async () => ({ code: "ready", message: "" })),
  CheckTurn: vi.fn(async () => ({ code: "ready" })),
  StartTurn: vi.fn(),
  on: vi.fn(),
  discover: vi.fn(),
  cancel: vi.fn(),
}));
vi.mock("./api", () => ({ api }));
vi.mock("@wailsio/runtime", () => ({ Events: { On: api.on } }));
const settings = {
  view: { profiles: [{ name: "Fixture", id: "p", revision: "r", endpoint: { provider: "claude", baseURL: "https://api.anthropic.com" } }] },
  discover: api.discover,
  cancel: api.cancel,
} as unknown as AIController;
const a = {
  threadID: "a",
  groupID: "group",
  target: general,
  model: "m",
  route: { profileID: "p", profileRevision: "r" },
  status: "ready",
  version: 1,
  turns: [],
  activeRequestID: "",
};
const b = { ...a, threadID: "b" };
let chat: ChatController, host: HTMLDivElement, root: ReturnType<typeof createRoot>;
function Harness() {
  chat = useChat(settings, general, { target: general, kind: "", screen: "" });
  return <InvestigationPanel chat={chat} settings={settings} onClose={vi.fn()} onSettings={vi.fn()} />;
}
function click(label: string) {
  const btn = Array.from(host.querySelectorAll("button")).find((b) => b.getAttribute("aria-label") === label || b.textContent === label);
  if (!btn) throw Error("missing " + label);
  return act(async () => btn.click());
}
beforeEach(async () => {
  vi.resetAllMocks();
  host = document.createElement("div");
  document.body.append(host);
  root = createRoot(host);
  api.OpenChat.mockResolvedValue(a);
  api.NewChat.mockResolvedValue(b);
  api.ViewChat.mockImplementation(async (id) => (id === "a" ? a : b));
  api.ListChats.mockResolvedValue([
    { threadID: "a", title: "Chat 1" },
    { threadID: "b", title: "Chat 2" },
  ]);
  api.cancel.mockResolvedValue(undefined);
  await act(async () => root.render(<Harness />));
  await act(async () => chat.open());
});
afterEach(async () => {
  await act(async () => root.unmount());
  host.remove();
});
test("restores draft and model by thread", async () => {
  act(() => {
    chat.draft("A draft");
    chat.model("first");
  });
  await click("New chat");
  expect(chat.current?.draft).toBe("");
  act(() => {
    chat.draft("B draft");
    chat.model("second");
  });
  await act(async () => chat.select("a"));
  expect(host.querySelector("textarea")!.value).toBe("A draft");
  expect(chat.current?.model).toBe("first");
  await act(async () => chat.select("b"));
  expect(host.querySelector("textarea")!.value).toBe("B draft");
  expect(chat.current?.model).toBe("second");
  expect(api.StartTurn).not.toHaveBeenCalled();
});
test("deletes during streaming", async () => {
  api.ViewChat.mockResolvedValue({ ...a, activeRequestID: "stream", version: 2 });
  await act(async () => chat.open());
  expect(host.textContent).toContain("This session only");
  await click("Delete Chat 1");
  await click("Cancel");
  expect(api.DeleteChat).not.toHaveBeenCalled();
  await click("Delete Chat 1");
  await click("Delete chat");
  expect(api.DeleteChat).toHaveBeenCalledWith("a");
  expect(chat.current).toBeUndefined();
  expect(chat.threads).toHaveLength(0);
  expect(host.textContent).toContain("New chat");
  expect(api.StartTurn).not.toHaveBeenCalled();
});
test("ignores late search and picker results", async () => {
  let catalog!: (v: unknown) => void, list!: (v: unknown) => void, view!: (v: unknown) => void;
  api.discover.mockImplementationOnce(
    () =>
      new Promise((resolve) => {
        catalog = resolve;
      }),
  );
  await click("Chat settings");
  expect(api.discover).not.toHaveBeenCalled();
  await click("Refresh");
  api.ListChats.mockImplementationOnce(
    () =>
      new Promise((resolve) => {
        list = resolve;
      }),
  );
  api.ViewChat.mockImplementationOnce(
    () =>
      new Promise((resolve) => {
        view = resolve;
      }),
  );
  await act(async () => {
    void chat.search("old");
    api.on.mock.calls[0][1]({ data: { threadID: "a", version: 3 } });
  });
  await click("New chat");
  act(() => chat.draft("B draft"));
  api.ListChats.mockResolvedValue([{ threadID: "b", title: "Chat 2" }]);
  await act(async () => chat.remove("a"));
  await act(async () => {
    list([{ threadID: "a", title: "obsolete" }]);
    catalog({ models: [{ id: "obsolete", name: "obsolete" }] });
    view({ ...a, version: 3, turns: [{ answer: "deleted reply" }] });
    api.on.mock.calls[0][1]({ data: { threadID: "a", version: 4 } });
  });
  expect(api.cancel).toHaveBeenCalled();
  expect(chat.current?.draft).toBe("B draft");
  expect(host.textContent).not.toMatch(/obsolete|deleted reply/);
  expect(chat.sessions).toHaveLength(1);
});
test("separates thread status from its local title", async () => {
  api.ListChats.mockResolvedValue([
    { threadID: "a", title: "First", status: "blocked" },
    { threadID: "b", title: "Second", status: "streaming" },
  ]);
  await act(async () => chat.search(""));
  expect(host.textContent).toContain("First · Read only");
  expect(host.textContent).toContain("Second · Responding…");
  await click("First");
  expect(api.ViewChat).toHaveBeenCalledWith("a");
});
test("rejects oversized title edits before the bridge and accepts 80 Unicode characters", async () => {
  await click("Rename Chat 1");
  const input = host.querySelector<HTMLInputElement>('[aria-label="Chat title"]')!;
  const type = (value: string) =>
    act(() => {
      Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")!.set!.call(input, value);
      input.dispatchEvent(new Event("input", { bubbles: true }));
    });
  type(" ".repeat(50000) + "name");
  expect(input.value).toBe("Chat 1");
  expect(host.textContent).toContain("80 characters");
  await click("Save");
  expect(api.RenameChat).not.toHaveBeenCalled();
  type("π".repeat(81));
  expect(input.value).toBe("Chat 1");
  type("😀".repeat(80));
  await click("Save");
  expect(api.RenameChat).toHaveBeenCalledWith("a", "😀".repeat(80));
  expect(host.querySelector('[aria-label="Chat title"]')).toBeNull();
});

test("removing the selected thread clears its draft before pending history returns", async () => {
  await click("New chat");
  act(() => chat.draft("remove me"));
  let list!: (value: unknown) => void;
  api.ListChats.mockReturnValueOnce(
    new Promise((resolve) => {
      list = resolve;
    }),
  );
  await act(async () => {
    void chat.search("");
  });
  await act(async () => chat.remove("b"));
  expect(host.querySelector("textarea")).toBeNull();
  expect(host.textContent).not.toContain("Chat 2");
  expect(host.textContent).toContain("Chat 1");
  api.ListChats.mockResolvedValue([{ threadID: "a", title: "Chat 1", status: "ready" }]);
  await act(async () => list([{ threadID: "b", title: "Chat 2", status: "ready" }]));
  expect(host.textContent).not.toContain("Chat 2");
});

test("new chat completes while a follow-up history read is pending", async () => {
  const reads: ((value: unknown) => void)[] = [];
  api.ListChats.mockImplementation(() => new Promise((resolve) => reads.push(resolve)));
  await act(async () => {
    void chat.newChat();
  });
  await act(async () => {
    void chat.search("");
    reads[0]([]);
  });
  expect(reads).toHaveLength(2);
  expect(chat.creating).toBe(false);
  expect(host.querySelector("textarea")).toBeTruthy();
  await act(async () => reads[1]([]));
});

test("history finds another target without rebinding a draft or sending", async () => {
  const remote = {
    ...b,
    groupID: "other",
    target: { general: false, cluster: { context: "kind-fixture", sourceID: "fixture", snapshotID: "s" } },
  };
  api.ListChats.mockImplementation(async (id: string) => [
    { threadID: id, title: id === "b" ? "Investigation" : "General discussion", status: "ready" },
  ]);
  api.OpenChat.mockResolvedValue(remote);
  api.ViewChat.mockImplementation(async (id: string) => (id === "b" ? remote : a));
  act(() => chat.draft("personal draft"));
  await act(async () => chat.open(remote.target));
  expect(host.querySelector(".chat-list")?.textContent).toContain("kind-fixture");
  await click("General discussion");
  expect(chat.current?.view.target.general).toBe(true);
  expect(chat.current?.draft).toBe("personal draft");
  await click("Investigation");
  expect(chat.current?.view.target.cluster.context).toBe("kind-fixture");
  expect(chat.current?.draft).toBe("");
  expect(api.StartTurn).not.toHaveBeenCalled();
  await act(async () => chat.remove("a"));
  expect(chat.current?.view.threadID).toBe("b");
  expect(chat.threads.map((t) => t.threadID)).toEqual(["b"]);
});
test("keeps ordinary send and the compact scope separate from optional review", () => {
  act(() => chat.draft("check"));
  expect(host.querySelector(".chat-input")?.textContent).not.toContain("Preview");
  expect(host.querySelector(".chat-input")?.textContent).toContain("Send");
});

test("history stays available when a different target needs setup", async () => {
  act(() => chat.draft("original"));
  api.CheckChatTarget.mockResolvedValueOnce({ code: "disabled", message: "Configure first" });
  await act(async () => chat.open({ general: false, cluster: { context: "unavailable", sourceID: "fixture", snapshotID: "s" } }));
  expect(chat.setup?.code).toBe("disabled");
  expect(host.querySelector(".chat-list")?.textContent).toContain("Chat 1");
  await click("Chat 1");
  expect(chat.current?.draft).toBe("original");
  expect(chat.setup).toBeFalsy();
});
