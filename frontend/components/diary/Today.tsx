"use client";

import { useState } from "react";
import type { Check, Routine, RoutineTime, StepNote, Season } from "@/lib/types";
import { Button, Money, Skeleton, Tick } from "@/components/ui";
import { Ring } from "@/components/charts";
import { MoonIcon, SparklesIcon, SunIcon, SyncIcon } from "@/components/icons";
import { Thumb } from "@/components/Thumb";
import { StepGuide } from "./StepGuide";
import { ProductGuideView } from "@/components/ProductGuideView";
import { RoutineEditor } from "./RoutineEditor";
import { HandsFree } from "./HandsFree";

const DAY_LETTERS = ["Пн", "Вт", "Ср", "Чт", "Пт", "Сб", "Вс"];

/**
 * Today: the routine as a checklist.
 *
 * The plan the person is on, one line per step, a tick beside each. The ring
 * counts ticks against steps that have a product. Each line opens into how
 * the step is done. Makeup is a third tab of the same thing — a guide to
 * tick through, not a plan the diary measures.
 */
export function Today({
  tab,
  onTab,
  routine,
  loading,
  error,
  checks,
  busy,
  onCheck,
  onRebuild,
  onSaved,
  season,
  stepNotes,
}: {
  tab: RoutineTime;
  onTab: (t: RoutineTime) => void;
  routine: Routine | null;
  loading: boolean;
  error: string;
  checks: Check[];
  busy: boolean;
  onCheck: (stepNo: number, done: boolean) => void;
  onRebuild: () => void;
  onSaved?: (r: Routine) => void;
  season?: Season;
  /** What the day says about a step — «после солнца актив лучше пропустить». */
  stepNotes?: StepNote[];
}) {
  const [open, setOpen] = useState<number | null>(null);
  const [editing, setEditing] = useState(false);

  const doneSet = new Set(checks.filter((c) => c.done).map((c) => c.step_no));
  const steps = routine?.steps ?? [];
  const withProduct = steps.filter((s) => s.product_id);
  const done = withProduct.filter((s) => doneSet.has(s.step_no)).length;
  const total = withProduct.length;
  const pct = total ? (done / total) * 100 : 0;

  return (
    <div className="card today">
      <div className="today-head">
        <div className="segmented today-tabs" role="tablist" aria-label="Что сегодня">
          <button type="button" role="tab" aria-selected={tab === "morning"} aria-pressed={tab === "morning"} onClick={() => onTab("morning")}>
            <SunIcon /> Утро
          </button>
          <button type="button" role="tab" aria-selected={tab === "evening"} aria-pressed={tab === "evening"} onClick={() => onTab("evening")}>
            <MoonIcon /> Вечер
          </button>
          <button type="button" role="tab" aria-selected={tab === "makeup"} aria-pressed={tab === "makeup"} onClick={() => onTab("makeup")}>
            <SparklesIcon /> Макияж
          </button>
        </div>

        <div className="today-progress">
          <Ring pct={pct} size={64} thickness={7} value={total ? `${done}/${total}` : "—"} />
          <div className="today-progress-text">
            <strong>{total === 0 ? "Плана пока нет" : done === total ? "Всё сделано" : `${done} из ${total} шагов`}</strong>
            <span className="muted text-sm">
              {tab === "makeup" ? "базовый макияж по порядку" : tab === "morning" ? "утренний уход" : "вечерний уход"}
            </span>
            {season && season.key !== "mid" && tab !== "makeup" && (
              <span className={`season-line season-line--${season.key}`} title={season.why}>{season.title}</span>
            )}
          </div>
        </div>

        {tab !== "makeup" && (
          <>
          {onSaved && (
            <Button variant="ghost" size="sm" onClick={() => setEditing((e) => !e)} disabled={busy}>
              {editing ? "Закрыть" : "Изменить"}
            </Button>
          )}
          <Button variant="secondary" size="sm" busy={busy} onClick={onRebuild}>
            <SyncIcon />
            Собрать заново
          </Button>
          </>
        )}
      </div>

      {editing && onSaved && (
        <RoutineEditor
          routine={routine}
          time={tab}
          onSaved={(r) => {
            setEditing(false);
            onSaved(r);
          }}
          onCancel={() => setEditing(false)}
        />
      )}

      {error && (
        <p className="notice notice-danger" role="alert">
          {error}
        </p>
      )}

      {loading && !routine ? (
        <div className="today-steps" aria-busy="true">
          {[0, 1, 2, 3].map((i) => (
            <div className="step-row" key={i}>
              <Skeleton width="1.375rem" height="1.375rem" radius="8px" />
              <Skeleton width={44} height={44} radius="10px" />
              <div className="step-body">
                <Skeleton height="0.7rem" width="30%" />
                <Skeleton height="1rem" width="70%" />
              </div>
            </div>
          ))}
        </div>
      ) : (
        <>
        {tab !== "makeup" && <HandsFree steps={steps} onDone={(no) => onCheck(no, true)} />}
        <ol className="today-steps">
          {steps.map((step, index) => {
            const empty = !step.product_id;
            const isDone = doneSet.has(step.step_no);
            const isOpen = open === step.step_no;
            const isLast = index === steps.length - 1;
            const note = tab === "makeup" ? undefined : stepNotes?.find((n) => n.kind === step.kind);
            return (
              <li
                key={step.step_no}
                className={["step-row", empty ? "step-row--empty" : "", isDone ? "step-row--done" : "", isOpen ? "step-row--open" : "", note?.skip ? "step-row--rest" : ""].filter(Boolean).join(" ")}
              >
                <Tick
                  checked={isDone}
                  disabled={empty}
                  label={isDone ? `Снять отметку: ${step.kind}` : `Сделано: ${step.kind}`}
                  onChange={(next) => onCheck(step.step_no, next)}
                />
                <Thumb src={step.image_url} seed={step.product_id ?? step.step_no} size={44} />
                <button
                  type="button"
                  className="step-body"
                  aria-expanded={isOpen}
                  onClick={() => setOpen(isOpen ? null : step.step_no)}
                >
                  <span className="step-kind">
                    {step.step_no}. {step.kind}
                  </span>
                  {empty ? (
                    <span className="step-note">{step.note || "в наличии сейчас ничего не подошло под этот шаг"}</span>
                  ) : (
                    <>
                      <span className="step-name">{step.name}</span>
                      <span className="step-meta">
                        {step.brand && <span>{step.brand}</span>}
                        {step.frequency && <span>{step.frequency}</span>}
                        {!step.frequency && step.when && <span>{step.when}</span>}
                        <Days days={step.days_of_week} />
                      </span>
                    </>
                  )}
                  {note && !empty && (
                    <span className="step-advice">
                      {note.skip && <span className="step-flag">сегодня лучше пропустить</span>}
                      {note.text}
                    </span>
                  )}
                </button>
                <span className="step-side">
                  {!empty && step.price !== undefined && (
                    <span className="step-price">
                      <Money value={step.price} />
                    </span>
                  )}
                  {!empty && step.guide && (
                    <span className="step-more" aria-hidden="true">
                      {isOpen ? "Скрыть" : "Как наносить"}
                    </span>
                  )}
                </span>

                {isOpen && step.guide && (
                  <div className="step-detail">
                    <StepGuide guide={step.guide} daysSupply={step.days_supply} isLast={isLast} />
                    {step.product_guide && <ProductGuideView guide={step.product_guide} compact />}
                  </div>
                )}
              </li>
            );
          })}
        </ol>
        </>
      )}

      {routine && routine.notices && routine.notices.length > 0 && (
        <div className="diary-notices">
          {routine.notices.map((n) => (
            <p className="notice notice-warning" key={n}>
              {n}
            </p>
          ))}
        </div>
      )}

      {routine && (
        <div className="today-foot">
          <span className="muted text-sm">{routine.rationale}</span>
          {routine.total > 0 && (
            <span className="today-total">
              Набор: <Money value={routine.total} />
            </span>
          )}
        </div>
      )}
    </div>
  );
}

function Days({ days }: { days: number[] }) {
  if (!days || days.length >= 7) return null;
  const on = new Set(days);
  return (
    <span className="diary-days" aria-label={`Дни: ${days.map((d) => DAY_LETTERS[d - 1]).join(", ")}`}>
      {DAY_LETTERS.map((l, i) => (
        <span key={l} className={on.has(i + 1) ? "on" : ""}>
          {l[0]}
        </span>
      ))}
    </span>
  );
}
