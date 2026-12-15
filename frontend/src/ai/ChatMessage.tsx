/*
Purpose: Present conversation text without executable markup.
Used by: KubeSift Ask AI.
Responsibilities: Render lists, paragraphs, inline code and explicitly copyable fenced blocks.
Important: Keep credentials and conversation content out of diagnostics.
*/
import { useState } from "react";
import type { Turn } from "../../bindings/internal/ai/models";
function inline(s: string) {
  return s.split("`").map((v, i) => (i % 2 ? <code key={i}>{v}</code> : v));
}
function Code({ text }: { text: string }) {
  const [status, set] = useState("Copy");
  return (
    <div className="chat-code">
      <button
        onClick={async () => {
          try {
            await navigator.clipboard.writeText(text);
            set("Copied");
          } catch {
            set("Copy failed");
          }
        }}
      >
        {status}
      </button>
      <pre>
        <code>{text}</code>
      </pre>
    </div>
  );
}
function render(text: string) {
  const lines = text.split(/\r?\n/),
    blocks = [];
  for (let i = 0; i < lines.length; ) {
    const start = i,
      line = lines[i++];
    if (line.trimStart().startsWith("```")) {
      const code = [];
      while (i < lines.length && !lines[i].trimStart().startsWith("```")) code.push(lines[i++]);
      i++;
      blocks.push(<Code key={start} text={code.join("\n")} />);
    } else if (/^\s*[-*] /.test(line)) {
      const items = [line];
      while (i < lines.length && /^\s*[-*] /.test(lines[i])) items.push(lines[i++]);
      blocks.push(
        <ul key={start}>
          {items.map((v, k) => (
            <li key={k}>{inline(v.trim().slice(2))}</li>
          ))}
        </ul>,
      );
    } else if (line) blocks.push(<p key={start}>{inline(line)}</p>);
  }
  return blocks;
}
export function ChatMessage({ turn }: { turn: Turn }) {
  return (
    <article className="chat-turn">
      <strong>You</strong>
      <p>{turn.question}</p>
      <strong>{turn.model}</strong>
      {turn.status !== "complete" && <small>{turn.status === "streaming" ? "Responding…" : "Incomplete · " + turn.status}</small>}
      {render(turn.answer)}
    </article>
  );
}
