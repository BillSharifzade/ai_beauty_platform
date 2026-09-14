"use client";

import type { ProductGuide } from "@/lib/types";

/**
 * «Как пользоваться», as the shop wrote it: a title, a paragraph, numbered
 * steps, photos and a video. The same block on the product in the chat, in
 * the basket and on its step in the tracker.
 */
export function ProductGuideView({ guide, compact = false }: { guide: ProductGuide; compact?: boolean }) {
  const media = guide.media ?? [];
  const steps = guide.steps ?? [];
  return (
    <div className={compact ? "pguide pguide--compact" : "pguide"}>
      {guide.title && <h4 className="pguide-title">{guide.title}</h4>}
      {guide.body && <p className="pguide-body">{guide.body}</p>}
      {steps.length > 0 && (
        <ol className="pguide-steps">
          {steps.map((st, i) => (
            <li key={i}>
              {st.title && <strong>{st.title}</strong>}
              {st.title && st.text ? " — " : ""}
              {st.text}
            </li>
          ))}
        </ol>
      )}
      {media.length > 0 && (
        <div className="pguide-media">
          {media.map((m) => (
            <figure key={m.url} className="pguide-figure">
              {m.kind === "video" ? (
                <video src={apiUrl(m.url)} controls playsInline preload="metadata" />
              ) : m.kind === "pdf" ? (
                <a href={apiUrl(m.url)} target="_blank" rel="noreferrer">
                  Открыть PDF
                </a>
              ) : (
                <img src={apiUrl(m.url)} alt={m.caption ?? ""} loading="lazy" />
              )}
              {m.caption && <figcaption>{m.caption}</figcaption>}
            </figure>
          ))}
        </div>
      )}
    </div>
  );
}

/** Files are served by the API, which may live on another origin than the page. */
export function apiUrl(path: string): string {
  if (/^https?:\/\//.test(path)) return path;
  return "/api" + path;
}
