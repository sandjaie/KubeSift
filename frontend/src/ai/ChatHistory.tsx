/*
Purpose: Present searchable local chat history.
Used by: Ask AI sidebar and expanded conversation.
Responsibilities: Select, rename and confirm deletion within the pinned target.
Important: Titles and queries stay local to this session.
*/
import { targetName } from "./useChat";
import { useState } from "react";
import { Modal } from "../ui/ReviewDialog";
import type { ChatController } from "./useChat";

export function ChatHistory({ chat }: { chat: ChatController }) {
  const [editing, setEditing] = useState("");
  const [title, setTitle] = useState("");
  const [tooLong, setTooLong] = useState(false);
  function endEdit() {
    setTitle("");
    setTooLong(false);
    setEditing("");
  }
  const [deleting, setDeleting] = useState("");
  const selected = chat.current?.view.threadID;
  const victim = chat.threads.find((t) => t.threadID === deleting);
  return (
    <div className="chat-list">
      <small>This session only · All clusters</small>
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
          <small className="chat-row-target">{targetName(row.target)}</small>
          {editing === row.threadID ? (
            <form
              onSubmit={(e) => {
                e.preventDefault();
                if (tooLong || !title.trim()) return;
                void chat.rename(editing, title);
                endEdit();
              }}
              onKeyDown={(e) => {
                if (e.key === "Escape") {
                  e.stopPropagation();
                  endEdit();
                }
              }}
            >
              <input
                autoFocus
                aria-label="Chat title"
                value={title}
                onChange={(e) => {
                  const next = e.target.value;
                  const invalid = next.length > 160 || Array.from(next.trim()).length > 80;
                  setTooLong(invalid);
                  if (!invalid) setTitle(next);
                }}
              />
              {tooLong && <small role="alert">Use at most 80 characters.</small>}
              <button type="submit" disabled={tooLong || !title.trim()}>
                Save
              </button>
              <button type="button" onClick={endEdit}>
                Cancel
              </button>
            </form>
          ) : (
            <>
              <button
                className="chat-link"
                title={row.title}
                aria-current={selected === row.threadID}
                onClick={() => void chat.select(row.threadID)}
              >
                {row.title}
              </button>
              {row.status !== "ready" && <small> · {row.status === "streaming" ? "Responding…" : "Read only"}</small>}
              <div className="chat-row-actions">
                <button
                  className="chat-link"
                  aria-label={"Rename " + row.title}
                  onClick={() => {
                    setTooLong(false);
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
          <p>
            Delete “{victim.title}” ({targetName(victim.target)}) and its draft from this session? This stops any reply. Provider retention
            is unchanged.
          </p>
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
