"use client";

import Link from "next/link";
import { useCallback, useEffect, useState } from "react";
import { api, RequestError } from "@/lib/api";
import type { SetupStatus, SourceView } from "@/lib/types";
import { dateTime, num, numDate, pct } from "@/lib/format";
import { Badge, Button, EmptyState, SkeletonChart, SkeletonTiles } from "@/components/ui";
import { Kpi } from "@/components/charts/Kpi";
import { Explain } from "@/components/Explain";
import { SyncIcon } from "@/components/icons";

/**
 * The deployment, as a board.
 *
 * What is connected, how far the background passes have read the catalogue,
 * when each model last ran, which services have their keys. Read-only on
 * purpose: every button that changes one of these things lives on the page
 * that owns it — a shop's structure on the shop, a model's run in its
 * command — and a settings page that also loads catalogues is a page
 * somebody presses at the wrong moment.
 */
export default function SetupPage() {
  const [status, setStatus] = useState<SetupStatus | null>(null);
  const [sources, setSources] = useState<SourceView[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async () => {
    try {
      const [next, list] = await Promise.all([api.setupStatus(), api.listSources().catch(() => [] as SourceView[])]);
      setStatus(next);
      setSources(list);
      setError(null);
    } catch (err) {
      setError(err instanceof RequestError ? err.message : "Не удалось прочитать состояние");
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  if (error && !status) return <EmptyState title="Не удалось загрузить" description={error} />;

  const s = status;
  const share = (n: number) => (s && s.products > 0 ? (n / s.products) * 100 : 0);

  return (
    <div className="an page-in">
      <header className="admin-head">
        <div>
          <h1>Настройка</h1>
          <p>Состояние системы: что подключено, насколько прочитан каталог, когда считались модели и какие сервисы настроены.</p>
        </div>
        <div className="admin-head-actions">
          <Button variant="secondary" onClick={() => void load()}>
            <SyncIcon />
            Обновить
          </Button>
        </div>
      </header>

      {loading || !s ? (
        <>
          <SkeletonTiles />
          <SkeletonChart height={160} />
          <SkeletonChart height={200} />
        </>
      ) : (
        <>
          <section className="an-tiles stagger">
            <Kpi label="Сеть" value={s.tenant || "—"} hint={`валюта ${s.currency || "—"} · схема БД v${s.schema_version}`} />
            <Kpi
              label="Магазинов видно покупателям"
              value={num(s.sources_live)}
              unit={`из ${num(s.sources_live + s.sources_draft + s.sources_disabled)}`}
              hint={s.sources_draft > 0 ? `${num(s.sources_draft)} в черновике` : "черновиков нет"}
            />
            <Kpi label="Товаров в каталоге" value={num(s.products)} hint={`${num(s.in_stock)} в наличии`} />
            <Kpi
              label="История продаж"
              value={num(s.receipts)}
              unit="чеков"
              hint={s.receipts_from && s.receipts_to ? `${numDate(s.receipts_from)} — ${numDate(s.receipts_to)}` : "чеков пока нет"}
            />
          </section>

          <section className="panel">
            <div className="panel-head">
              <h2 className="panel-title">Каталог прочитан</h2>
              <span className="muted text-sm">воркер читает названия сам, раз в минуту</span>
            </div>
            <div className="meters">
              <Meter label="Структура" hint="вид товара, марка, признаки" value={s.structured} total={s.products} share={share(s.structured)} />
              <Meter label="Векторы для поиска" hint="семантический поиск по смыслу" value={s.embedded} total={s.products} share={share(s.embedded)} />
              <Meter label="Таджикский" hint="названия для ответов на таджикском" value={s.translated} total={s.products} share={share(s.translated)} />
              <Meter label="Фотографии" hint="карточки с картинкой" value={s.with_images} total={s.products} share={share(s.with_images)} />
            </div>
            <Explain title="Как ускорить и что это стоит">
              Разбор идёт через OpenAI: партия из 40 названий — один вызов модели плюс один на векторы. Это
              единственное место, где за товар платят; на запрос покупателя модель не зовут. Ускорить чтение
              конкретного магазина можно на его странице, вкладка «Структура». Повторное нажатие ничего не стоит:
              товар считается прочитанным, пока его название не изменилось.
            </Explain>
            {sources.length > 0 && (
              <div className="setup-links">
                {sources.map((src) => (
                  <Link key={src.id} className="an-chip" href={`/admin/sources/${src.id}#structure`}>
                    {src.name} · {num(src.products)}
                  </Link>
                ))}
              </div>
            )}
          </section>

          <section className="panel">
            <div className="panel-head">
              <h2 className="panel-title">Модели и проходы</h2>
              <span className="muted text-sm">числа считает код, не модель</span>
            </div>
            <ul className="passes">
              <Pass
                title="Прогноз спроса"
                detail={`${num(s.forecasts)} прогнозов по товарам`}
                at={s.forecast_at}
                href="/admin/dashboard"
                cmd="go run ./cmd/forecast -tenant hayat"
              />
              <Pass
                title="Автопилот уценки"
                detail={`${num(s.markdowns)} действующих уценок`}
                at={undefined}
                href="/admin/markdowns"
                cmd="go run ./cmd/markdown -tenant hayat"
              />
              <Pass
                title="Повторные покупки"
                detail={`${num(s.repeat_pairs)} пар покупатель–товар`}
                at={s.repeat_at}
                href="/admin/retention"
                cmd="go run ./cmd/repeat -tenant hayat"
              />
              <Pass
                title="Закупочный автопилот"
                detail={`${num(s.orders)} заявок, ${num(s.orders_sent)} отправлено`}
                at={undefined}
                href="/admin/orders"
                cmd="go run ./cmd/procure -tenant hayat"
              />
              <Pass
                title="Утренний отчёт"
                detail={`${num(s.digests)} отчётов`}
                at={s.digest_at}
                atLabel="последний за"
                href="/admin/reports"
              />
            </ul>
          </section>

          <div className="panel-grid">
            <section className="panel">
              <div className="panel-head">
                <h2 className="panel-title">Сервисы</h2>
              </div>
              <ul className="services">
                <li>
                  <span className={`service-dot ${s.llm_configured ? "is-ok" : "is-warn"}`} aria-hidden="true" />
                  <span className="service-text">
                    <strong>OpenAI</strong>
                    <span className="muted text-sm">{s.llm_configured ? `ключ настроен · ${s.llm_model || "модель по умолчанию"}` : "ключ не задан — ассистент не отвечает"}</span>
                  </span>
                  <Badge tone={s.llm_configured ? "ok" : "warn"}>{s.llm_configured ? "работает" : "не настроен"}</Badge>
                </li>
                <li>
                  <span className={`service-dot ${s.push_configured ? "is-ok" : "is-warn"}`} aria-hidden="true" />
                  <span className="service-text">
                    <strong>Уведомления (Web Push)</strong>
                    <span className="muted text-sm">
                      {s.push_configured ? `ключи VAPID есть · ${num(s.push_subscriptions)} подписок` : "ключей нет: go run ./cmd/vapid >> .env"}
                    </span>
                  </span>
                  <Badge tone={s.push_configured ? "ok" : "warn"}>{s.push_configured ? "работает" : "не настроен"}</Badge>
                </li>
                <li>
                  <span className="service-dot is-ok" aria-hidden="true" />
                  <span className="service-text">
                    <strong>Пользователи</strong>
                    <span className="muted text-sm">
                      {num(s.users)} аккаунтов · {num(s.admins)} с доступом в панель
                    </span>
                  </span>
                  <Link className="an-chip" href="/admin/users">
                    Открыть
                  </Link>
                </li>
              </ul>
            </section>

            <section className="panel">
              <div className="panel-head">
                <h2 className="panel-title">Откуда каталог</h2>
              </div>
              <p className="panel-hint">
                Товары — реальный каталог hbshop.tj, четыре магазина сети. История продаж — смоделирована под эти
                товары, потому что магазин публикует остатки, но не чеки. Загрузка и модели запускаются командами
                с сервера; страница только показывает, что получилось.
              </p>
              <Explain title="Команды загрузки">
                <pre className="setup-cmd">
{`go run ./cmd/hbshop -out data/hbshop
go run ./cmd/synth -catalogue data/hbshop -months 25 -seed 42
go run ./cmd/forecast  -tenant hayat
go run ./cmd/markdown  -tenant hayat
go run ./cmd/procure   -tenant hayat
go run ./cmd/repeat    -tenant hayat`}
                </pre>
              </Explain>
            </section>
          </div>
        </>
      )}
    </div>
  );
}

function Meter({ label, hint, value, total, share }: { label: string; hint: string; value: number; total: number; share: number }) {
  const tone = share >= 95 ? "is-ok" : share >= 50 ? "is-mid" : "is-low";
  return (
    <div className="meter">
      <div className="meter-head">
        <span className="meter-label">
          <strong>{label}</strong>
          <span className="muted text-xs">{hint}</span>
        </span>
        <span className="meter-value tabular">
          {pct(share)} <span className="muted text-xs">· {num(value)} из {num(total)}</span>
        </span>
      </div>
      <div className="meter-bar" role="progressbar" aria-valuenow={Math.round(share)} aria-valuemin={0} aria-valuemax={100} aria-label={label}>
        <span className={`meter-fill ${tone}`} style={{ width: `${Math.min(100, share)}%` }} />
      </div>
    </div>
  );
}

function Pass({
  title,
  detail,
  at,
  atLabel = "считалось",
  href,
  cmd,
}: {
  title: string;
  detail: string;
  at?: string;
  atLabel?: string;
  href: string;
  cmd?: string;
}) {
  const ageH = at ? (Date.now() - new Date(at).getTime()) / 36e5 : null;
  const tone = ageH === null ? "" : ageH < 36 ? "is-ok" : ageH < 24 * 7 ? "is-warn" : "is-danger";
  return (
    <li className="pass">
      <span className={`service-dot ${tone || "is-neutral"}`} aria-hidden="true" />
      <span className="pass-text">
        <strong>{title}</strong>
        <span className="muted text-sm">{detail}</span>
      </span>
      <span className="pass-when tabular">
        {at ? (
          <>
            {atLabel} {dateTime(at)}
          </>
        ) : (
          <span className="muted">{cmd ? "по команде" : "—"}</span>
        )}
        {cmd && <code className="pass-cmd">{cmd}</code>}
      </span>
      <Link className="an-chip" href={href}>
        Открыть
      </Link>
    </li>
  );
}
