"use client";

import { useState } from "react";

import type { SkinContext } from "@/lib/types";

/**
 * The top of «Сегодня»: a greeting, the date, and the sky over the shop.
 *
 * The greeting is the one line on the page that is about the person and not
 * the products; it is allowed to be warm. The weather is chips, not a
 * widget: temperature, sky, humidity and a small UV bar, because the UV
 * number is the only one that changes what goes on the face today.
 */
const UV_LABEL: Record<string, string> = {
  low: "низкий",
  moderate: "умеренный",
  high: "высокий",
  very_high: "очень высокий",
  extreme: "экстремальный",
};

export function Hero({
  name,
  context,
  onLocate,
}: {
  name: string;
  context: SkinContext | null;
  onLocate?: (loc: { lat: number; lon: number }) => void;
}) {
  const [locating, setLocating] = useState(false);
  const locate = () => {
    if (!navigator.geolocation || !onLocate) return;
    setLocating(true);
    navigator.geolocation.getCurrentPosition(
      (pos) => {
        const loc = { lat: Math.round(pos.coords.latitude * 100) / 100, lon: Math.round(pos.coords.longitude * 100) / 100 };
        try {
          localStorage.setItem("lumi-loc", JSON.stringify(loc));
        } catch {}
        onLocate(loc);
        setLocating(false);
      },
      () => setLocating(false),
      { maximumAge: 600000, timeout: 8000 },
    );
  };
  const now = new Date();
  const hour = now.getHours();
  const greeting = hour < 5 ? "Доброй ночи" : hour < 12 ? "Доброе утро" : hour < 18 ? "Добрый день" : "Добрый вечер";
  const first = name.trim().split(/\s+/)[0] ?? "";
  const date = now.toLocaleDateString("ru-RU", { weekday: "long", day: "numeric", month: "long" });
  const w = context?.weather;
  const uv = w ? Math.max(0, Math.min(11, w.uv_max)) : 0;

  return (
    <header className="tr-hero">
      <h1 className="tr-hero-greeting">
        {greeting}
        {first && /\D/.test(first) ? `, ${first}` : ""}
      </h1>
      <p className="tr-hero-date">{date[0]?.toUpperCase() + date.slice(1)}</p>
      <div className="tr-hero-weather" aria-label="Погода">
        {w ? (
          <>
            <span className="tr-chip">
              <strong>{Math.round(w.temp_c)}°</strong> {w.text} · {w.place}
            </span>
            <span className="tr-chip">влажность {Math.round(w.humidity)}%</span>
            <span className="tr-chip tr-uv" title={w.uv_advice ?? `УФ-индекс до ${Math.round(w.uv_max)}`}>
              УФ {Math.round(w.uv_max)}
              {w.uv_level && <span className="tr-uv-level"> · {UV_LABEL[w.uv_level] ?? w.uv_level}</span>}
              {w.uv_hours && w.uv_max >= 3 && <span className="tr-uv-hours"> · {w.uv_hours}</span>}
              <span className="tr-uv-bar" aria-hidden="true">
                <span className={`tr-uv-fill ${uv >= 8 ? "is-very-high" : uv >= 6 ? "is-high" : uv >= 3 ? "is-mid" : ""}`} style={{ width: `${(uv / 11) * 100}%` }} />
              </span>
            </span>
            {w.stale && <span className="tr-chip muted" title="Свежие данные недоступны, показаны последние">данные {new Date(w.fetched_at).toLocaleTimeString("ru-RU", { hour: "2-digit", minute: "2-digit" })}</span>}
            {onLocate && (
              <button type="button" className="tr-chip tr-chip-btn" onClick={locate} disabled={locating} title="Погода и УФ для вашего места, с вашего согласия">
                {locating ? "…" : "Моё место"}
              </button>
            )}
          </>
        ) : (
          <span className="tr-chip muted">{context ? "погода недоступна" : "…"}</span>
        )}
      </div>
    </header>
  );
}
