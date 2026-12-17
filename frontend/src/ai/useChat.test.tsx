// @vitest-environment happy-dom
/*
Purpose: Test controller generations.
Used by: KubeSift Ask AI regression tests.
Responsibilities: Check target continuity, retry and stale reviews.
Important: Keep credentials and conversation content out of diagnostics.
*/
import { act } from "react";
import { createRoot } from "react-dom/client";
import { test, expect, vi, beforeEach, afterEach } from "vitest";
import { useChat, general, type ChatController } from "./useChat";
import type { AIController } from "./useAISettings";
const api = vi.hoisted(() => ({
  OpenChat: vi.fn(),
  CheckChatTarget: vi.fn(async () => ({ code: "ready" })),
  CheckTurn: vi.fn(async () => ({ code: "ready" })),
  StartTurn: vi.fn(),
  ViewChat: vi.fn(),
  DeleteChat: vi.fn(),
  NewChat: vi.fn(),
  ListChats: vi.fn(),
  PrepareTurn: vi.fn(),
  on: vi.fn(),
}));
vi.mock("./api", () => ({ api }));
vi.mock("@wailsio/runtime", () => ({ Events: { On: api.on } }));
let root: ReturnType<typeof createRoot>, chat: ChatController;
const settings = { view: { profiles: [{ id: "p", endpoint: {} }] } } as unknown as AIController;
function Harness({ other = false }) {
  const target = other ? { general: false, cluster: { sourceID: "s", snapshotID: "snap", context: "B" } } : general;
  chat = useChat(settings, target, { target, screen: "Logs", kind: "Pod" });
  return null;
}
const view = {
  groupID: "general",
  threadID: "a",
  version: 1,
  target: general,
  model: "m",
  route: { profileID: "p", status: "configured" },
  turns: [],
  status: "ready",
  activeRequestID: "",
};
beforeEach(async () => {
  vi.resetAllMocks();
  root = createRoot(document.createElement("div"));
  api.OpenChat.mockResolvedValue(view);
  api.ListChats.mockResolvedValue([]);
  api.NewChat.mockResolvedValue({ ...view, threadID: "new" });
  api.ViewChat.mockResolvedValue(view);
  api.PrepareTurn.mockImplementation(async (q) => ({
    id: "rev",
    state: { code: "ready" },
    endpoint: {},
    payload: { body: q.question, model: q.model },
  }));
  api.StartTurn.mockResolvedValue({ state: { code: "ready" }, view: { ...view, version: 2, activeRequestID: "r" } });
  await act(async () => root.render(<Harness />));
});
afterEach(async () => {
  await act(async () => root.unmount());
});
test("late view cannot overwrite deletion", async () => {
  await act(async () => chat.open());
  let finish!: (v: unknown) => void;
  api.ViewChat.mockImplementationOnce(
    () =>
      new Promise((r) => {
        finish = r;
      }),
  );
  await act(async () => {
    api.on.mock.calls[0][1]({ data: { threadID: "a", version: 3, requestID: "r" } });
  });
  api.OpenChat.mockResolvedValue({ ...view, threadID: "new" });
  await act(async () => chat.remove("a"));
  await act(async () => chat.newChat());
  await act(async () => finish({ ...view, version: 3 }));
  expect(chat.current?.view.threadID).toBe("new");
});
test("changed preview requires review", async () => {
  await act(async () => chat.open());
  act(() => chat.draft("first"));
  await act(async () => chat.submit("preview"));
  act(() => chat.draft("edited"));
  await act(async () => chat.submit("send"));
  expect(api.StartTurn).not.toHaveBeenCalled();
  expect(chat.review?.review.payload.body).toBe("edited");
  await act(async () => chat.confirm(false));
  expect(api.StartTurn).toHaveBeenCalledOnce();
});
test("retry uses original model", async () => {
  api.OpenChat.mockResolvedValue({ ...view, turns: [{ requestID: "old", status: "failed", model: "original", question: "question" }] });
  await act(async () => chat.open());
  act(() => chat.model("different"));
  await act(async () => chat.submit("retry"));
  expect(api.StartTurn.mock.calls[0][0]).toMatchObject({ model: "original", retryID: "old" });
});
test("navigation and hidden events preserve target and draft", async () => {
  await act(async () => chat.open());
  act(() => chat.draft("question"));
  await act(async () => root.render(<Harness other />));
  api.ViewChat.mockResolvedValue({ ...view, version: 2, problem: "Unsupported model" });
  await act(async () => {
    api.on.mock.calls[0][1]({ data: { threadID: "a", version: 2 } });
  });
  expect(chat.current?.view.problem).toContain("Unsupported");
  await act(async () => chat.submit("preview"));
  expect(api.PrepareTurn.mock.calls[0][0].hints.screen).toBe("");
  expect(chat.current?.draft).toBe("question");
  expect(api.StartTurn).not.toHaveBeenCalled();
});
test("oversized paste keeps the previous draft and explains the limit", async () => {
  await act(async () => chat.open());
  act(() => chat.draft("saved"));
  act(() => chat.draft("π".repeat(32769)));
  expect(chat.current?.draft === "saved").toBe(true);
  expect(chat.current?.error).toContain("64 KiB");
});
test("review while switching target never dispatches in the background", async () => {
  await act(async () => chat.open());
  act(() => chat.draft("question"));
  let finish!: (v: unknown) => void;
  api.PrepareTurn.mockImplementationOnce(
    () =>
      new Promise((r) => {
        finish = r;
      }),
  );
  await act(async () => {
    void chat.submit("send");
  });
  api.OpenChat.mockResolvedValue({ ...view, threadID: "b" });
  await act(async () => chat.open({ general: false, cluster: { sourceID: "b", context: "dev", snapshotID: "s" } }));
  await act(async () => finish({ body: "question", model: "m", reviewID: "rev", omitted: 0 }));
  expect(api.StartTurn).not.toHaveBeenCalled();
});

test("reopening during deletion does not leave a missing selection", async () => {
  await act(async () => chat.open());
  let finish!: () => void;
  api.DeleteChat.mockImplementationOnce(
    () =>
      new Promise<void>((resolve) => {
        finish = resolve;
      }),
  );
  await act(async () => {
    void chat.remove("a");
  });
  await act(async () => chat.open());
  api.OpenChat.mockResolvedValue({ ...view, threadID: "fresh" });
  await act(async () => finish());
  expect(chat.current).toBeUndefined();
  await act(async () => chat.open());
  expect(chat.current).toBeUndefined();
});
test("an obsolete open cannot recreate a cleared thread", async () => {
  let finish!: (v: unknown) => void;
  api.OpenChat.mockImplementationOnce(
    () =>
      new Promise((resolve) => {
        finish = resolve;
      }),
  );
  await act(async () => {
    void chat.open();
  });
  await act(async () => chat.open(general));
  api.OpenChat.mockResolvedValue({ ...view, threadID: "fresh" });
  await act(async () => chat.remove("a"));
  api.NewChat.mockResolvedValue({ ...view, threadID: "fresh" });
  await act(async () => chat.newChat());
  await act(async () => finish(view));
  expect(chat.sessions.map((s) => s.view.threadID)).toEqual(["fresh"]);
});
test("clearing at capacity frees a slot for another target", async () => {
  await act(async () => chat.open());
  const other = { general: false, cluster: { sourceID: "s", snapshotID: "snapshot", context: "B" } };
  api.CheckChatTarget.mockResolvedValueOnce({ code: "capacity", message: "Chat capacity reached." } as { code: string });
  await act(async () => chat.open(other));
  expect(chat.error).toContain("capacity");
  await act(async () => chat.open(general));
  await act(async () => chat.remove("a"));
  expect(chat.sessions).toHaveLength(0);
  expect(chat.current).toBeUndefined();
  api.OpenChat.mockResolvedValue({ ...view, target: other, threadID: "b" });
  await act(async () => chat.open(other));
  expect(chat.current?.view.threadID).toBe("b");
});

test.each([
  ["a", true],
  ["new", true],
  ["new", false],
] as const)("deleting A while selecting %s, deletion first %s", async (id, first) => {
  await act(async () => chat.open());
  await act(async () => chat.newChat());
  act(() => {
    chat.draft("sibling");
    chat.model("other");
  });
  await act(async () => chat.select("a"));
  let deleted!: () => void, selected!: (value: unknown) => void;
  api.DeleteChat.mockReturnValueOnce(
    new Promise<void>((resolve) => {
      deleted = resolve;
    }),
  );
  api.ViewChat.mockReturnValueOnce(
    new Promise((resolve) => {
      selected = resolve;
    }),
  );
  await act(async () => {
    void chat.remove("a");
    void chat.select(id);
  });
  if (first) await act(async () => deleted());
  await act(async () => selected({ ...view, threadID: id }));
  if (!first) await act(async () => deleted());
  expect(chat.sessions.map((s) => s.view.threadID)).toEqual(["new"]);
  if (id === "a") expect(chat.current).toBeUndefined();
  else {
    expect(chat.current?.draft).toBe("sibling");
    expect(chat.current?.model).toBe("other");
  }
});

test("delayed history reads show progress and coalesce streaming updates", async () => {
  await act(async () => chat.open());
  api.ListChats.mockClear();
  const reads: ((value: unknown) => void)[] = [];
  api.ListChats.mockImplementation(() => new Promise((resolve) => reads.push(resolve)));
  await act(async () => {
    void chat.search("match");
  });
  for (let version = 2; version <= 7; version++) {
    api.ViewChat.mockResolvedValue({ ...view, version });
    await act(async () => fixtureEvent(version));
  }
  function fixtureEvent(version: number) {
    api.on.mock.calls[0][1]({ data: { threadID: "a", version } });
  }
  expect(api.ListChats).toHaveBeenCalledTimes(1);
  await act(async () => reads[0]([{ threadID: "a", title: "match", status: "streaming" }]));
  expect(chat.threads[0]?.status).toBe("streaming");
  expect(api.ListChats).toHaveBeenCalledTimes(2);
  await act(async () => reads[1]([{ threadID: "a", title: "match", status: "ready" }]));
  expect(chat.threads[0]?.status).toBe("ready");
  expect(api.ListChats).toHaveBeenCalledTimes(2);
});

test("late readiness cannot enable another chat", async () => {
  vi.useFakeTimers();
  try {
    let finish!: (v: { code: string }) => void;
    api.CheckTurn.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          finish = resolve;
        }),
    );
    await act(async () => chat.open());
    await act(async () => vi.advanceTimersByTimeAsync(120).then(() => {}));
    await act(async () => chat.newChat());
    await act(async () => {
      finish({ code: "ready" });
    });
    expect(chat.current?.view.threadID).toBe("new");
    expect(chat.state).toBeUndefined();
  } finally {
    vi.useRealTimers();
  }
});

test("retrying New chat after restoring access starts a separate thread", async () => {
  await act(async () => chat.open());
  api.CheckChatTarget.mockResolvedValueOnce({ code: "disabled", message: "Disabled" } as { code: string });
  await act(async () => chat.newChat());
  expect(chat.setup?.code).toBe("disabled");
  await act(async () => chat.retryOpen());
  expect(chat.current?.view.threadID).toBe("new");
});
