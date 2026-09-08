"use client";

import { useSession } from "@/lib/session";
import { AuthForm } from "@/components/AuthForm";
import { PageLoading } from "@/components/PageLoading";
import { Diary } from "@/components/diary/Diary";


/**
 * The beauty tracker, behind the same sign-in as the chat.
 *
 * Its own page rather than a panel inside the chat: a routine is ticked off
 * with a jar in one hand, a diary is written in a minute a day, and neither
 * wants a transcript scrolling beside it. The tracker draws its own top bar
 * and tab bar, so this page only decides whether there is a person to show
 * it to.
 */
export default function DiaryPage() {
  const { user, checking, setUser } = useSession();

  if (checking) return <PageLoading />;
  if (!user) return <AuthForm onSignedIn={setUser} />;

  return <Diary user={user} />;
}
