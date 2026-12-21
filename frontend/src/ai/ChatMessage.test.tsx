// @vitest-environment happy-dom
/*
Purpose: Check safe presentation.
Used by: KubeSift Ask AI regression tests.
Responsibilities: Render unfinished code and inert markup.
Important: Keep credentials and conversation content out of diagnostics.
*/
import { act } from "react";
import { createRoot } from "react-dom/client";
import { test, expect, vi } from "vitest";
import { ChatMessage } from "./ChatMessage";
test("renders inert YAML", async () => {
  const copy = vi.fn().mockResolvedValue(undefined);
  Object.defineProperty(navigator, "clipboard", { value: { writeText: copy }, configurable: true });
  const host = document.createElement("div"),
    root = createRoot(host);
  await act(async () =>
    root.render(
      <ChatMessage
        turn={{
          retryable: false,
          requestID: "r",
          investigation: false,
          run: null,
          question: "<iframe>",
          answer: "<img src=x> [link](https://example.invalid) <script>\n- item\n```yaml\nreplicas: 2",
          model: "m",
          status: "streaming",
        }}
      />,
    ),
  );
  expect(host.querySelector("img,script,iframe,a")).toBeNull();
  expect(host.querySelector("li")).toBeTruthy();
  await act(async () => host.querySelector("button")!.click());
  expect(copy).toHaveBeenCalledWith("replicas: 2");
  await act(async () => root.unmount());
});

test("Sift labels reflect actual reads", async () => {
  const el = document.createElement("div"),
    root = createRoot(el);
  for (const [status, readStarted] of [
    ["complete", false],
    ["pending", false],
    ["declined", false],
    ["streaming", true],
    ["failed", true],
    ["complete", false],
  ] as const) {
    await act(async () =>
      root.render(
        <ChatMessage
          turn={{
            retryable: false,
            requestID: "one",
            status,
            model: "original",
            answer: "Sift Operator",
            question: "why",
            investigation: true,
            run: { readStarted } as never,
          }}
        />,
      ),
    );
    expect(el.querySelector(".chat-author")?.textContent).toBe(readStarted ? "Sift Investigator" : "Sift");
    expect(el.querySelector(".chat-model")?.textContent).toBe("original");
  }
  await act(async () => root.unmount());
});

test("only a native plan labels the reply Sift Operator", async () => {
  const el = document.createElement("div"),
    root = createRoot(el);
  await act(async () =>
    root.render(<ChatMessage turn={{ question: "Fix", answer: "", model: "test", run: { readStarted: true, plan: {} } } as never} />),
  );
  expect(el.querySelector(".chat-author")?.textContent).toBe("Sift Operator");
  await act(async () => root.unmount());
});
test("renders emphasis across code spans and keeps markup inside code literal", async () => {
  const el = document.createElement("div"),
    root = createRoot(el);
  await act(async () =>
    root.render(
      <ChatMessage
        turn={
          { question: "status?", answer: "**`ready: 2` and `available: 2`** [E1] · `**literal**`", model: "m", status: "complete" } as never
        }
      />,
    ),
  );
  expect(el.querySelector("p strong")?.textContent).toBe("ready: 2 and available: 2");
  expect(el.querySelectorAll("strong code")).toHaveLength(2);
  expect(el.querySelector("p:last-child > code")?.textContent).toBe("**literal**");
  await act(async () => root.unmount());
});
