"use client";

import { useEffect, useRef, useState } from "react";
import type { RoutineStep } from "@/lib/types";
import { Button } from "@/components/ui";

type Recognition = {
  lang: string;
  continuous: boolean;
  interimResults: boolean;
  onresult: ((e: { results: ArrayLike<ArrayLike<{ transcript: string }>>; resultIndex: number }) => void) | null;
  onend: (() => void) | null;
  start: () => void;
  stop: () => void;
};

function makeRecognition(): Recognition | null {
  const w = window as unknown as { SpeechRecognition?: new () => Recognition; webkitSpeechRecognition?: new () => Recognition };
  const Ctor = w.SpeechRecognition ?? w.webkitSpeechRecognition;
  return Ctor ? new Ctor() : null;
}

/**
 * Hands-free: the steps read aloud while the jar is in your hand, and the
 * next one on «дальше». Browser speech only — nothing leaves the phone.
 */
export function HandsFree({ steps, onDone }: { steps: RoutineStep[]; onDone: (stepNo: number) => void }) {
  const [on, setOn] = useState(false);
  const [idx, setIdx] = useState(0);
  const [heard, setHeard] = useState("");
  const rec = useRef<Recognition | null>(null);
  const supported = typeof window !== "undefined" && "speechSynthesis" in window;
  const usable = steps.filter((s) => s.product_id);

  const say = (text: string) => {
    if (!supported) return;
    window.speechSynthesis.cancel();
    const u = new SpeechSynthesisUtterance(text);
    u.lang = "ru-RU";
    u.rate = 0.95;
    window.speechSynthesis.speak(u);
  };

  const line = (i: number) => {
    const s = usable[i];
    if (!s) return "Это был последний шаг. Готово.";
    const how = s.guide?.amount ? `, ${s.guide.amount}` : "";
    const wait = s.guide?.wait_seconds ? `. Подождите ${Math.round(s.guide.wait_seconds / 60) || 1} минуту` : "";
    return `Шаг ${i + 1}: ${s.kind}. ${s.name}${how}${wait}. Скажите «дальше», когда закончите.`;
  };

  useEffect(() => {
    if (!on) {
      rec.current?.stop();
      rec.current = null;
      if (supported) window.speechSynthesis.cancel();
      return;
    }
    say(line(idx));
    const r = makeRecognition();
    if (!r) return;
    r.lang = "ru-RU";
    r.continuous = true;
    r.interimResults = false;
    r.onresult = (e) => {
      const t = String(e.results[e.resultIndex]?.[0]?.transcript ?? "").toLowerCase();
      setHeard(t);
      if (/дальше|следующ|готово|сделал/.test(t)) {
        const s = usable[idx];
        if (s) onDone(s.step_no);
        setIdx((i) => i + 1);
      } else if (/повтор/.test(t)) {
        say(line(idx));
      } else if (/стоп|хватит|закончи/.test(t)) {
        setOn(false);
      }
    };
    r.onend = () => {
      if (rec.current === r) {
        try {
          r.start();
        } catch {
          /* already started */
        }
      }
    };
    rec.current = r;
    try {
      r.start();
    } catch {
      /* permission refused: the voice still reads, the buttons still work */
    }
    return () => {
      r.onend = null;
      r.stop();
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [on, idx]);

  useEffect(() => {
    if (on && idx >= usable.length) {
      say("Это был последний шаг. Готово.");
      const t = setTimeout(() => setOn(false), 2500);
      return () => clearTimeout(t);
    }
  }, [on, idx, usable.length]);

  if (!supported || usable.length === 0) return null;
  return (
    <div className={`hf ${on ? "hf--on" : ""}`}>
      {!on ? (
        <Button size="sm" variant="ghost" onClick={() => { setIdx(0); setOn(true); }} title="Шаги вслух, «дальше» голосом">
          🎧 Голосом
        </Button>
      ) : (
        <>
          <span className="hf-text">
            <strong>{idx < usable.length ? `${idx + 1}/${usable.length} · ${usable[idx]?.kind}` : "готово"}</strong>
            <span className="faint text-xs">скажите «дальше», «повтори» или «стоп»{heard ? ` · услышал: «${heard}»` : ""}</span>
          </span>
          <Button size="sm" variant="secondary" onClick={() => { const s = usable[idx]; if (s) onDone(s.step_no); setIdx((i) => i + 1); }}>
            Дальше
          </Button>
          <Button size="sm" variant="ghost" onClick={() => setOn(false)}>Стоп</Button>
        </>
      )}
    </div>
  );
}
