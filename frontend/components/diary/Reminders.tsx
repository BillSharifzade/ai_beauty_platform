"use client";

import { useEffect, useState } from "react";
import { api, RequestError } from "@/lib/api";
import type { ReminderSettings } from "@/lib/types";
import { Button, Switch } from "@/components/ui";
import { disablePush, enablePush, pushActive, pushSupported } from "@/lib/push";

const HOURS = Array.from({ length: 24 }, (_, i) => String(i).padStart(2, "0"));
const MINUTES = ["00", "15", "30", "45"];

/**
 * A time as two lists, hours and minutes, always in the 24-hour form.
 *
 * The native time input draws itself in the browser's language, and in a
 * Russian interface a browser set to English printed «08:00 AM» and clipped
 * «06:00 P» in the SPF field. Two selects say the same thing the same way
 * everywhere and need no locale to be right.
 */
function TimeField({ value, label, onChange }: { value: string; label: string; onChange: (next: string) => void }) {
  const [h = "08", m = "00"] = (value || "08:00").split(":");
  const minutes = MINUTES.includes(m) ? MINUTES : [...MINUTES, m].sort();
  return (
    <span className="time-field" role="group" aria-label={label}>
      <select className="field-input" value={h} onChange={(e) => onChange(`${e.target.value}:${m}`)} aria-label={`${label}, часы`}>
        {HOURS.map((x) => (
          <option key={x} value={x}>
            {x}
          </option>
        ))}
      </select>
      <span aria-hidden="true">:</span>
      <select className="field-input" value={m} onChange={(e) => onChange(`${h}:${e.target.value}`)} aria-label={`${label}, минуты`}>
        {minutes.map((x) => (
          <option key={x} value={x}>
            {x}
          </option>
        ))}
      </select>
    </span>
  );
}

const INTERVALS = [
  { value: 90, label: "каждые 1,5 часа" },
  { value: 120, label: "каждые 2 часа" },
  { value: 180, label: "каждые 3 часа" },
];

/**
 * Reminders: when the tracker taps you on the shoulder.
 *
 * The switch asks the browser for permission and hands the server a
 * subscription; the times below are the person's own clock. A test button
 * sends one now, because a reminder that arrives tomorrow morning is a
 * reminder nobody believes in today.
 */
export function Reminders({ initial }: { initial: ReminderSettings | null }) {
  const [s, setS] = useState<ReminderSettings | null>(initial);
  const [active, setActive] = useState(false);
  const [busy, setBusy] = useState<"" | "push" | "save" | "test">("");
  const [error, setError] = useState("");
  const [note, setNote] = useState("");

  useEffect(() => {
    setS(initial);
  }, [initial]);

  useEffect(() => {
    void pushActive().then(setActive);
  }, []);

  if (!s) return null;

  const togglePush = async (next: boolean) => {
    setBusy("push");
    setError("");
    setNote("");
    try {
      if (next) {
        await enablePush();
        setActive(true);
        setNote("Уведомления включены в этом браузере.");
      } else {
        await disablePush();
        setActive(false);
        setNote("Уведомления выключены.");
      }
      setS(await api.reminders());
    } catch (err) {
      setError(err instanceof Error ? err.message : "Не получилось");
    } finally {
      setBusy("");
    }
  };

  const save = async () => {
    setBusy("save");
    setError("");
    setNote("");
    try {
      const { push_configured: _c, push_subscribed: _s, ...body } = s;
      setS(await api.saveReminders(body));
      setNote("Сохранено");
    } catch (err) {
      setError(err instanceof RequestError ? err.message : "Не удалось сохранить");
    } finally {
      setBusy("");
    }
  };

  const test = async () => {
    setBusy("test");
    setError("");
    setNote("");
    try {
      const { sent } = await api.pushTest();
      setNote(sent > 0 ? "Отправили — посмотрите уведомление." : "Подписок не найдено: включите уведомления выше.");
    } catch (err) {
      setError(err instanceof RequestError ? err.message : "Не удалось отправить");
    } finally {
      setBusy("");
    }
  };

  const supported = pushSupported();

  return (
    <div className="card reminders">
      <div className="reminders-row reminders-row--push">
        <Switch
          checked={active}
          disabled={busy !== "" || !supported || !s.push_configured}
          onChange={(next) => void togglePush(next)}
          label={active ? "Уведомления в этом браузере включены" : "Включить уведомления в этом браузере"}
        />
        {!supported && <span className="faint text-xs">Этот браузер не умеет показывать уведомления.</span>}
        {supported && !s.push_configured && <span className="faint text-xs">На сервере не настроены ключи уведомлений.</span>}
        {active && (
          <Button variant="ghost" size="sm" busy={busy === "test"} onClick={() => void test()}>
            Отправить проверочное
          </Button>
        )}
      </div>

      <div className="reminders-grid">
        <div className="field">
          <span className="field-label">Утренний уход</span>
          <TimeField label="Утренний уход" value={s.morning_at} onChange={(v) => setS({ ...s, morning_at: v })} />
        </div>
        <div className="field">
          <span className="field-label">Вечерний уход</span>
          <TimeField label="Вечерний уход" value={s.evening_at} onChange={(v) => setS({ ...s, evening_at: v })} />
        </div>
        <div className="field">
          <span className="field-label">Обновлять SPF</span>
          <div className="segmented">
            {INTERVALS.map((i) => (
              <button
                key={i.value}
                type="button"
                aria-pressed={s.spf_every_min === i.value}
                onClick={() => setS({ ...s, spf_every_min: i.value })}
              >
                {i.label}
              </button>
            ))}
          </div>
        </div>
        <div className="field">
          <span className="field-label">На улице с … до …</span>
          <div className="row">
            <TimeField label="На улице с" value={s.spf_from} onChange={(v) => setS({ ...s, spf_from: v })} />
            <TimeField label="На улице до" value={s.spf_to} onChange={(v) => setS({ ...s, spf_to: v })} />
          </div>
        </div>
      </div>

      <div className="row row-wrap" style={{ gap: "var(--space-5)" }}>
        <Switch checked={s.spf_enabled} onChange={(next) => setS({ ...s, spf_enabled: next })} label="Напоминать про SPF" />
        <Switch checked={s.enabled} onChange={(next) => setS({ ...s, enabled: next })} label="Напоминания включены" />
      </div>

      {error && (
        <p className="notice notice-danger" role="alert">
          {error}
        </p>
      )}

      <div className="diary-actions">
        <span className="muted text-sm">{note || "Время — по Душанбе."}</span>
        <Button variant="primary" size="sm" busy={busy === "save"} onClick={() => void save()}>
          Сохранить
        </Button>
      </div>
    </div>
  );
}
