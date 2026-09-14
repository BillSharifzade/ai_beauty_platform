"use client";

import { useEffect, useState } from "react";
import { useParams } from "next/navigation";
import Link from "next/link";
import { api } from "@/lib/api";
import type { GuideMedia, GuideStep, ProductGuide } from "@/lib/types";
import { Button, EmptyState, Skeleton } from "@/components/ui";
import { ProductGuideView } from "@/components/ProductGuideView";

/**
 * The shop writes how to use one product: a title, a paragraph, numbered
 * steps, photos and a video — everything together. What is saved here is
 * what the chat's card, the basket and the tracker's step show, and what
 * the consultant reads as fact.
 */
export default function GuideEditorPage() {
  const params = useParams<{ id: string }>();
  const productId = Number(params.id);
  const [guide, setGuide] = useState<ProductGuide | null>(null);
  const [error, setError] = useState("");
  const [saving, setSaving] = useState(false);
  const [saved, setSaved] = useState("");
  const [uploading, setUploading] = useState(false);

  useEffect(() => {
    if (!Number.isFinite(productId)) return;
    api
      .productGuide(productId)
      .then(setGuide)
      .catch(() => setGuide({ title: "", body: "", steps: [], media: [] }));
  }, [productId]);

  if (error) return <EmptyState title="Не удалось" description={error} />;
  if (!guide) return <Skeleton height={200} />;

  const patch = (p: Partial<ProductGuide>) => setGuide({ ...guide, ...p });
  const setStep = (i: number, p: Partial<GuideStep>) =>
    patch({ steps: guide.steps.map((s, k) => (k === i ? { ...s, ...p } : s)) });
  const setMedia = (i: number, p: Partial<GuideMedia>) =>
    patch({ media: guide.media.map((m, k) => (k === i ? { ...m, ...p } : m)) });

  const save = async () => {
    setSaving(true);
    setSaved("");
    try {
      const g = await api.saveGuide(productId, guide);
      setGuide(g);
      setSaved("Сохранено");
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setSaving(false);
    }
  };

  const upload = async (files: FileList | null) => {
    if (!files || files.length === 0) return;
    setUploading(true);
    try {
      const added: GuideMedia[] = [];
      for (const f of Array.from(files)) {
        added.push(await api.uploadFile(f, "guide"));
      }
      patch({ media: [...guide.media, ...added] });
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setUploading(false);
    }
  };

  return (
    <div>
      <p>
        <Link href="/admin/catalogue" className="src-back">
          ← Каталог
        </Link>
      </p>
      <div className="an-section-head">
        <h2 className="an-h2">Как пользоваться — товар #{productId}</h2>
        <span className="an-muted">текст, шаги, фото и видео; показывается в чате, корзине и трекере</span>
      </div>

      <div className="guide-grid">
        <section className="panel">
          <div className="panel-head">
            <h3 className="panel-title">Гайд</h3>
            <span className="panel-hint">коротко и по делу: покупатель читает это перед нанесением</span>
          </div>
          <label className="field">
            <span className="field-label">Заголовок</span>
            <input className="field-input" value={guide.title} onChange={(e) => patch({ title: e.target.value })} placeholder="Например: Как наносить сыворотку" maxLength={120} />
          </label>
          <label className="field">
            <span className="field-label">Текст</span>
            <textarea
              className="field-textarea"
              rows={6}
              value={guide.body}
              onChange={(e) => patch({ body: e.target.value })}
              placeholder="Когда, сколько, на какую кожу, чего избегать…"
              maxLength={8000}
            />
          </label>

          <div className="panel-head">
            <h3 className="panel-title">Шаги</h3>
          </div>
          <ol className="guide-steps-edit">
            {guide.steps.map((st, i) => (
              <li key={i}>
                <input className="field-input" value={st.title} onChange={(e) => setStep(i, { title: e.target.value })} placeholder="Шаг коротко" maxLength={80} />
                <input className="field-input" value={st.text} onChange={(e) => setStep(i, { text: e.target.value })} placeholder="Что сделать" maxLength={300} />
                <Button size="sm" variant="ghost" onClick={() => patch({ steps: guide.steps.filter((_, k) => k !== i) })}>
                  ✕
                </Button>
              </li>
            ))}
          </ol>
          <Button size="sm" variant="secondary" onClick={() => patch({ steps: [...guide.steps, { title: "", text: "" }] })}>
            + Шаг
          </Button>

          <div className="panel-head">
            <h3 className="panel-title">Фото и видео</h3>
            <span className="panel-hint">jpeg, png, webp, mp4, webm, pdf — до 60 МБ</span>
          </div>
          <input type="file" multiple accept="image/*,video/mp4,video/webm,application/pdf" onChange={(e) => void upload(e.target.files)} disabled={uploading} />
          <ul className="guide-media-edit">
            {guide.media.map((m, i) => (
              <li key={m.url}>
                <span className="faint">{m.kind}</span>
                <input className="field-input" value={m.caption ?? ""} onChange={(e) => setMedia(i, { caption: e.target.value })} placeholder="Подпись" maxLength={120} />
                <Button size="sm" variant="ghost" onClick={() => patch({ media: guide.media.filter((_, k) => k !== i) })}>
                  ✕
                </Button>
              </li>
            ))}
          </ul>

          <div className="guide-foot">
            <Button variant="primary" onClick={() => void save()} disabled={saving}>
              Сохранить
            </Button>
            {saved && <span className="an-muted">{saved}</span>}
          </div>
        </section>

        <section className="panel">
          <div className="panel-head">
            <h3 className="panel-title">Как увидит покупатель</h3>
          </div>
          <ProductGuideView guide={guide} />
        </section>
      </div>
    </div>
  );
}
