/*
Purpose: Present searchable local chat history.
Used by: Ask AI sidebar and expanded conversation.
Responsibilities: Select, rename and confirm deletion within the pinned target.
Important: Titles and queries stay local to this session.
*/
import { useState } from "react";
import { Modal } from "../ui/ReviewDialog";
import type { ChatController } from "./useChat";

export function ChatHistory({ chat }: { chat: ChatController }) {
  const [editing, setEditing] = useState("");
  const [title, setTitle] = useState("");
  const [deleting, setDeleting] = useState("");
  const selected = chat.current?.view.threadID;
  const victim = chat.threads.find((t) => t.threadID === deleting);
  return (
    <div className="chat-list">
      <small>This session only</small>
      <input
        type="search"
        aria-label="Search chats"
        placeholder="Search chats"
        value={chat.query}
        onChange={(e) => void chat.search(Array.from(e.target.value).slice(0, 256).join(""))}
      />
      {!chat.threads.length && <p className="muted">{chat.query ? "No matches" : "No chats yet"}</p>}
      {chat.threads.map((row) => (
        <div key={row.threadID} className="chat-row">
          {editing === row.threadID ? (
            <form
              onSubmit={(e) => {
                e.preventDefault();
                void chat.rename(editing, title);
                setEditing("");
              }}
              onKeyDown={(e) => {
                if (e.key === "Escape") {
                  e.stopPropagation();
                  setEditing("");
                }
              }}
            >
              <input autoFocus aria-label="Chat title" value={title} onChange={(e) => setTitle(e.target.value)} />
              <button type="submit">Save</button>
              <button type="button" onClick={() => setEditing("")}>
                Cancel
              </button>
            </form>
          ) : (
            <>
              <button className="chat-link" aria-current={selected === row.threadID} onClick={() => void chat.select(row.threadID)}>
                {row.title}
              </button>
              {row.status !== "ready" && <small> · {row.status === "streaming" ? "Responding…" : "Read only"}</small>}
              <div className="ai-line">
                <button
                  className="chat-link"
                  aria-label={"Rename " + row.title}
                  onClick={() => {
                    setEditing(row.threadID);
                    setTitle(row.title);
                  }}
                >
                  Rename
                </button>
                <button className="chat-link" aria-label={"Delete " + row.title} onClick={() => setDeleting(row.threadID)}>
                  Delete
                </button>
              </div>
            </>
          )}
        </div>
      ))}
      {victim && (
        <Modal title="Delete chat?" onCancel={() => setDeleting("")}>
          <p>Delete “{victim.title}” and its draft from this session? This stops any reply. Provider retention is unchanged.</p>
          <button
            onClick={() => {
              setDeleting("");
              void chat.remove(victim.threadID);
            }}
          >
            Delete chat
          </button>
        </Modal>
      )}
    </div>
  );
}
