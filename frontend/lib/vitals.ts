import { api } from "./api";

/**
 * Web Vitals, measured by the browser and sent once per page view as events
 * (kind `web_vital`). No library: three PerformanceObservers and a little
 * bookkeeping. Numbers, never the URL's query string.
 */
export function reportVitals(screen: string) {
  if (typeof window === "undefined" || !("PerformanceObserver" in window)) return;
  const sent = new Set<string>();
  const send = (metric: string, value: number) => {
    if (sent.has(metric)) return;
    sent.add(metric);
    void api.event("web_vital", { screen, metric, value: Math.round(value * 1000) / 1000 });
  };
  try {
    const lcp = new PerformanceObserver((list) => {
      const last = list.getEntries().at(-1);
      if (last) send("lcp", last.startTime);
    });
    lcp.observe({ type: "largest-contentful-paint", buffered: true });
    let cls = 0;
    const clsObs = new PerformanceObserver((list) => {
      for (const e of list.getEntries() as (PerformanceEntry & { hadRecentInput?: boolean; value?: number })[]) {
        if (!e.hadRecentInput) cls += e.value ?? 0;
      }
    });
    clsObs.observe({ type: "layout-shift", buffered: true });
    const fcp = new PerformanceObserver((list) => {
      for (const e of list.getEntries()) if (e.name === "first-contentful-paint") send("fcp", e.startTime);
    });
    fcp.observe({ type: "paint", buffered: true });
    let inp = 0;
    const inpObs = new PerformanceObserver((list) => {
      for (const e of list.getEntries() as (PerformanceEntry & { duration: number })[]) inp = Math.max(inp, e.duration);
    });
    try {
      inpObs.observe({ type: "event", buffered: true, durationThreshold: 40 } as PerformanceObserverInit);
    } catch {
      /* older browsers */
    }
    const flush = () => {
      if (document.visibilityState !== "hidden") return;
      lcp.disconnect();
      clsObs.disconnect();
      fcp.disconnect();
      inpObs.disconnect();
      send("cls", cls);
      if (inp > 0) send("inp", inp);
      document.removeEventListener("visibilitychange", flush);
    };
    document.addEventListener("visibilitychange", flush);
  } catch {
    /* measurement is a courtesy */
  }
}
