"use client";

import Link from "next/link";
import { useCallback, useEffect, useState, type ReactNode } from "react";
import { api, RequestError } from "@/lib/api";
import type {
  Check,
  ReminderSettings,
  Routine,
  RoutineTime,
  SkinContext,
  SkinEntry,
  SkinProfile,
  SkinTrend,
  Streak,
  User,
} from "@/lib/types";
import { Brand } from "@/components/Brand";
import { Explain } from "@/components/Explain";
import { Button } from "@/components/ui";
import { ChatIcon, LogoutIcon } from "@/components/icons";
import { plural } from "@/lib/format";
import { EntryForm } from "./EntryForm";
import { DiaryCalendar, isoDate } from "./DiaryCalendar";
import { Trends } from "./Trends";
import { MyProducts } from "./MyProducts";
import { LifecycleBanner } from "@/components/LifecycleBanner";
import { ClientMemory } from "@/components/ClientMemory";
import { ProgressPanel } from "./ProgressPanel";
import { ProfileForm } from "./ProfileForm";
import { ThemeToggle } from "@/components/ThemeToggle";
import { Today } from "./Today";
import { CompatChecker } from "./CompatChecker";
import { Reminders } from "./Reminders";
import { DayRhythm } from "./DayRhythm";
import { ShareCard } from "./ShareCard";
import { Refresh } from "./Refresh";
import { Hero } from "./Hero";
import { QuickCheck } from "./QuickCheck";
import { StreakMini } from "./StreakMini";
import { TabBar, isTrackerTab, type TrackerTab } from "./TabBar";
import GlassSurface from "@/components/ui/GlassSurface";
import { PhotosPanel } from "./Photos";
import { FamilyPanel } from "./Family";
import { ChallengesPanel, CorrelationsPanel, CostPanel, GlossaryPanel, TimelinePanel } from "./Insights";
import { ExportButton } from "@/components/ExportButton";
import { reportVitals } from "@/lib/vitals";
import { BRAND, REFRESH } from "@/lib/brand";

/**
 * The beauty tracker: four screens under one bar.
 *
 * «Сегодня» is the day — the checklist, what the weather and the day's
 * rhythm say about it, one tap for the diary, the streak. «Дневник» is the
 * skin over time. «Средства» is about the jars: what goes together, and
 * the empties going back to the shop. «Профиль» is who the plan is built
 * for, and when to be reminded. On a phone the bar is at the bottom, where
 * the thumb is; on a desktop it is in the top bar. Every section loads on
 * its own and fails on its own.
 */
export function Diary({ user }: { user: User }) {
  const today = isoDate(new Date());

  const [screen, setScreen] = useState<TrackerTab>("today");
  const [context, setContext] = useState<SkinContext | null>(null);
  const [entries, setEntries] = useState<SkinEntry[] | null>(null);
  const [trends, setTrends] = useState<SkinTrend[] | null>(null);
  const [profile, setProfile] = useState<SkinProfile | null>(null);
  const [streak, setStreak] = useState<Streak | null>(null);
  const [reminders, setReminders] = useState<ReminderSettings | null>(null);
  const [selected, setSelected] = useState<string>(today);

  const [tab, setTab] = useState<RoutineTime>(defaultTime());
  const [routines, setRoutines] = useState<Partial<Record<RoutineTime, Routine>>>({});
  const [routineLoading, setRoutineLoading] = useState(true);
  const [routineBusy, setRoutineBusy] = useState(false);
  const [routineError, setRoutineError] = useState("");
  const [checks, setChecks] = useState<Check[]>([]);

  // The screen lives in the address, so a shortcut on the home screen and a
  // link in a message both land on the right one.
  useEffect(() => {
    const wanted = new URLSearchParams(window.location.search).get("tab");
    if (isTrackerTab(wanted)) setScreen(wanted);
    void api.event("app_open", { screen: "tracker", tab: isTrackerTab(wanted) ? wanted : "today" });
    reportVitals("tracker");
  }, []);
  const openScreen = (next: TrackerTab) => {
    setScreen(next);
    const url = new URL(window.location.href);
    url.searchParams.set("tab", next);
    window.history.replaceState(null, "", url.toString());
    window.scrollTo({ top: 0, behavior: "smooth" });
  };

  const reloadDiary = useCallback(async () => {
    const [list, series] = await Promise.all([api.skinEntries(42), api.skinTrends(14)]);
    setEntries(list);
    setTrends(series);
  }, []);

  const reloadStreak = useCallback(() => {
    api.streak(42).then(setStreak).catch(() => setStreak({ days: [], current: 0, best: 0, today }));
  }, [today]);

  useEffect(() => {
    void reloadDiary().catch(() => {
      setEntries([]);
      setTrends([]);
    });
    api.skinProfile().then(setProfile).catch(() => setProfile({ user_id: user.id, concerns: [], avoid_inci: [] }));
    const loc = storedLocation();
    api
      .skinContext(loc?.lat, loc?.lon)
      .then(setContext)
      .catch(() => setContext({ weather: null, tips: [], now: new Date().toISOString() }));
    api.checks(today).then(setChecks).catch(() => setChecks([]));
    api.reminders().then(setReminders).catch(() => setReminders(null));
    reloadStreak();
  }, [reloadDiary, reloadStreak, today, user.id]);

  // Each tab's plan loads once and is kept; the makeup guide only when asked.
  useEffect(() => {
    if (routines[tab]) {
      setRoutineLoading(false);
      return;
    }
    let cancelled = false;
    setRoutineLoading(true);
    setRoutineError("");
    const load = tab === "makeup" ? api.makeup() : api.routine(tab);
    load
      .then((r) => {
        if (!cancelled) setRoutines((all) => ({ ...all, [tab]: r }));
      })
      .catch((err: unknown) => {
        if (!cancelled) setRoutineError(err instanceof RequestError ? err.message : "Не удалось загрузить план");
      })
      .finally(() => {
        if (!cancelled) setRoutineLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [tab, routines]);

  const rebuild = async () => {
    if (tab === "makeup") return;
    setRoutineBusy(true);
    setRoutineError("");
    try {
      const r = await api.rebuildRoutine(tab);
      setRoutines((all) => ({ ...all, [tab]: r }));
    } catch (err) {
      setRoutineError(err instanceof RequestError ? err.message : "Не удалось собрать план");
    } finally {
      setRoutineBusy(false);
    }
  };

  const check = async (stepNo: number, done: boolean) => {
    const next: Check = { day: today, time_of_day: tab, step_no: stepNo, done };
    // Optimistic: the tick appears at once, and comes back if the save fails.
    setChecks((list) => [...list.filter((c) => !(c.time_of_day === tab && c.step_no === stepNo)), next]);
    try {
      await api.setCheck(next);
      reloadStreak();
    } catch {
      setChecks((list) => list.filter((c) => !(c.time_of_day === tab && c.step_no === stepNo)));
    }
  };

  const saveProfile = async (next: Omit<SkinProfile, "user_id">) => {
    const saved = await api.saveSkinProfile(next);
    setProfile({ ...saved, user_id: user.id });

    // The plan follows the profile without a second tap: both halves are
    // rebuilt from the new answers. If that fails the old plan is dropped so
    // the next look at «Сегодня» fetches whatever the server has.
    setRoutineBusy(true);
    try {
      const [morning, evening] = await Promise.all([api.rebuildRoutine("morning"), api.rebuildRoutine("evening")]);
      setRoutines((all) => ({ ...all, morning, evening }));
    } catch {
      setRoutines({});
    } finally {
      setRoutineBusy(false);
    }
  };

  const signOut = async () => {
    try {
      await api.logout();
    } finally {
      window.location.href = "/app";
    }
  };

  const current = entries?.find((entry) => entry.date === selected);
  const todayEntry = entries?.find((entry) => entry.date === today);
  // The form is remounted when the day's flags change under it — a chip
  // tapped in «Ритм дня» must show in the form, or saving the form would
  // write the stale set back over it.
  const formKey = `${selected}:${Object.keys(current?.context ?? {}).sort().join(",")}`;

  return (
    <div className="diary-shell">
      <GlassSurface as="header" className="tr-top" borderRadius={0} backgroundOpacity={0.7} saturation={1.7} displace={10}>
        <div className="tr-top-inner">
          <Brand size={26} sub="бьюти-трекер" />
          <TabBar active={screen} onChange={openScreen} variant="top" />
          <Link className="btn btn-ghost btn-sm tr-top-chat" href="/app" aria-label="В чат">
            <ChatIcon />
            <span>В чат</span>
          </Link>
        </div>
      </GlassSurface>

      <main className="tr-body">
        <div key={screen} className="tr-screen page-in">
          {screen === "today" && (
            <>
              <LifecycleBanner compact />
              <Hero
                name={user.name || ""}
                context={context}
                onLocate={(loc) =>
                  api
                    .skinContext(loc.lat, loc.lon)
                    .then(setContext)
                    .catch(() => {})
                }
              />
              {profile && !profile.skin_type && profile.concerns.length === 0 && (
                <div className="card tr-onboard">
                  <div className="tr-onboard-text">
                    <strong>Расскажите о коже, план подстроится</strong>
                    <span className="muted text-sm">
                      Тип кожи, что беспокоит и чего избегать. Одна минута, и шаги подберутся под вас.
                    </span>
                  </div>
                  <Button variant="primary" size="sm" onClick={() => openScreen("profile")}>
                    Заполнить профиль
                  </Button>
                </div>
              )}
              <div className="tr-grid">
                <div className="tr-main">
                  <DayRhythm
                    context={context}
                    onContext={(next) => {
                      setContext(next);
                      void reloadDiary().catch(() => {});
                    }}
                  />
                  {context && context.tips.length > 0 && (
                    <div className="tips stagger">
                      {context.tips.map((t) => (
                        <span className={`tip tip--${t.kind}`} key={t.kind + t.text}>
                          {t.text}
                        </span>
                      ))}
                    </div>
                  )}
                  <Today
                    tab={tab}
                    onTab={setTab}
                    routine={routines[tab] ?? null}
                    loading={routineLoading}
                    error={routineError}
                    checks={checks.filter((c) => c.time_of_day === tab)}
                    busy={routineBusy}
                    onCheck={(stepNo, done) => void check(stepNo, done)}
                    onRebuild={() => void rebuild()}
                    onSaved={(r) => setRoutines((m) => ({ ...m, [tab]: r }))}
                    stepNotes={context?.rhythm?.step_notes}
                    season={context?.season}
                  />
                </div>
                <aside className="tr-aside">
                  <QuickCheck date={today} entry={todayEntry} onSaved={reloadDiary} onOpenDiary={() => openScreen("diary")} />
                  <StreakMini streak={streak} trends={trends} onOpenDiary={() => openScreen("diary")} />
                </aside>
              </div>
            </>
          )}

          {screen === "diary" && (
            <>
              <div className="card diary-hero">
                <div>
                  <h1>Дневник кожи</h1>
                  <p className="diary-hero-sub">
                    Как кожа себя чувствует день за днём — без диагнозов. Отмечайте день, и через две недели будет с чем сравнить.
                  </p>
                </div>
                <div className="diary-hero-stats">
                  <span className="diary-stat diary-stat--accent">
                    <strong>{streak?.current ?? 0}</strong>
                    <span>{plural(streak?.current ?? 0, "день", "дня", "дней")} подряд · лучшая {streak?.best ?? 0}</span>
                  </span>
                  <span className="diary-stat">
                    <strong>{entries?.length ?? 0}</strong>
                    <span>{plural(entries?.length ?? 0, "запись", "записи", "записей")} за шесть недель</span>
                  </span>
                </div>
                <div className="diary-hero-actions">
                  <ExportButton
                    name="дневник-кожи"
                    disabled={!entries || entries.length === 0}
                    sheets={() => [
                      {
                        name: "Дневник",
                        columns: [
                          { key: "date", title: "Дата", format: "date" },
                          { key: "hydration", title: "Увлажнённость", format: "int" },
                          { key: "oiliness", title: "Жирность", format: "int" },
                          { key: "irritation", title: "Раздражение", format: "int" },
                          { key: "breakouts", title: "Высыпания", format: "int" },
                          { key: "overall", title: "В целом", format: "int" },
                          { key: "flags", title: "Что было", format: "text" },
                          { key: "note", title: "Заметка", format: "text" },
                        ],
                        rows: (entries ?? []).map((e) => ({ ...e, flags: Object.keys(e.context ?? {}).join(", ") })),
                      },
                    ]}
                  />
                  <Button size="sm" variant="ghost" onClick={() => window.print()}>PDF / печать</Button>
                  <ShareCard streak={streak} trends={trends} />
                </div>
              </div>
              <div className="diary-grid">
                <DiaryCalendar streak={streak} entries={entries ?? []} selected={selected} onSelect={setSelected} />
                <EntryForm key={formKey} date={selected} initial={current} onSaved={async () => { await reloadDiary(); reloadStreak(); }} />
              </div>
              <Section title="Фото" side="только для вас: чек-ин и «до/после»">
                <PhotosPanel date={selected} />
              </Section>
              <Section title="Записи" side={entries ? `${entries.length} за шесть недель` : ""}>
                <div className="card ins">
                  {entries && entries.length > 0 ? (
                    <ul className="entries">
                      {entries.map((e) => (
                        <li className="entry-row" key={e.date}>
                          <strong>{new Date(`${e.date}T12:00:00`).toLocaleDateString("ru-RU", { day: "numeric", month: "short" })}</strong>
                          <span className="entry-axes">
                            {e.hydration != null && <span>увл. <b>{e.hydration}</b></span>}
                            {e.oiliness != null && <span>жирн. <b>{e.oiliness}</b></span>}
                            {e.irritation != null && <span>разд. <b>{e.irritation}</b></span>}
                            {e.breakouts != null && <span>высып. <b>{e.breakouts}</b></span>}
                            {e.overall != null && <span>в целом <b>{e.overall}</b></span>}
                            {e.note && <span>· {e.note}</span>}
                          </span>
                          <span className="row">
                            <Button size="sm" variant="ghost" onClick={() => setSelected(e.date)}>Исправить</Button>
                            <Button size="sm" variant="ghost" onClick={() => void api.deleteSkinEntry(e.date).then(async () => { await reloadDiary(); reloadStreak(); })}>Удалить</Button>
                          </span>
                        </li>
                      ))}
                    </ul>
                  ) : (
                    <p className="faint text-sm">Записей пока нет.</p>
                  )}
                </div>
              </Section>
              <Section title="Две недели против двух предыдущих" side="средние по записям">
                <Trends trends={trends} />
              </Section>
              <Section title="Что с чем связано" side="ваши отметки против следующего дня">
                <CorrelationsPanel />
              </Section>
              <Section title="Что изменилось" side="по вашим записям, до и после смены плана">
                <ProgressPanel />
              </Section>
              <Section title="Челленджи" side="серия и записи — за баллы Refresh">
                <ChallengesPanel />
              </Section>
            </>
          )}

          {screen === "products" && (
            <>
              <LifecycleBanner />
              <Section title="Мои средства" side="что в плане и что заканчивается по чекам">
                <MyProducts />
              </Section>
              <Section title="Можно ли это вместе" side="только то, что действительно нельзя">
                <Explain title="Что проверяется">
                  Пары активов, которые не наносят в один приём — например, кислоты с ретинолом. Список короткий и
                  взят из таблицы ингредиентов магазина. Состав каждого средства читается из записанных активов,
                  из списка INCI и из слов названия; средство, о котором не записано ничего, отмечается как
                  непрочитанное, а не считается совместимым. Если пара конфликтует, ниже предлагается, чем заменить
                  одно из средств, чтобы остальное сочеталось.
                </Explain>
                <CompatChecker />
              </Section>
              <Section title={`${REFRESH} · пустые баночки`} side="тара на переработку, бонусы на счёт">
                <Refresh />
              </Section>
              <Section title="Сроки всех средств" side="когда закончится и до какого срока хранится">
                <TimelinePanel />
              </Section>
              <Section title="Сколько стоит уход в месяц" side="и где на полке то же дешевле">
                <CostPanel />
              </Section>
              <Section title="Что в составе и зачем это мне" side="активы вашего плана словами">
                <GlossaryPanel />
              </Section>
            </>
          )}

          {screen === "profile" && (
            <>
              {(() => {
                const done = [profile?.skin_type, profile?.concerns.length, profile?.avoid_inci.length, profile?.budget].filter(Boolean).length;
                return (
                  <div className="card pf-hero">
                    <span className="pf-hero-avatar" aria-hidden="true">
                      {initials(user.name || user.phone)}
                    </span>
                    <div>
                      <h1>{user.name || "Профиль"}</h1>
                      <span className="pf-hero-sub tabular">{user.phone}</span>
                    </div>
                    <div className="pf-meter" aria-label={`Профиль заполнен на ${done} из 4`}>
                      <div className="pf-meter-track">
                        <div className="pf-meter-fill" style={{ width: `${(done / 4) * 100}%` }} />
                      </div>
                      <span>{done === 4 ? "профиль заполнен — план собирается под вас" : `заполнено ${done} из 4: тип кожи, задачи, что обойти, бюджет`}</span>
                    </div>
                  </div>
                );
              })()}
              <div className="tr-grid">
                <div className="tr-main">
                  <Section title="О вашей коже" side="то, из чего собирается план">
                    {profile && <ProfileForm profile={profile} onSave={saveProfile} />}
                  </Section>
                  <Section title="Что мы о вас знаем" side="карточка, которую читает ассистент">
                    <ClientMemory />
                  </Section>
                  <Section title="Близкие" side="кому вы ещё покупаете">
                    <FamilyPanel />
                  </Section>
                </div>
                <aside className="tr-aside pf-side">
                  <div className="card pf-theme">
                    <span className="pf-theme-text">
                      <strong>Оформление</strong>
                      <span>как в системе · светлая · тёмная</span>
                    </span>
                    <ThemeToggle />
                  </div>
                  <Reminders initial={reminders} />
                  <div className="card tr-account">
                    <span className="tr-account-text">
                      <strong>Аккаунт</strong>
                      <span className="muted text-sm tabular">{user.phone}</span>
                    </span>
                    <Button variant="ghost" size="sm" onClick={() => void signOut()}>
                      <LogoutIcon /> Выйти
                    </Button>
                  </div>
                  <p className="tr-about muted text-xs">
                    Бьюти-трекер {BRAND}: уход по шагам, дневник кожи без диагнозов, напоминания и пустые баночки на переработку.
                  </p>
                </aside>
              </div>
            </>
          )}
        </div>
      </main>

      <TabBar active={screen} onChange={openScreen} variant="bottom" />
    </div>
  );
}

function Section({ title, side, children }: { title: string; side?: ReactNode; children: ReactNode }) {
  return (
    <section className="tr-section">
      <div className="tr-section-head">
        <h2>{title}</h2>
        {typeof side === "string" ? <span className="muted text-sm">{side}</span> : side}
      </div>
      {children}
    </section>
  );
}

function initials(s: string): string {
  const words = s.trim().split(/\s+/).filter(Boolean);
  if (words.length >= 2 && /\D/.test(s)) return (words[0]![0]! + words[1]![0]!).toUpperCase();
  if (/\D/.test(s)) return s.slice(0, 2).toUpperCase();
  return s.slice(-2);
}

/** Morning until three in the afternoon, then the evening plan. */
function defaultTime(): RoutineTime {
  return new Date().getHours() < 15 ? "morning" : "evening";
}


/** The place the person allowed us to read the weather for, if any. */
function storedLocation(): { lat: number; lon: number } | null {
  try {
    const raw = localStorage.getItem("lumi-loc");
    if (!raw) return null;
    const v = JSON.parse(raw) as { lat: number; lon: number };
    return Number.isFinite(v.lat) && Number.isFinite(v.lon) ? v : null;
  } catch {
    return null;
  }
}
