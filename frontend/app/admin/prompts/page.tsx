"use client";

import { useEffect, useMemo, useState } from "react";
import { api } from "@/lib/api";
import type { PromptMiss, PromptStat } from "@/lib/types";
import { EmptyState, SkeletonTable, TextInput } from "@/components/ui";
import { Explain } from "@/components/Explain";

/**
 * Что спрашивают ассистента — и чего не нашлось.
 *
 * Two lists, one page. The first is demand for the assistant as people
 * phrase it, and it feeds the chips under an empty chat. The second is the
 * honest complement: requests the shelf could not answer, which is a list
 * of things to stock rather than a list of failures. Four tiles on top say
 * how much of the month each list is.
 */
export default function PromptsPage() {
  const [top, setTop] = useState<PromptStat[] | null>(null);
  const [misses, setMisses] = useState<PromptMiss[] | null>(null);
  const [error, setError] = useState("");
  const [filter, setFilter] = useState("");

  useEffect(() => {
    Promise.all([api.adminPrompts(), api.promptMisses()])
      .then(([t, m]) => {
        setTop(t);
        setMisses(m);
      })
      .catch((err: Error) => setError(err.message));
  }, []);

  const q = filter.trim().toLowerCase();
  const topShown = useMemo(() => (top ?? []).filter((p) => !q || p.text.toLowerCase().includes(q)), [top, q]);
  const missShown = useMemo(() => (misses ?? []).filter((m) => !q || m.prompt.toLowerCase().includes(q)), [misses, q]);

  const asked = (top ?? []).reduce((s, p) => s + p.hits, 0);
  const missed = (misses ?? []).reduce((s, m) => s + m.hits, 0);
  const share = asked + missed > 0 ? Math.round((missed / (asked + missed)) * 100) : 0;
  const topMax = Math.max(1, ...topShown.map((p) => p.hits));
  const missMax = Math.max(1, ...missShown.map((m) => m.hits));

  if (error) return <EmptyState title="Не удалось загрузить" description={error} />;

  return (
    <div className="stack stack-lg">
      <div className="an-section-head">
        <h2 className="an-h2">Что спрашивают</h2>
        <span className="an-muted">запросы покупателей за 30 дней и то, чего полка не смогла ответить</span>
      </div>

      <div className="an-tiles">
        <Tile value={top ? String(asked) : "…"} label="запросов за 30 дней" hint="сообщений покупателей, похожие фразы сложены" />
        <Tile value={top ? String(top.length) : "…"} label="разных формулировок" hint="три самых частых — подсказки под пустым чатом" />
        <Tile value={misses ? String(missed) : "…"} label="раз не нашлось" hint="ассистент честно ответил «не нашлось»" tone={missed > 0 ? "warn" : undefined} />
        <Tile value={top && misses ? `${share}%` : "…"} label="доля промахов" hint="от всех запросов месяца" tone={share >= 15 ? "warn" : undefined} />
      </div>

      <div className="row row-between row-wrap">
        <div className="prompts-filter">
          <TextInput value={filter} placeholder="Найти запрос…" aria-label="Найти запрос" onChange={(e) => setFilter(e.target.value)} />
        </div>
        <Explain title="Как считается">
          Считается по сообщениям покупателей, одинаковые фразы складываются. Подсказки в чате берут отсюда три самых частых,
          по одной на смысл, и добавляют три личных — по профилю кожи, покупкам и погоде. «Не нашлось» — запросы, на которые
          ассистент ответил честным отказом или не смог собрать список: это заявки на ассортимент, а не ошибки чата.
        </Explain>
      </div>

      <div className="prompts-grid">
        <section className="panel">
          <div className="panel-head">
            <h3 className="panel-title">Частые запросы</h3>
            <span className="panel-hint">{top ? `${topShown.length} из ${top.length}` : ""}</span>
          </div>
          {top === null ? (
            <SkeletonTable rows={8} />
          ) : topShown.length === 0 ? (
            <EmptyState title={q ? "Ничего не нашлось" : "Пока пусто"} description={q ? "Попробуйте другое слово." : "Запросов за 30 дней ещё нет."} />
          ) : (
            <ol className="prompt-list">
              {topShown.map((p, i) => (
                <li className="prompt-row" key={p.text}>
                  <span className="prompt-rank">{i + 1}</span>
                  <span className="prompt-text">
                    <span>{p.text}</span>
                    <span className="prompt-bar" aria-hidden="true">
                      <i style={{ width: `${Math.max(2, (p.hits / topMax) * 100)}%` }} />
                    </span>
                  </span>
                  <span className="prompt-num">
                    {p.hits}
                    {i < 3 && !q && <small>в подсказках</small>}
                  </span>
                </li>
              ))}
            </ol>
          )}
        </section>

        <section className="panel">
          <div className="panel-head">
            <h3 className="panel-title">Чего не нашлось</h3>
            <span className="panel-hint">заявки на ассортимент</span>
          </div>
          {misses === null ? (
            <SkeletonTable rows={6} />
          ) : missShown.length === 0 ? (
            <EmptyState title={q ? "Ничего не нашлось" : "Всё нашлось"} description={q ? "Попробуйте другое слово." : "За период промахов не было."} />
          ) : (
            <ol className="prompt-list">
              {missShown.map((m, i) => (
                <li className="prompt-row" key={m.prompt}>
                  <span className="prompt-rank">{i + 1}</span>
                  <span className="prompt-text">
                    <span>{m.prompt}</span>
                    <span className="prompt-bar prompt-bar--miss" aria-hidden="true">
                      <i style={{ width: `${Math.max(2, (m.hits / missMax) * 100)}%` }} />
                    </span>
                  </span>
                  <span className="prompt-num">
                    {m.hits}
                    {m.last_seen_at && <small>{new Date(m.last_seen_at).toLocaleDateString("ru-RU", { day: "numeric", month: "short" })}</small>}
                  </span>
                </li>
              ))}
            </ol>
          )}
        </section>
      </div>
    </div>
  );
}

function Tile({ value, label, hint, tone }: { value: string; label: string; hint?: string; tone?: "warn" }) {
  return (
    <div className="an-tile">
      <span className="an-tile-value" style={tone === "warn" ? { color: "var(--warn)" } : undefined}>
        {value}
      </span>
      <span className="an-tile-label">{label}</span>
      {hint && <span className="an-muted text-xs">{hint}</span>}
    </div>
  );
}
