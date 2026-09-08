import { useCallback, useEffect, useState } from "react";
import { api } from "@/lib/api";
import type { User } from "@/lib/types";

/**
 * Who is signed in, remembered across client navigations.
 *
 * The chat, the tracker and the admin each used to ask the server on mount
 * and show a loading screen until it answered. Moving between them meant a
 * flash of that screen on every hop, for a fact the browser had learned a
 * second earlier. The answer lives here for the life of the page; each shell
 * renders at once from it and quietly asks again in the background, so a
 * session that ended elsewhere is still noticed.
 */

let cached: User | null | undefined;
let inflight: Promise<User | null> | null = null;

function fetchUser(): Promise<User | null> {
  if (!inflight) {
    inflight = api
      .me()
      .then((u) => (cached = u))
      .catch(() => (cached = null))
      .finally(() => {
        inflight = null;
      });
  }
  return inflight;
}

/** After a sign-in or a sign-out, so the next shell does not ask again. */
export function rememberUser(user: User | null) {
  cached = user;
}

export function useSession() {
  const [user, setUserState] = useState<User | null>(cached ?? null);
  const [checking, setChecking] = useState(cached === undefined);

  useEffect(() => {
    let live = true;
    void fetchUser().then((u) => {
      if (!live) return;
      setUserState(u);
      setChecking(false);
    });
    return () => {
      live = false;
    };
  }, []);

  const setUser = useCallback((next: User | null) => {
    rememberUser(next);
    setUserState(next);
  }, []);

  return { user, checking, setUser };
}
