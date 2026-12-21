/*
Purpose: Present conversation text without executable markup.
Used by: KubeSift Ask AI.
Responsibilities: Render lists, paragraphs, inline code and explicitly copyable fenced blocks.
Important: Keep credentials and conversation content out of diagnostics.
*/
import { useState } from "react";
import type { Turn } from "../../bindings/internal/ai/models";
type Cite = (id: string) => void;
function inline(s: string, turn: Turn, cite?: Cite) {
  function references(text: string) {
    if (!cite || !turn.run) return text;
    return text.split(/(\[E\d+\])/).map((part, j) =>
      j % 2 && turn.run?.evidenceIDs?.includes(part.slice(1, -1)) ? (
        <button className="chat-link" key={j} onClick={() => cite(part.slice(1, -1))}>
          {part}
        </button>
      ) : (
        part
      ),
    );
  }
  // Split only outside code. Pair emphasis delimiters without parsing HTML or nesting markup.
  const tokens = s.split(/(`[^`]*`|\*\*)/g);
  const parts: React.ReactNode[] = [];
  let bold: React.ReactNode[] | undefined;
  tokens.forEach((part, i) => {
    if (i % 2 && part === "**") {
      if (bold) {
        parts.push(<strong key={i}>{bold}</strong>);
        bold = undefined;
      } else bold = [];
    } else if (part) {
      (bold ?? parts).push(i % 2 ? <code key={i}>{part.slice(1, -1)}</code> : references(part));
    }
  });
  if (bold) parts.push("**", ...bold);
  return parts;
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
function render(text: string, turn: Turn, cite?: Cite) {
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
            <li key={k}>{inline(v.trim().slice(2), turn, cite)}</li>
          ))}
        </ul>,
      );
    } else if (line) blocks.push(<p key={start}>{inline(line, turn, cite)}</p>);
  }
  return blocks;
}
export function ChatMessage({ turn, cite }: { turn: Turn; cite?: Cite }) {
  return (
    <article className="chat-turn">
      <p className="chat-question" aria-label="You">
        {turn.question}
      </p>
      <header className="chat-byline">
        <strong className="chat-author">{turn.run?.plan ? "Sift Operator" : turn.run?.readStarted ? "Sift Investigator" : "Sift"}</strong>
        <span className="chat-model">{turn.model}</span>
      </header>
      {!turn.run && (
        <>
          {turn.status !== "complete" && (
            <small>{turn.status === "streaming" ? "Responding…" : turn.status === "cancelled" ? "Stopped" : "Reply incomplete"}</small>
          )}
        </>
      )}
      {render(turn.answer, turn, cite)}
    </article>
  );
}
