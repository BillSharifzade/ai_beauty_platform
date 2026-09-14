"use client";

import { useState } from "react";
import { api } from "@/lib/api";

/** 👍/👎 under an answer, and a word if the person has one. */
export function VoteBar({ sessionId, messageId }: { sessionId: number; messageId: number }) {
  const [vote, setVote] = useState<0 | 1 | -1>(0);
  const [note, setNote] = useState("");
  const [asking, setAsking] = useState(false);
  const [sent, setSent] = useState(false);

  const cast = (v: 1 | -1) => {
    setVote(v);
    setSent(false);
    setAsking(v === -1);
    void api.voteMessage(sessionId, messageId, v).then(() => setSent(v === 1)).catch(() => {});
  };
  const sendNote = () => {
    void api.voteMessage(sessionId, messageId, -1, note.trim()).then(() => { setAsking(false); setSent(true); }).catch(() => {});
  };

  return (
    <div className="vote" role="group" aria-label="Оценить ответ">
      <button type="button" aria-pressed={vote === 1} aria-label="Полезно" title="Полезно" onClick={() => cast(1)}>
        <ThumbIcon down={false} filled={vote === 1} />
      </button>
      <button type="button" aria-pressed={vote === -1} aria-label="Не то" title="Не то" onClick={() => cast(-1)}>
        <ThumbIcon down filled={vote === -1} />
      </button>
      {sent && <span className="vote-thanks">спасибо</span>}
      {asking && (
        <span className="vote-note">
          <input className="field-input" value={note} maxLength={300} placeholder="Что не так? (по желанию)" onChange={(e) => setNote(e.target.value)} onKeyDown={(e) => { if (e.key === "Enter") sendNote(); }} />
          <button type="button" className="btn btn-secondary btn-sm" onClick={sendNote}>Отправить</button>
        </span>
      )}
    </div>
  );
}

/** A thumb drawn in one stroke; filled once pressed. */
function ThumbIcon({ down, filled }: { down: boolean; filled: boolean }) {
  return (
    <svg viewBox="0 0 24 24" width="15" height="15" fill={filled ? "currentColor" : "none"} stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" style={down ? { transform: "rotate(180deg)" } : undefined}>
      <path d="M7 10.5v9H4.5a1 1 0 0 1-1-1v-7a1 1 0 0 1 1-1H7Z" />
      <path d="M7 10.5 11.2 4.4a1.6 1.6 0 0 1 2.9 1v3.6h4.3a2 2 0 0 1 2 2.4l-1.2 6.4a2 2 0 0 1-2 1.7H7" />
    </svg>
  );
}
