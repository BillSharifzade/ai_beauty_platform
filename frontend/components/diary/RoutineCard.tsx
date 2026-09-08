"use client";

import type { Routine, RoutineTime } from "@/lib/types";
import { Button, Money } from "@/components/ui";
import { MoonIcon, SunIcon, SyncIcon } from "@/components/icons";

const DAY_LETTERS = ["Пн", "Вт", "Ср", "Чт", "Пт", "Сб", "Вс"];

/**
 * The plan the person is on.
 *
 * Read, not rebuilt, on every visit: the whole point of a diary is to relate
 * a change in routine to a change in skin, and that needs a routine that has
 * lasted long enough to be changed. «Собрать заново» is the one thing that
 * replaces it, and it says so.
 */
export function RoutineCard({
  routine,
  time,
  busy,
  error,
  onTime,
  onRebuild,
}: {
  routine: Routine | null;
  time: RoutineTime;
  busy: boolean;
  error: string;
  onTime: (time: RoutineTime) => void;
  onRebuild: () => void;
}) {
  return (
    <div className="card diary-routine">
      <div className="diary-routine-head">
        <div className="segmented" role="radiogroup" aria-label="Время дня">
          <button
            type="button"
            role="radio"
            aria-checked={time === "morning"}
            onClick={() => onTime("morning")}
          >
            <SunIcon />
            Утро
          </button>
          <button
            type="button"
            role="radio"
            aria-checked={time === "evening"}
            onClick={() => onTime("evening")}
          >
            <MoonIcon />
            Вечер
          </button>
        </div>

        <Button variant="secondary" size="sm" busy={busy} onClick={onRebuild}>
          <SyncIcon />
          Собрать заново
        </Button>
      </div>

      {error && (
        <p className="notice notice-danger" role="alert">
          {error}
        </p>
      )}

      {!routine && !error && (
        <div className="diary-steps" aria-busy="true">
          {[0, 1, 2, 3].map((i) => (
            <div className="diary-step" key={i}>
              <span className="skeleton" style={{ width: "1.75rem", height: "1.75rem", borderRadius: "50%" }} />
              <span className="skeleton" style={{ width: "60%", height: "1rem" }} />
            </div>
          ))}
        </div>
      )}

      {routine && (
        <>
          <ol className="diary-steps">
            {routine.steps.map((step) => {
              const empty = !step.product_id;
              return (
                <li
                  className={empty ? "diary-step diary-step--empty" : "diary-step"}
                  key={step.step_no}
                >
                  <span className="diary-step-no">{step.step_no}</span>
                  <div className="diary-step-body">
                    <span className="diary-step-kind">{step.kind}</span>
                    {empty ? (
                      <span className="diary-step-note">
                        {step.note || "в наличии сейчас ничего не подошло под этот шаг"}
                      </span>
                    ) : (
                      <>
                        <span className="diary-step-name">{step.name}</span>
                        <span className="diary-step-meta">
                          {timing(step.when, step.frequency).map((part) => (
                            <span key={part}>{part}</span>
                          ))}
                          <Days days={step.days_of_week} />
                        </span>
                        {step.note && <span className="diary-step-note">{step.note}</span>}
                      </>
                    )}
                  </div>
                  {!empty && step.price !== undefined && (
                    <span className="diary-step-price">
                      <Money value={step.price} />
                    </span>
                  )}
                </li>
              );
            })}
          </ol>

          <div className="diary-routine-foot">
            {routine.notices && routine.notices.length > 0 && (
              <div className="diary-notices">
                {routine.notices.map((notice) => (
                  <p className="notice notice-warning" key={notice}>
                    {notice}
                  </p>
                ))}
              </div>
            )}

            <div className="diary-routine-total">
              <span className="muted">Весь набор</span>
              <strong>
                <Money value={routine.total} />
              </strong>
            </div>

            {routine.rationale && (
              <p className="diary-routine-rationale">
                {routine.rationale}
                {routine.started_on && ` План с ${formatDate(routine.started_on)}.`}
              </p>
            )}
          </div>
        </>
      )}
    </div>
  );
}

/**
 * When and how often, without saying the same word twice.
 *
 * The table records «вечером» as the time and «2–3 раза в неделю вечером» as
 * the frequency; printed side by side that is "вечером … вечером". The time is
 * kept only when the frequency does not already carry it.
 */
function timing(when?: string, frequency?: string): string[] {
  const parts: string[] = [];
  if (when && !(frequency ?? "").toLowerCase().includes(when.toLowerCase())) {
    parts.push(when);
  }
  if (frequency) parts.push(frequency);
  return parts;
}

/** Which days of the week a step is used; every day is the common case. */
function Days({ days }: { days: number[] }) {
  if (days.length >= 7) return <span>каждый день</span>;
  const on = new Set(days);
  return (
    <span className="diary-days" aria-label={`Дни: ${days.map((d) => DAY_LETTERS[d - 1]).join(", ")}`}>
      {DAY_LETTERS.map((letter, i) => (
        <span key={letter} className={on.has(i + 1) ? "on" : ""}>
          {letter[0]}
        </span>
      ))}
    </span>
  );
}

function formatDate(iso: string): string {
  const d = new Date(`${iso.slice(0, 10)}T12:00:00`);
  if (Number.isNaN(d.getTime())) return iso;
  return d.toLocaleDateString("ru-RU", { day: "numeric", month: "long" });
}
