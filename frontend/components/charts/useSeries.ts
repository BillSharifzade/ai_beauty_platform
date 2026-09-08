"use client";

import { useEffect, useState } from "react";
import { api, RequestError } from "@/lib/api";
import type { Series } from "@/lib/types";

/**
 * The chart data, shared between pages.
 *
 * Fetched once per window and kept for the session: the overview, the order
 * queue and the markdown page all draw from the same call, and a person
 * walking between them should not watch the same charts load three times.
 */
const cache = new Map<number, Promise<Series>>();

export function useSeries(days = 90): {
  series: Series | null;
  error: string;
  loading: boolean;
} {
  const [series, setSeries] = useState<Series | null>(null);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    setError("");

    let promise = cache.get(days);
    if (!promise) {
      promise = api.series(days);
      cache.set(days, promise);
      promise.catch(() => cache.delete(days));
    }

    promise
      .then((s) => {
        if (!cancelled) setSeries(s);
      })
      .catch((err: unknown) => {
        if (!cancelled) {
          setError(err instanceof RequestError ? err.message : "Не удалось загрузить графики");
        }
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });

    return () => {
      cancelled = true;
    };
  }, [days]);

  return { series, error, loading };
}
