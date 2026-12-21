// @vitest-environment happy-dom
/*
Purpose: Verify scoped investigations in the mounted conversation panel.
Used by: Frontend tests.
Responsibilities: Keep ordinary sends, selection, decisions and citations separate.
Important: Use synthetic identities and mocked bridge calls.
*/
import { act } from "react";
import { createRoot } from "react-dom/client";
import { test, expect, vi, beforeEach, afterEach } from "vitest";
import { readFileSync } from "node:fs";
import { InvestigationPanel } from "./InvestigationPanel";
import { general, useChat, type ChatController } from "./useChat";
import type { AIController } from "./useAISettings";
const api = vi.hoisted(() => ({
  OpenChat: vi.fn(),
  ViewChat: vi.fn(),
  ListChats: vi.fn(),
  RenameChat: vi.fn(),
  NewChat: vi.fn(),
  CheckChatTarget: vi.fn(async () => ({ code: "ready" })),
  CheckTurn: vi.fn(async () => ({ code: "ready" })),
  StartTurn: vi.fn(),
  PrepareTurn: vi.fn(),

  DecideRead: vi.fn(),
  Evidence: vi.fn(),
  SentStep: vi.fn(),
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
  route: {
    status: "configured",
    provider: "openai",
    profileID: "p",
    profileRevision: "rev",
    destination: endpoint.baseURL,
    origin: "inherit",
  },
  activeRequestID: "",
  turns: [],
};
let root: ReturnType<typeof createRoot>, chat: ChatController, host: HTMLDivElement;
function Harness({ generation = 1, workspace = target, namespace = "shop", projectUnavailable = false }) {
  chat = useChat(
    settings,
    workspace,
    { target: workspace, kind: "Pod", screen: "Overview" },
    projectUnavailable
      ? undefined
      : { ...scope, namespace, selection: namespace === "shop" ? scope.selection : null, connection: { id: "one", generation } },
    "",
    "",
    projectUnavailable,
  );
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
  api.PrepareTurn.mockImplementation(async (q) => ({
    id: "review",
    state: { code: "ready" },
    needsGateway: endpoint.baseURL.includes("gateway") && !api.StartTurn.mock.calls.length,
    scope: q.scope,
    endpoint,
    sharing: "Fields",
    payload: { body: "first", destination: "https://api.openai.com", model: "m" },
  }));
  api.StartTurn.mockResolvedValue({ state: { code: "ready" }, view: view });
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
test("question input opts out of automatic edits and suggestions", () => {
  const field = host.querySelector<HTMLTextAreaElement>('textarea[aria-label="Question"]')!;
  expect(field.getAttribute("autocorrect")).toBe("off");
  expect(field.getAttribute("autocapitalize")).toBe("none");
  expect(field.getAttribute("autocomplete")).toBe("off");
  expect(field.getAttribute("spellcheck")).toBe("false");
});
test("question focus leaves the border unchanged without a ring", () => {
  const sheet = document.createElement("style");
  sheet.textContent = readFileSync("src/styles.css", "utf8");
  document.head.append(sheet);
  try {
    const field = host.querySelector<HTMLTextAreaElement>('textarea[aria-label="Question"]')!;
    const idle = field.cloneNode() as HTMLTextAreaElement;
    field.after(idle);
    field.focus();
    expect(document.activeElement).toBe(field);
    const focused = getComputedStyle(field);
    expect(focused.outlineStyle).toBe("none");
    expect(focused.border).toBe(getComputedStyle(idle).border);
    idle.remove();
  } finally {
    sheet.remove();
  }
});
test("model settings are collapsed and preserve the draft without starting discovery", async () => {
  expect(host.textContent).not.toMatch(/Refresh|Manual IDs|api.openai.com/);
  expect(host.querySelector(".agent-scope")?.textContent).toContain("shop");
  const toggle = host.querySelector<HTMLButtonElement>('[aria-label="Chat settings"]')!;
  expect(toggle.getAttribute("aria-expanded")).toBe("false");
  await act(async () => toggle.click());
  expect(host.textContent).toContain("Team · inherit");
  expect(host.textContent).toContain("https://api.openai.com");
  expect(host.textContent).toContain("Refresh");
  expect(host.querySelector('dialog[aria-label="Chat settings"] [aria-label="Model"]')).toBeTruthy();
  await click("Done");
  expect(host.querySelector("dialog")).toBeNull();
  expect(host.textContent).not.toContain("Refresh");
  expect(chat.current?.draft).toBe("why?");
  expect(settings.discover).not.toHaveBeenCalled();
  expect(api.StartTurn).not.toHaveBeenCalled();
});
test("a rejected model edit stays visible in settings and cannot send the previous model", async () => {
  await act(async () => host.querySelector<HTMLButtonElement>('[aria-label="Chat settings"]')!.click());
  const model = host.querySelector<HTMLInputElement>('dialog [aria-label="Model"]')!;
  const send = Array.from(host.querySelectorAll<HTMLButtonElement>(".chat-input button")).find((b) => b.textContent === "Send")!;
  act(() => {
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")!.set!.call(model, "x".repeat(513));
    model.dispatchEvent(new Event("input", { bubbles: true }));
  });
  expect(model.value).toBe("m");
  expect(host.querySelector('dialog [role="alert"]')?.textContent).toContain("shorter model ID");
  expect(send.disabled).toBe(true);
  act(() => chat.model("short"));
  expect(host.querySelector('dialog [role="alert"]')).toBeNull();
  expect(send.disabled).toBe(false);
  expect(api.PrepareTurn).not.toHaveBeenCalled();
});
test("Enter and Send share one start", async () => {
  await click("Remove selection");
  await act(async () => chat.draft("What deployments are failing?"));
  await enter();
  expect(api.PrepareTurn).toHaveBeenCalledWith(
    expect.objectContaining({
      question: "What deployments are failing?",
      scope: expect.objectContaining({ namespace: "shop", clusterWide: false, selection: null }),
    }),
  );
  expect(host.querySelector("dialog")).toBeNull();
  expect(host.querySelector(".chat-compose")?.textContent).toContain("Shares evidence with Team");
  expect(api.StartTurn).toHaveBeenCalledExactlyOnceWith(api.PrepareTurn.mock.calls[0][0], "review", false);
});
test("Enter never falls back to sending text on a stale cluster", async () => {
  await act(async () => root.render(<Harness generation={3} />));
  await enter();
  expect(api.StartTurn).not.toHaveBeenCalled();
  expect(api.PrepareTurn).not.toHaveBeenCalled();
});
test("Reads off sends ordinary chat", async () => {
  await act(async () => chat.toggleReads());
  await click("Send");
  expect(api.StartTurn).toHaveBeenCalledOnce();
  expect(api.PrepareTurn.mock.calls[0][0]).toMatchObject({ allowReads: false, scope: null });
});
test("Enter keeps General text chat", async () => {
  api.OpenChat.mockResolvedValue({ ...view, threadID: "general", groupID: "gg", target: general });
  await act(async () => chat.open(general));
  await act(async () => chat.draft("explain deployments"));
  await act(async () => {
    host.querySelector("textarea")!.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true }));
  });
  expect(api.StartTurn).toHaveBeenCalledOnce();
  expect(api.PrepareTurn.mock.calls[0][0]).toMatchObject({ allowReads: false, scope: null });
});
const reviewAgain = async () => act(async () => chat.submit("review"));
test("rechecking an expired review makes no request and dismiss keeps draft", async () => {
  await reviewAgain();
  expect(api.StartTurn).not.toHaveBeenCalled();
  expect(host.querySelectorAll("dialog")).toHaveLength(1);
  expect(host.querySelector('[aria-label="Model"]')).toBeNull();
  expect(host.textContent).toContain("Confirm and send");
  await click("Cancel");
  expect(chat.current?.draft).toBe("why?");
});
test("selection removal keeps namespace", async () => {
  await click("Remove selection");
  await click("Send");
  expect(api.PrepareTurn.mock.calls[0][0].scope).toMatchObject({ selection: null, namespace: "shop", clusterWide: false });
});
test("changed connection closes a stale review", async () => {
  await reviewAgain();
  await act(async () => root.render(<Harness generation={2} />));
  expect(host.textContent).not.toContain("Confirm and send");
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
  api.StartTurn.mockResolvedValue({ state: { code: "ready" }, view: v });
  await click("Send");
  expect(host.querySelector("dialog")).toBeNull();
  await act(async () => root.render(<Harness generation={3} />));
  expect(host.textContent).toContain("Namespace shop · Pod web");
  expect(host.querySelector(".chat-notice")?.textContent).toContain("Shares evidence with Team");
  expect(host.querySelector(".run-activity details")?.textContent).not.toContain("Allow once");
  expect(host.querySelector(".run-activity .ai-confirm")?.textContent).toContain("Allow once");
  await click("Decline");
  expect(api.DecideRead).toHaveBeenCalledWith("a", "run", "permit", false);
  expect(host.querySelectorAll(".chat-turn button")).toHaveLength(1);
  api.Evidence.mockResolvedValue({ id: "E1", body: "snapshot" });
  await click("[E1]");
  expect(api.Evidence).toHaveBeenCalledWith("a", "run", "E1");
});
test("multiline stays local and an explicit cluster scope is honored", async () => {
  await act(async () => {
    host.querySelector("textarea")!.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", shiftKey: true, bubbles: true }));
  });
  expect(api.StartTurn).not.toHaveBeenCalled();
  await act(async () => chat.toggleWide());
  const scopeRow = host.querySelector(".chat-input .agent-scope");
  expect(scopeRow?.textContent?.match(/Entire cluster/g)).toHaveLength(1);
  expect(scopeRow?.textContent).toContain("Pod web");
  await click("Send");
  expect(api.PrepareTurn.mock.calls[0][0].scope).toMatchObject({ clusterWide: true, namespace: "" });
});
test("stale selection disables investigation", async () => {
  await act(async () => root.render(<Harness generation={3} />));
  expect(Array.from(host.querySelectorAll("button")).find((b) => b.textContent === "Send")?.disabled).toBe(true);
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
  api.StartTurn.mockResolvedValue({ state: { code: "ready" }, view: pending });
  await click("Send");
  expect(host.querySelector("dialog")).toBeNull();
  expect(host.querySelector(".run-activity")?.textContent).toContain("Namespace previous");
  expect(host.querySelector(".chat-compose")?.textContent).not.toContain("Namespace previous");
});

test("repeated questions on a pinned profile start once each without prompting", async () => {
  api.ViewChat.mockResolvedValue({ ...view, route: { ...view.route, origin: "profile" }, version: 2 });
  await act(async () => chat.open());
  await click("Send");
  await act(async () => chat.draft("How many deployments?"));
  await enter();
  expect(api.StartTurn).toHaveBeenCalledTimes(2);
  expect(api.StartTurn.mock.calls[1][0].question).toBe("How many deployments?");
  expect(host.querySelector("dialog")).toBeNull();
});
test("scope change during preparation prevents dispatch and retains the draft", async () => {
  let release!: () => void;
  api.PrepareTurn.mockImplementationOnce(async (q) => {
    await new Promise<void>((resolve) => {
      release = resolve;
    });
    return { id: "late", scope: q.scope, endpoint, payload: { model: q.model } };
  });
  await enter();
  await act(async () => root.render(<Harness generation={2} />));
  await act(async () => release());
  expect(api.StartTurn).not.toHaveBeenCalled();
  expect(chat.current?.draft).toBe("why?");
});
test("a disabled binding cannot dispatch", async () => {
  api.ViewChat.mockResolvedValue({ ...view, version: 2, status: "blocked", route: { ...view.route, status: "disabled" } });
  await act(async () => chat.open());
  await enter();
  await click("Send");
  expect(api.PrepareTurn).not.toHaveBeenCalled();
  expect(api.StartTurn).not.toHaveBeenCalled();
});
test("a rejected check stays local and never falls back to plain text", async () => {
  api.PrepareTurn.mockResolvedValueOnce({ state: { code: "disabled", message: "AI is disabled", actions: ["manage"] } });
  await enter();
  expect(api.StartTurn).not.toHaveBeenCalled();
  expect(chat.current?.draft).toBe("why?");
  expect(host.textContent).toContain("AI is disabled");
});
test("custom gateway confirmation is separate and remembered for this chat", async () => {
  const original = endpoint.baseURL;
  try {
    endpoint.baseURL = "https://gateway.example";
    const pinned = { ...view, version: 2, route: { ...view.route, destination: endpoint.baseURL } };
    api.ViewChat.mockResolvedValue(pinned);
    api.StartTurn.mockResolvedValue({ state: { code: "ready" }, view: pinned });
    await act(async () => chat.open());
    await enter();
    expect(api.StartTurn).not.toHaveBeenCalled();
    expect(host.textContent).toContain("Confirm this gateway");
    await act(async () => host.querySelector<HTMLInputElement>('dialog input[type="checkbox"]')!.click());
    await click("Confirm and send");
    await act(async () => chat.draft("Another question"));
    await enter();
    expect(api.StartTurn).toHaveBeenCalledTimes(2);
    expect(api.StartTurn.mock.calls[0][2]).toBe(true);
    expect(api.StartTurn.mock.calls[1][2]).toBe(false);
    expect(host.querySelector("dialog")).toBeNull();
  } finally {
    endpoint.baseURL = original;
  }
});

test("an unexpected destination from preparation cannot start a request", async () => {
  api.PrepareTurn.mockResolvedValueOnce({
    id: "wrong",
    state: { code: "ready" },
    endpoint: { ...endpoint, baseURL: "https://other.example" },
    payload: { model: "m" },
  });
  await enter();
  expect(api.StartTurn).not.toHaveBeenCalled();
  expect(host.textContent).toContain("Chat route changed");
  expect(chat.current?.draft).toBe("why?");
});
test("retry investigates the failed question and preserves an unrelated draft", async () => {
  const failed = {
    ...view,
    version: 2,
    turns: [
      {
        requestID: "old",
        status: "failed",
        retryable: true,
        investigation: true,
        question: "previous question",
        answer: "",
        run: { depth: "standard" },
      },
    ],
  };
  api.ViewChat.mockResolvedValue(failed);
  await act(async () => chat.open());
  await click("Retry · Standard");
  expect(api.StartTurn).toHaveBeenCalledExactlyOnceWith(
    expect.objectContaining({ question: "previous question", depth: "standard" }),
    "review",
    false,
  );
  expect(host.querySelector("dialog")).toBeNull();
  expect(chat.current?.draft).toBe("why?");
});
const choose = async (label: string, value: string) =>
  act(async () => {
    const el = host.querySelector<HTMLSelectElement>('[aria-label="' + label + '"]')!;
    el.value = value;
    el.dispatchEvent(new Event("change", { bubbles: true }));
  });
test("the composer identifies the next depth separately from the submitted turn", async () => {
  const next = () => host.querySelector<HTMLButtonElement>(".next-depth")!;
  expect(next().textContent).toContain("Next · Quick");
  await act(async () => next().click());
  await choose("Investigation depth", "standard");
  await click("Done");
  expect(next().textContent).toContain("Next · Standard");
  await enter();
  expect(api.StartTurn.mock.calls[0][0].depth).toBe("standard");
  expect(chat.depth).toBe("quick");
});
test("depth and optional context are reviewed once and changing either invalidates the review", async () => {
  await reviewAgain();
  expect(chat.review?.request).toMatchObject({ depth: "quick", context: { view: "Overview" } });
  expect(host.textContent).toContain("Tools unknown");
  act(() => chat.setDepth("standard"));
  expect(chat.review).toBeUndefined();
  await act(async () => host.querySelector<HTMLButtonElement>('[aria-label="Chat settings"]')!.click());
  await choose("Investigation depth", "deep");
  expect(host.textContent).toContain("61 billable requests");
  await choose("Time window", "6h");
  await click("Done");
  await reviewAgain();
  expect(chat.review?.request).toMatchObject({ depth: "deep", context: { window: "6h" } });
  await click("Remove selection");
  expect(chat.review).toBeUndefined();
  await enter();
  expect(api.StartTurn).toHaveBeenCalledWith(
    expect.objectContaining({ depth: "deep", context: { view: "", platform: "", container: "", window: "" } }),
    "review",
    false,
  );
});
test("tools rejected keeps reads off available and never switches models", async () => {
  api.ViewChat.mockResolvedValue({ ...view, version: 2, capabilities: { tools: "unsupported", streaming: "supported" } });
  await act(async () => chat.open());
  await enter();
  expect(api.PrepareTurn).not.toHaveBeenCalled();
  expect(host.textContent).toContain("does not support tools");
  await act(async () => chat.toggleReads());
  await click("Send");
  expect(api.StartTurn).toHaveBeenCalledWith(expect.objectContaining({ model: "m", allowReads: false }), "review", false);
});
test("a hard limit shows one reason without a redundant retry, with diagnostics folded", async () => {
  const reason = "Investigation call limit reached. Coverage is incomplete.";
  const result = {
    ...view,
    version: 2,
    turns: [
      {
        requestID: "r",
        question: "why",
        answer: "",
        status: "failed",
        investigation: true,
        run: {
          scopeLabel: "Entire cluster",
          activity: ["discover · E5"],
          depth: "standard",
          remainingCalls: 0,
          remainingSubmissions: 1,
          partial: true,
          steps: 25,
          stopReason: reason,
        },
      },
    ],
  };
  api.StartTurn.mockResolvedValue({ state: { code: "ready" }, view: { ...view, activeRequestID: "r" } });
  api.ViewChat.mockResolvedValue({ ...result, problem: reason });
  await enter();
  const history = host.querySelector(".chat-history")!;
  expect(host.textContent?.split(reason)).toHaveLength(2);
  expect(history.querySelector('[role="alert"]')?.textContent).toContain(reason);
  expect(history.textContent).not.toContain("Incomplete · failed");
  const details = history.querySelector("details")!;
  expect(details.open).toBe(false);
  expect(details.textContent).toMatch(/Entire cluster.*0 tools left.*1 request left.*discover · E5/);
  expect(history.textContent).not.toContain("Retry");
  expect(host.querySelector(".chat-compose")?.textContent).not.toContain("Retry");
  api.ViewChat.mockResolvedValue({ ...result, version: 3, problem: "Chat route changed" });
  await act(async () => chat.open());
  expect(host.textContent).toContain("Chat route changed");
});
test("a new request failing before its first turn keeps its own error beside the draft", async () => {
  const reason = "Target changed. Select it again.";
  const prior = {
    ...view,
    version: 2,
    problem: reason,
    turns: [
      {
        requestID: "previous",
        question: "old",
        answer: "",
        status: "failed",
        investigation: true,
        run: { scopeLabel: "Namespace shop", partial: true, steps: 1, stopReason: reason },
      },
    ],
  };
  api.ViewChat.mockResolvedValue(prior);
  await act(async () => chat.open());
  expect(host.querySelectorAll('[role="alert"]')).toHaveLength(1);
  api.StartTurn.mockResolvedValue({ state: { code: "ready" }, view: { ...prior, version: 3, problem: "", activeRequestID: "next" } });
  api.ViewChat.mockResolvedValue({ ...prior, version: 4 });
  await enter();
  expect(chat.current?.draft).toBe("why?");
  expect(host.querySelector('.chat-body > [role="alert"]')?.textContent).toBe(reason);
  expect(host.querySelector('.chat-history [role="alert"]')?.textContent).toBe(reason);
});
test("successful new text submission clears expensive depth", async () => {
  await act(async () => host.querySelector<HTMLButtonElement>('[aria-label="Chat settings"]')!.click());
  await choose("Investigation depth", "deep");
  await click("Done");
  await act(async () => chat.toggleReads());
  await click("Send");
  expect(chat.depth).toBe("quick");
});
test("streaming rejection takes precedence over unsupported tools", async () => {
  api.ViewChat.mockResolvedValue({ ...view, version: 2, capabilities: { tools: "unsupported", streaming: "unsupported" } });
  await act(async () => chat.open());
  expect(host.textContent).toContain("does not support streaming");
  expect(host.textContent).not.toContain("Use Text only or");
});

test("keeps warnings visible and folds completed reads and sent steps away from the answer", async () => {
  api.ViewChat.mockResolvedValue({
    ...view,
    version: 2,
    turns: [
      {
        requestID: "completed",
        question: "How many?",
        answer: "Found **0 pods** [E1]. Unknown [E9].",
        model: "m",
        status: "complete",
        investigation: true,
        run: {
          scopeLabel: "Namespace shop",
          partial: true,
          unverified: true,
          depth: "quick",
          stopReason: "Completed",
          activity: ["discover · E1"],
          steps: 2,
          evidenceIDs: ["E1"],
        },
      },
    ],
  });
  await act(async () => chat.open());
  const details = host.querySelector<HTMLDetailsElement>(".run-activity details")!;
  expect(details.open).toBe(false);
  expect(details.textContent).toMatch(/discover · E1.*Evidence E1.*Sent 1.*Sent 2/);
  expect(details.textContent).not.toMatch(/Partial coverage|Unverified answer/);
  expect(host.textContent).toMatch(/Partial coverage.*Unverified answer/);
  expect(host.querySelector(".chat-turn p strong")?.textContent).toBe("0 pods");
  expect(host.querySelectorAll(".chat-turn button")).toHaveLength(1);
  expect(host.textContent).not.toContain("65536 bytes");
  api.SentStep.mockResolvedValueOnce({ body: "first", omitted: 0 }).mockResolvedValueOnce({ body: "second", omitted: 2 });
  await click("Sent 1");
  expect(host.querySelector(".chat-payload")?.textContent).not.toContain("omitted");
  await click("Sent 2");
  expect(host.querySelector(".chat-payload")?.textContent).toContain("2 earlier exchanges omitted");
  expect(api.SentStep.mock.calls).toEqual([
    ["a", "completed", 0],
    ["a", "completed", 1],
  ]);
});

test("shows the draft byte count near the limit", async () => {
  await act(async () => chat.draft("😀".repeat(16000)));
  expect(host.textContent).toContain("64000 / 65536 bytes");
});

test("blocked Enter explains and keeps the draft", async () => {
  const workspace = { general: false, cluster: { ...target.cluster, context: "B" } };
  await act(async () => root.render(<Harness workspace={workspace} />));
  await enter();
  expect(host.textContent).toContain("Return to");
  expect(chat.current?.draft).toBe("why?");
  expect(api.StartTurn).not.toHaveBeenCalled();
  api.NewChat.mockResolvedValue({ ...view, threadID: "b", groupID: "bg", target: workspace });
  await click("New chat here");
  expect(chat.current?.draft).toBe("");
  expect(chat.current?.view.threadID).toBe("b");
  expect(api.StartTurn).not.toHaveBeenCalled();
});
test("draft survives namespace change", async () => {
  await act(async () => root.render(<Harness namespace="other" />));
  await enter();
  expect(chat.current?.draft).toBe("why?");
  expect(api.StartTurn).not.toHaveBeenCalled();
  await click("Use current scope");
  expect(api.StartTurn).not.toHaveBeenCalled();
  await click("Send");
  expect(api.StartTurn.mock.calls[0][0].scope.namespace).toBe("other");
});
test("IME, repeat and double submit never duplicate a request", async () => {
  for (const flags of [{ repeat: true }, { isComposing: true }])
    await act(async () => {
      host.querySelector("textarea")!.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true, ...flags }));
    });
  expect(api.StartTurn).not.toHaveBeenCalled();
  await act(async () => {
    void chat.submit("send");
    void chat.submit("send");
  });
  expect(api.StartTurn).toHaveBeenCalledOnce();
});

test("reads off works across workspaces without another cluster's hints", async () => {
  await act(async () => chat.toggleReads());
  await act(async () => root.render(<Harness workspace={{ ...target, cluster: { ...target.cluster, context: "B" } }} />));
  await enter();
  expect(api.StartTurn.mock.calls[0][0]).toMatchObject({ threadID: "a", scope: null, allowReads: false, hints: { screen: "", kind: "" } });
});
test("explicit widening cannot silently follow a namespace change", async () => {
  await act(async () => chat.toggleWide());
  await act(async () => root.render(<Harness namespace="billing" />));
  expect(chat.scope?.clusterWide).toBe(false);
  await enter();
  expect(api.StartTurn).not.toHaveBeenCalled();
});

test("shows no live evidence for a direct answer", async () => {
  const answer = { question: "What does CrashLoopBackOff mean?", answer: "Repeated failures.", model: "original", status: "complete" };
  api.ViewChat.mockResolvedValue({
    ...view,
    version: 2,
    turns: [
      { ...answer, requestID: "direct", investigation: true, run: { readStarted: false, steps: 1 } },
      { ...answer, requestID: "text", investigation: false },
    ],
  });
  await act(async () => chat.open());
  expect(host.textContent?.match(/No live evidence used/g)).toHaveLength(2);
  expect(Array.from(host.querySelectorAll(".chat-author"), (n) => n.textContent)).toEqual(["Sift", "Sift"]);
});

test("late E1 opens only the original snapshot", async () => {
  api.ViewChat.mockResolvedValue({
    ...view,
    version: 2,
    turns: ["first", "second"].map((requestID) => ({
      requestID,
      question: "Status?",
      answer: "Observed [E1]",
      model: "original",
      status: "complete",
      investigation: true,
      run: { readStarted: true, steps: 2, evidenceIDs: ["E1"] },
    })),
  });
  await act(async () => chat.open());
  let finish!: (v: unknown) => void;
  api.Evidence.mockReturnValueOnce(
    new Promise((resolve) => {
      finish = resolve;
    }),
  ).mockResolvedValueOnce({ id: "E1", body: "current snapshot" });
  const buttons = host.querySelectorAll<HTMLButtonElement>(".chat-turn button");
  await act(async () => buttons[0].click());
  await act(async () => buttons[1].click());
  await act(async () => finish({ id: "E1", body: "old snapshot" }));
  expect(api.Evidence.mock.calls).toEqual([
    ["a", "first", "E1"],
    ["a", "second", "E1"],
  ]);
  expect(host.textContent).toContain("current snapshot");
  expect(host.textContent).not.toContain("old snapshot");
});

test("tool rejection is explained once and recovery cannot turn reads back on", async () => {
  const message = "This model rejected tool calls. Turn off cluster reads or choose a tool-capable model.";
  api.ViewChat.mockResolvedValue({
    ...view,
    version: 2,
    problem: message,
    failure: { code: "noTools", message, actions: ["model", "readsOff"] },
    capabilities: { tools: "unsupported", streaming: "supported" },
    turns: [
      {
        requestID: "r",
        model: "m",
        status: "failed",
        question: "read",
        answer: "",
        investigation: true,
        run: { stopReason: message, steps: 1 },
      },
    ],
  });
  await act(async () => chat.open());
  expect(host.querySelectorAll('[role="alert"]')).toHaveLength(1);
  await click("Turn off cluster reads");
  expect(chat.reads).toBe(false);
  expect(host.querySelector(".chat-recovery")).toBeNull();
  expect(host.textContent).toContain("No cluster reads.");
});

test("renaming the selected thread refreshes the version before Send", async () => {
  api.RenameChat.mockResolvedValue({ threadID: "a", version: 2, title: "New title" });
  api.ViewChat.mockResolvedValue({ ...view, version: 2 });
  await act(async () => chat.rename("a", "New title"));
  await enter();
  expect(api.StartTurn).toHaveBeenCalledWith(expect.objectContaining({ threadID: "a", question: "why?", version: 2 }), "review", false);
});

test.each([
  ["refused", false],
  ["rateLimit", true],
  ["stopped", true],
] as const)("Retry follows turn policy for %s", async (code, retryable) => {
  api.ViewChat.mockResolvedValue({
    ...view,
    version: 2,
    failure: code === "stopped" ? null : { code, actions: retryable ? ["retry"] : ["edit"] },
    turns: [
      {
        requestID: "failed",
        status: code === "stopped" ? "cancelled" : "failed",
        retryable,
        question: "why",
        investigation: true,
        answer: "",
      },
    ],
  });
  await act(async () => chat.open());
  expect(!!host.querySelector(".chat-retry")).toBe(retryable);
});

test("an unavailable project offers reselection without reconnecting the workspace", async () => {
  await act(async () => root.render(<Harness projectUnavailable />));
  expect(host.textContent).not.toContain("Reconnect");
  expect(host.textContent).toContain("Select another project");
  await enter();
  expect(api.PrepareTurn).not.toHaveBeenCalled();
  await click("Turn off cluster reads");
  expect(chat.reads).toBe(false);
});

test("Continue rechecks only the original result and leaves an unsent draft alone", async () => {
  const plan = {
    key: { threadID: "a", requestID: "run", stepID: "one", revision: 1 },
    goal: "Check web",
    current: 0,
    action: "delete",
    target: "Pod shop/web",
    canContinue: true,
    steps: [{ summary: "Remove web", state: "unknown", effect: "pending", resultID: "local" }],
  };
  const v = {
    ...view,
    version: 2,
    activeRequestID: "",
    turns: [
      {
        requestID: "run",
        model: "m",
        investigation: true,
        question: "why?",
        status: "complete",
        answer: "",
        run: { scopeLabel: "Namespace shop · Pod web", activity: [], steps: 1, plan },
      },
    ],
  };
  api.ViewChat.mockResolvedValue(v);
  api.StartTurn.mockResolvedValue({ state: { code: "ready" }, view: { ...v, activeRequestID: "run" } });
  await click("Send");
  await act(async () => chat.draft("Unsent, keep local"));
  await act(async () => root.render(<Harness generation={2} />));
  expect(host.textContent).not.toContain("Recheck the original result");
  await act(async () => root.render(<Harness />));
  expect(host.textContent).toContain("Recheck the original result");
  await click("Continue");
  const q = api.PrepareTurn.mock.calls[1][0];
  expect(q).toMatchObject({ threadID: "a", continueFrom: "run", question: "", retryID: "", scope: { selection: { uid: "uid" } } });
  expect(JSON.stringify(q)).not.toContain("Unsent");
  expect(chat.current?.draft).toBe("Unsent, keep local");
});

test("keeps the editor mounted when an active thread is hidden and reselected", async () => {
  const key = { threadID: "a", requestID: "r", stepID: "edit", revision: 1 };
  const plan = { key, goal: "Update", steps: [], action: "edit", canReview: true };
  const one = {
    ...view,
    version: 2,
    activeRequestID: "r",
    turns: [
      {
        answer: "",
        model: "m",
        requestID: "r",
        question: "why?",
        status: "streaming",
        run: { plan, activity: [], evidenceIDs: [], steps: 0 },
      },
    ],
  };
  const two = { ...view, threadID: "b" };
  api.NewChat.mockResolvedValue(two);
  api.StartTurn.mockResolvedValue({ state: { code: "ready" }, view: one });
  api.ViewChat.mockImplementation(async (id) => (id === "b" ? two : one));
  await click("Send");
  await act(async () => chat.reviewAction!());
  const step = chat.configurationReviews[0].step;
  act(() => chat.configurationReviews[0].onSuspend());
  await act(async () => chat.open(target, true));
  expect(chat.current?.view.threadID).toBe("b");
  expect(chat.configurationReviews[0]?.step).toBe(step);
  expect(chat.configurationReviews[0]?.suspended).toBe(true);
  await act(async () => chat.select("a"));
  await act(async () => chat.reviewAction!());
  expect(chat.configurationReviews[0]?.step).toBe(step);
  expect(chat.configurationReviews[0]?.suspended).toBe(false);
});

test("settings offer no optional message preview and closing them keeps the draft", async () => {
  await act(async () => host.querySelector<HTMLButtonElement>('[aria-label="Chat settings"]')!.click());
  expect(host.textContent).not.toContain("Preview message");
  await click("Done");
  expect(chat.current?.draft).toBe("why?");
  expect(api.PrepareTurn).not.toHaveBeenCalled();
});
