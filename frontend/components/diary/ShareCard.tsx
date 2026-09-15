"use client";

import { useEffect, useRef, useState } from "react";
import type { SkinTrend, Streak } from "@/lib/types";
import { Button, Dialog } from "@/components/ui";
import { ShareIcon } from "@/components/icons";
import { plural } from "@/lib/format";
import { BRAND_CAPS, HASHTAG } from "@/lib/brand";

/** The hashtag as it goes on every card. */
export { HASHTAG } from "@/lib/brand";

const AXIS_LABEL: Record<string, string> = {
  hydration: "Увлажнённость",
  oiliness: "Жирность",
  irritation: "Раздражение",
  breakouts: "Высыпания",
  overall: "В целом",
};

const WEEKDAYS = ["Пн", "Вт", "Ср", "Чт", "Пт", "Сб", "Вс"];

/**
 * The share card: six weeks of care as a picture, with the shop's hashtag.
 *
 * Drawn on a canvas rather than screenshotted. The page is the person's
 * diary; the card is the part of it they chose to show — the streak, the
 * calendar, the fortnight's comparison — and nothing they did not: no
 * entries, no notes, no profile. A trend's direction is the backend's
 * sentence verbatim («выше, чем в прошлый период»); the card does not say
 * «лучше» either. Always light, always the brand colour: a post looks the same
 * whatever theme the phone is in.
 */
export function ShareCard({ streak, trends }: { streak: Streak | null; trends: SkinTrend[] | null }) {
  const [open, setOpen] = useState(false);
  return (
    <>
      <Button variant="ghost" size="sm" disabled={!streak} onClick={() => setOpen(true)}>
        <ShareIcon />
        Поделиться
      </Button>
      {open && streak && <ShareDialog streak={streak} trends={trends ?? []} onClose={() => setOpen(false)} />}
    </>
  );
}

function ShareDialog({ streak, trends, onClose }: { streak: Streak; trends: SkinTrend[]; onClose: () => void }) {
  const canvas = useRef<HTMLCanvasElement>(null);
  const [blob, setBlob] = useState<Blob | null>(null);
  const [url, setUrl] = useState("");
  const [copied, setCopied] = useState(false);
  const [status, setStatus] = useState("");

  useEffect(() => {
    let gone = false;
    let objectUrl = "";
    const render = async () => {
      try {
        await document.fonts?.ready;
      } catch {
        // Fonts or no fonts, the card is drawn.
      }
      // The canvas can arrive a frame after this effect: it lives inside a
      // dialog that mounts through a portal. A few frames of patience, then
      // give up quietly rather than draw into nothing.
      let c = canvas.current;
      for (let i = 0; !c && i < 10; i++) {
        await new Promise<void>((r) => requestAnimationFrame(() => r()));
        c = canvas.current;
      }
      if (!c || gone) return;
      draw(c, streak, trends);
      c.toBlob((b) => {
        if (!b || gone) return;
        objectUrl = URL.createObjectURL(b);
        setBlob(b);
        setUrl(objectUrl);
      }, "image/png");
    };
    void render();
    return () => {
      gone = true;
      if (objectUrl) URL.revokeObjectURL(objectUrl);
    };
  }, [streak, trends]);

  const caption = `${streak.current} ${plural(streak.current, "день", "дня", "дней")} ухода подряд ${HASHTAG}`;
  const canShare = typeof navigator !== "undefined" && typeof navigator.share === "function";

  const download = () => {
    if (!url) return;
    const a = document.createElement("a");
    a.href = url;
    a.download = "lumi-tracker.png";
    a.click();
    setStatus("Картинка сохранена — осталось выложить");
  };

  const share = async () => {
    if (!blob) return;
    const file = new File([blob], "lumi-tracker.png", { type: "image/png" });
    try {
      if (navigator.canShare?.({ files: [file] })) {
        await navigator.share({ files: [file], text: caption });
        setStatus("Отправлено");
        return;
      }
      if (canShare) {
        await navigator.share({ text: caption });
        setStatus("Отправлено");
        return;
      }
    } catch (err) {
      if (err instanceof DOMException && err.name === "AbortError") return;
    }
    download();
  };

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(caption);
      setCopied(true);
      setTimeout(() => setCopied(false), 1500);
    } catch {
      // Clipboard is a convenience; the hashtag is on the picture anyway.
    }
  };

  return (
    <Dialog
      title="Поделиться результатом"
      onClose={onClose}
      footer={
        <div className="share-actions">
          <span className="share-status" aria-live="polite">
            {status}
          </span>
          <Button variant="ghost" size="sm" onClick={() => void copy()}>
            {copied ? "Скопировано" : "Скопировать подпись"}
          </Button>
          {canShare ? (
            <>
              <Button variant="secondary" size="sm" disabled={!url} onClick={download}>
                Сохранить
              </Button>
              <Button variant="primary" size="sm" disabled={!blob} onClick={() => void share()}>
                <ShareIcon />
                Поделиться
              </Button>
            </>
          ) : (
            <Button variant="primary" size="sm" disabled={!url} onClick={download}>
              Сохранить картинку
            </Button>
          )}
        </div>
      }
    >
      <div className="share-stack">
        <p className="share-note">
          На карточке — серия и календарь ухода за шесть недель, без записей дневника. Хэштег магазина
          уже на ней; подпись для поста можно скопировать.
        </p>
        <div className="share-preview">
          <canvas ref={canvas} width={1080} height={1350} aria-label="Карточка для соцсетей" />
        </div>
      </div>
    </Dialog>
  );
}

/* ---- Drawing -------------------------------------------------------------- */

function draw(c: HTMLCanvasElement, streak: Streak, trends: SkinTrend[]) {
  const ctx = c.getContext("2d");
  if (!ctx) return;
  const W = c.width;
  const H = c.height;

  // The light palette, by value: a canvas cannot read a CSS variable, and
  // the card is light in both themes on purpose.
  const brand = "#c8197c";
  const ink = "#0b0b0d";
  const muted = "#5c5c66";
  const faint = "#8c8c96";
  const soft = "#fbe4ef";
  const grey = "#f2f2f4";
  const display = fontFamily("--font-display", "Inter, system-ui, sans-serif");
  const sans = fontFamily("--font-sans", "Inter, system-ui, sans-serif");

  ctx.fillStyle = "#ffffff";
  ctx.fillRect(0, 0, W, H);

  // Head: the wordmark and what this is.
  ctx.fillStyle = brand;
  ctx.font = `600 30px ${display}`;
  ctx.letterSpacing = "6px";
  ctx.fillText(BRAND_CAPS, 80, 112);
  ctx.letterSpacing = "0px";
  ctx.fillStyle = faint;
  ctx.font = `400 28px ${sans}`;
  ctx.textAlign = "right";
  ctx.fillText("Бьюти-трекер", W - 80, 112);
  ctx.textAlign = "left";

  // The number a person keeps a tracker for.
  const n = String(streak.current);
  ctx.fillStyle = ink;
  ctx.font = `300 250px ${display}`;
  ctx.letterSpacing = "-10px";
  ctx.fillText(n, 70, 380);
  const numWidth = ctx.measureText(n).width;
  ctx.letterSpacing = "0px";
  ctx.font = `500 46px ${display}`;
  ctx.fillText(`${plural(streak.current, "день", "дня", "дней")} ухода подряд`, 70 + numWidth + 34, 380);

  const full = streak.days.filter((d) => d.complete).length;
  ctx.fillStyle = muted;
  ctx.font = `400 30px ${sans}`;
  ctx.fillText(
    `лучшая серия ${streak.best} ${plural(streak.best, "день", "дня", "дней")} · за шесть недель ${full} ${plural(full, "день", "дня", "дней")} полного ухода`,
    80,
    446,
  );

  // The calendar: seven columns, the weeks as rows, Monday first.
  const gx = 80;
  const gy = 526;
  const gap = 10;
  const cell = (W - 160 - gap * 6) / 7;
  const cellH = 62;
  ctx.font = `500 24px ${sans}`;
  ctx.fillStyle = faint;
  ctx.textAlign = "center";
  WEEKDAYS.forEach((w, i) => ctx.fillText(w, gx + i * (cell + gap) + cell / 2, gy));
  const first = streak.days[0];
  const offset = first ? (new Date(`${first.day}T12:00:00`).getDay() + 6) % 7 : 0;
  let rows = 0;
  streak.days.forEach((d, i) => {
    const idx = i + offset;
    const col = idx % 7;
    const row = Math.floor(idx / 7);
    rows = Math.max(rows, row + 1);
    const x = gx + col * (cell + gap);
    const y = gy + 20 + row * (cellH + gap);
    const any = d.morning > 0 || d.evening > 0;
    ctx.fillStyle = d.complete ? brand : any ? soft : grey;
    roundRect(ctx, x, y, cell, cellH, 12);
    ctx.fill();
    if (d.day === streak.today) {
      ctx.strokeStyle = brand;
      ctx.lineWidth = 4;
      roundRect(ctx, x + 2, y + 2, cell - 4, cellH - 4, 10);
      ctx.stroke();
    }
    ctx.fillStyle = d.complete ? "#ffffff" : any ? ink : faint;
    ctx.font = `500 24px ${sans}`;
    ctx.fillText(String(new Date(`${d.day}T12:00:00`).getDate()), x + cell / 2, y + cellH / 2 + 9);
  });
  ctx.textAlign = "left";
  let y = gy + 20 + rows * (cellH + gap) + 56;

  // The fortnight, only where the backend calls the movement meaningful.
  const meaningful = trends.filter((t) => t.meaningful).slice(0, 3);
  if (meaningful.length > 0 && y < H - 260) {
    ctx.fillStyle = faint;
    ctx.font = `500 24px ${sans}`;
    ctx.letterSpacing = "3px";
    ctx.fillText("ДВЕ НЕДЕЛИ ПРОТИВ ДВУХ ПРЕДЫДУЩИХ", 80, y);
    ctx.letterSpacing = "0px";
    y += 46;
    for (const t of meaningful) {
      ctx.fillStyle = ink;
      ctx.font = `500 32px ${display}`;
      ctx.fillText(`${AXIS_LABEL[t.axis] ?? t.axis} ${t.recent.toFixed(1)}`, 80, y);
      const w = ctx.measureText(`${AXIS_LABEL[t.axis] ?? t.axis} ${t.recent.toFixed(1)}`).width;
      ctx.fillStyle = muted;
      ctx.font = `400 28px ${sans}`;
      ctx.fillText(`— ${t.direction}`, 80 + w + 16, y);
      y += 44;
    }
  }

  // Foot: the hashtag, big, and the mark.
  ctx.fillStyle = brand;
  ctx.font = `600 56px ${display}`;
  ctx.fillText(HASHTAG, 80, H - 72);
  drawMark(ctx, W - 80 - 72, H - 72 - 60, 72, brand);
}

/** The mark, as components/Brand.tsx draws it: the L and the light in its crook. */
function drawMark(ctx: CanvasRenderingContext2D, x: number, y: number, size: number, brand: string) {
  const k = size / 64;
  ctx.save();
  ctx.translate(x, y);
  ctx.scale(k, k);
  ctx.fillStyle = brand;
  ctx.beginPath();
  ctx.roundRect(0, 0, 64, 64, 18);
  ctx.fill();
  ctx.strokeStyle = "#ffffff";
  ctx.lineWidth = 7;
  ctx.lineCap = "round";
  ctx.lineJoin = "round";
  ctx.beginPath();
  ctx.moveTo(22, 17);
  ctx.lineTo(22, 42);
  ctx.arcTo(22, 47, 27, 47, 5);
  ctx.lineTo(44, 47);
  ctx.stroke();
  ctx.fillStyle = "#ffffff";
  ctx.beginPath();
  ctx.arc(40, 28, 5.5, 0, Math.PI * 2);
  ctx.fill();
  ctx.restore();
}

/** The page's font, by CSS variable, with a fallback the canvas can always use. */
function fontFamily(variable: string, fallback: string): string {
  try {
    const v = getComputedStyle(document.documentElement).getPropertyValue(variable).trim();
    return v ? `${v}, ${fallback}` : fallback;
  } catch {
    return fallback;
  }
}

function roundRect(ctx: CanvasRenderingContext2D, x: number, y: number, w: number, h: number, r: number) {
  const rr = Math.min(r, w / 2, h / 2);
  ctx.beginPath();
  ctx.moveTo(x + rr, y);
  ctx.lineTo(x + w - rr, y);
  ctx.arcTo(x + w, y, x + w, y + rr, rr);
  ctx.lineTo(x + w, y + h - rr);
  ctx.arcTo(x + w, y + h, x + w - rr, y + h, rr);
  ctx.lineTo(x + rr, y + h);
  ctx.arcTo(x, y + h, x, y + h - rr, rr);
  ctx.lineTo(x, y + rr);
  ctx.arcTo(x, y, x + rr, y, rr);
  ctx.closePath();
}
