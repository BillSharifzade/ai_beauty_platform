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
import { MonthStrip, isoDate } from "./MonthStrip";
import { Trends } from "./Trends";
import { MyProducts } from "./MyProducts";
import { ProfileForm } from "./ProfileForm";
import { ThemeToggle } from "@/components/ThemeToggle";
import { Today } from "./Today";
import { StreakCalendar } from "./StreakCalendar";
import { CompatChecker } from "./CompatChecker";
import { Reminders } from "./Reminders";
import { DayRhythm } from "./DayRhythm";
import { ShareCard } from "./ShareCard";
import { Refresh } from "./Refresh";
import { Hero } from "./Hero";
import { QuickCheck } from "./QuickCheck";
import { StreakMini } from "./StreakMini";
import { TabBar, isTrackerTab, type TrackerTab } from "./TabBar";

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
  const [checkBusy, setCheckBusy] = useState(false);

  // The screen lives in the address, so a shortcut on the home screen and a
  // link in a message both land on the right one.
  useEffect(() => {
    const wanted = new URLSearchParams(window.location.search).get("tab");
    if (isTrackerTab(wanted)) setScreen(wanted);
  }, []);
  const openScreen = (next: TrackerTab) => {
    setScreen(next);
    const url = new URL(window.location.href);
    url.searchParams.set("tab", next);
    window.history.replaceState(null, "", url.toString());
    window.scrollTo({ top: 0, behavior: "smooth" });
  };

  const reloadDiary = useCallback(async () => {
    const [list, series] = await Promise.all([api.skinEntries(35), api.skinTrends(14)]);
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
    api.skinContext().then(setContext).catch(() => setContext({ weather: null, tips: [], now: new Date().toISOString() }));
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
    setCheckBusy(true);
    try {
      await api.setCheck(next);
      reloadStreak();
    } catch {
      setChecks((list) => list.filter((c) => !(c.time_of_day === tab && c.step_no === stepNo)));
    } finally {
      setCheckBusy(false);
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
      <header className="tr-top">
        <div className="tr-top-inner">
          <Brand size={26} sub="бьюти-трекер" />
          <TabBar active={screen} onChange={openScreen} variant="top" />
          <Link className="btn btn-ghost btn-sm tr-top-chat" href="/app" aria-label="В чат">
            <ChatIcon />
            <span>В чат</span>
          </Link>
        </div>
      </header>

      <main className="tr-body">
        <div key={screen} className="tr-screen page-in">
          {screen === "today" && (
            <>
              <Hero name={user.name || ""} context={context} />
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
                    busy={routineBusy || checkBusy}
                    onCheck={(stepNo, done) => void check(stepNo, done)}
                    onRebuild={() => void rebuild()}
                    stepNotes={context?.rhythm?.step_notes}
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
              <Section title="Как кожа сегодня" side={entries ? `${entries.length} ${plural(entries.length, "запись", "записи", "записей")} за месяц` : ""}>
                <MonthStrip entries={entries ?? []} selected={selected} onSelect={setSelected} />
                <EntryForm key={formKey} date={selected} initial={current} onSaved={async () => { await reloadDiary(); }} />
              </Section>
              <Section title="Две недели против двух предыдущих" side="средние по записям">
                <Trends trends={trends} />
              </Section>
              <Section
                title="Дни ухода"
                side={
                  <span className="row">
                    <span className="muted text-sm">шесть недель</span>
                    <ShareCard streak={streak} trends={trends} />
                  </span>
                }
              >
                <StreakCalendar streak={streak} />
              </Section>
            </>
          )}

          {screen === "products" && (
            <>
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
              <Section title="Hayat Refresh · пустые баночки" side="тара на переработку, бонусы на счёт">
                <Refresh />
              </Section>
            </>
          )}

          {screen === "profile" && (
            <>
              <div className="card tr-account">
                <span className="tr-account-avatar" aria-hidden="true">
                  {initials(user.name || user.phone)}
                </span>
                <span className="tr-account-text">
                  <strong>{user.name || "Без имени"}</strong>
                  <span className="muted text-sm tabular">{user.phone}</span>
                </span>
                <Button variant="ghost" size="sm" onClick={() => void signOut()}>
                  <LogoutIcon /> Выйти
                </Button>
              </div>
              <Section title="Оформление" side="светлая, тёмная или как в системе">
                <div className="card tr-theme">
                  <ThemeToggle />
                </div>
              </Section>
              <Section title="О вашей коже" side="то, из чего собирается план">
                {profile && <ProfileForm profile={profile} onSave={saveProfile} />}
              </Section>
              <Section title="Напоминания" side="утро, вечер и SPF на солнце">
                <Reminders initial={reminders} />
              </Section>
              <p className="tr-about muted text-sm">
                Бьюти-трекер Hayat Beauty. Уход по шагам с отметками, дневник кожи без диагнозов, напоминания и
                пустые баночки на переработку — из того, что есть на полке.
              </p>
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
