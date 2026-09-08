"use client";

import { useEffect, useRef, useState } from "react";
import type { StepGuide as Guide } from "@/lib/types";
import { plural } from "@/lib/format";

/**
 * How to do one step: how much, how, and the wait before the next.
 *
 * The timer is the part people actually use. A serum needs a minute before
 * the cream goes over it, and a minute is exactly the length of time nobody
 * can judge with a jar in their hand.
 */
export function StepGuide({
  guide,
  daysSupply,
  isLast,
}: {
  guide: Guide;
  daysSupply?: number;
  isLast: boolean;
}) {
  return (
    <div className="step-guide">
      <div className="step-guide-grid">
        <div className="step-guide-cell">
          <span className="label">Сколько</span>
          <strong>{guide.amount}</strong>
        </div>
        <div className="step-guide-cell step-guide-cell--wide">
          <span className="label">Как</span>
          <p>{guide.how}</p>
        </div>
        {daysSupply && daysSupply > 0 ? (
          <div className="step-guide-cell">
            <span className="label">Хватит</span>
            <strong>{supply(daysSupply)}</strong>
          </div>
        ) : null}
      </div>

      {guide.tip && <p className="step-guide-tip">{guide.tip}</p>}

      {!isLast && guide.wait_seconds > 0 && <WaitTimer seconds={guide.wait_seconds} />}
    </div>
  );
}

function supply(days: number): string {
  if (days >= 45) {
    const months = Math.round(days / 30);
    return `≈ ${months} ${plural(months, "месяц", "месяца", "месяцев")}`;
  }
  return `≈ ${days} ${plural(days, "день", "дня", "дней")}`;
}

/** A countdown from the guide's wait, then a word that says go on. */
function WaitTimer({ seconds }: { seconds: number }) {
  const [left, setLeft] = useState(seconds);
  const [running, setRunning] = useState(false);
  const timer = useRef<ReturnType<typeof setInterval> | null>(null);

  useEffect(() => {
    if (!running) return;
    timer.current = setInterval(() => {
      setLeft((v) => {
        if (v <= 1) {
          setRunning(false);
          return 0;
        }
        return v - 1;
      });
    }, 1000);
    return () => {
      if (timer.current) clearInterval(timer.current);
    };
  }, [running]);

  const done = left === 0;
  const pct = ((seconds - left) / seconds) * 100;

  return (
    <div className={done ? "wait wait--done" : "wait"}>
      <div className="wait-bar" aria-hidden="true">
        <span className="wait-fill" style={{ width: `${pct}%` }} />
      </div>
      {done ? (
        <span className="wait-text">Впиталось — можно наносить следующий шаг</span>
      ) : running ? (
        <span className="wait-text tabular">Подождите ещё {left} с</span>
      ) : (
        <button
          type="button"
          className="chip"
          onClick={() => {
            setLeft(seconds);
            setRunning(true);
          }}
        >
          Подождать {seconds} с перед следующим шагом
        </button>
      )}
      {done && (
        <button
          type="button"
          className="refinement-skip"
          onClick={() => {
            setLeft(seconds);
            setRunning(false);
          }}
        >
          ещё раз
        </button>
      )}
    </div>
  );
}
