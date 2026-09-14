"use client";

import { useEffect, useRef, useState } from "react";
import { api, RequestError } from "@/lib/api";
import type { SkinPhoto } from "@/lib/types";
import { Button, Skeleton } from "@/components/ui";

const LABELS: Record<SkinPhoto["label"], string> = { checkin: "день", before: "до", after: "после" };

/**
 * Photos in the diary — private to the person, served only to them.
 *
 * Two uses: a check-in shot on an ordinary day, and a «до/после» pair for
 * the progress screen. The light guide is short and repeated on purpose:
 * two photos under different lamps prove nothing.
 */
export function PhotosPanel({ date }: { date: string }) {
  const [items, setItems] = useState<SkinPhoto[] | null>(null);
  const [label, setLabel] = useState<SkinPhoto["label"]>("checkin");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const input = useRef<HTMLInputElement>(null);

  const load = () => api.photos().then(setItems).catch(() => setItems([]));
  useEffect(() => {
    void load();
  }, []);

  const pick = async (file: File | undefined) => {
    if (!file) return;
    setBusy(true);
    setError("");
    try {
      await api.addPhoto(file, date, label);
      await load();
    } catch (err) {
      setError(err instanceof RequestError ? err.message : "Не удалось загрузить");
    } finally {
      setBusy(false);
      if (input.current) input.current.value = "";
    }
  };

  const before = items?.filter((p) => p.label === "before") ?? [];
  const after = items?.filter((p) => p.label === "after") ?? [];

  return (
    <div className="card photos">
      <div className="photos-guide">
        <strong>Свет одинаковый — иначе сравнивать нечего</strong>
        <span className="muted text-sm">
          Днём у окна, без вспышки и фильтров, лицо без макияжа, камера на уровне глаз, то же расстояние. Снимайте «до» и «после» в одно и то же время дня.
        </span>
      </div>
      <div className="photos-add">
        <div className="segmented segmented--sm" role="radiogroup" aria-label="Что это за фото">
          {(["checkin", "before", "after"] as const).map((l) => (
            <button key={l} type="button" role="radio" aria-checked={label === l} onClick={() => setLabel(l)}>
              {LABELS[l]}
            </button>
          ))}
        </div>
        <input ref={input} type="file" accept="image/jpeg,image/png,image/webp" capture="user" hidden onChange={(e) => void pick(e.target.files?.[0])} />
        <Button size="sm" variant="secondary" busy={busy} onClick={() => input.current?.click()}>
          Добавить фото за {new Date(`${date}T12:00:00`).toLocaleDateString("ru-RU", { day: "numeric", month: "short" })}
        </Button>
        <span className="faint text-xs">видите только вы; удалить можно в любой момент</span>
      </div>
      {error && <p className="notice notice-danger">{error}</p>}
      {items === null ? (
        <Skeleton height="6rem" />
      ) : (
        <>
          {(before.length > 0 || after.length > 0) && (
            <div className="photos-pair">
              <PhotoSlot title="До" photo={before[0]} onDelete={load} />
              <PhotoSlot title="После" photo={after[0]} onDelete={load} />
            </div>
          )}
          {items.filter((p) => p.label === "checkin").length > 0 && (
            <ul className="photos-grid">
              {items
                .filter((p) => p.label === "checkin")
                .map((p) => (
                  <li key={p.id}>
                    <img src={`/api${p.url}`} alt={`Фото ${p.taken_on}`} loading="lazy" />
                    <span className="faint text-xs">{new Date(`${p.taken_on}T12:00:00`).toLocaleDateString("ru-RU", { day: "numeric", month: "short" })}</span>
                    <button type="button" className="photos-del" aria-label="Удалить фото" onClick={() => void api.deletePhoto(p.id).then(load)}>
                      ×
                    </button>
                  </li>
                ))}
            </ul>
          )}
          {items.length === 0 && <p className="faint text-sm">Фотографий пока нет.</p>}
        </>
      )}
    </div>
  );
}

function PhotoSlot({ title, photo, onDelete }: { title: string; photo?: SkinPhoto; onDelete: () => void }) {
  return (
    <div className="photos-slot">
      <span className="label">{title}</span>
      {photo ? (
        <>
          <img src={`/api${photo.url}`} alt={title} />
          <span className="faint text-xs">{new Date(`${photo.taken_on}T12:00:00`).toLocaleDateString("ru-RU", { day: "numeric", month: "long" })}</span>
          <button type="button" className="photos-del" aria-label="Удалить" onClick={() => void api.deletePhoto(photo.id).then(onDelete)}>
            ×
          </button>
        </>
      ) : (
        <span className="photos-empty">нет фото</span>
      )}
    </div>
  );
}
