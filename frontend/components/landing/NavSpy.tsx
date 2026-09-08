"use client";

import { useEffect } from "react";

/**
 * Marks the nav link of the section that is on screen.
 *
 * An IntersectionObserver over the anchored sections, not a scroll listener:
 * the browser tells us when a section crosses the middle band of the viewport
 * and nothing runs on the other frames. The link gets aria-current, and the
 * stylesheet does the rest.
 */
export function NavSpy({ ids }: { ids: string[] }) {
  useEffect(() => {
    // A section that arrives as its own chunk (the product scene) mounts
    // after this effect ran; it announces itself and the observers rebuild.
    let teardown = setup(ids);
    const rebuild = () => {
      teardown();
      teardown = setup(ids);
    };
    window.addEventListener("hb:sections-changed", rebuild);
    return () => {
      window.removeEventListener("hb:sections-changed", rebuild);
      teardown();
    };
  }, [ids]);

  return null;
}

function setup(ids: string[]): () => void {
  {
    const sections = ids
      .map((id) => document.getElementById(id))
      .filter((el): el is HTMLElement => el !== null);
    if (sections.length === 0) return () => {};

    const links = new Map<string, HTMLAnchorElement>();
    for (const id of ids) {
      const a = document.querySelector<HTMLAnchorElement>(`.lp-nav-links a[href="#${id}"]`);
      if (a) links.set(id, a);
    }

    const mark = (id: string) => {
      for (const [key, a] of links) {
        if (key === id) a.setAttribute("aria-current", "true");
        else a.removeAttribute("aria-current");
      }
    };

    const io = new IntersectionObserver(
      (entries) => {
        let hit: IntersectionObserverEntry | undefined;
        for (const e of entries) {
          if (!e.isIntersecting) continue;
          if (!hit || e.boundingClientRect.top < hit.boundingClientRect.top) hit = e;
        }
        if (hit) mark(hit.target.id);
        else if (window.scrollY < 200) mark("");
      },
      { rootMargin: "-35% 0px -55% 0px" },
    );
    for (const s of sections) io.observe(s);

    // Anchors glide. Done here, per click, rather than with scroll-behavior
    // on the root: that rule also animates the scroll-to-top of every route
    // change, which reads as the page flickering into place.
    const glide = (event: MouseEvent) => {
      const a = (event.target as HTMLElement | null)?.closest<HTMLAnchorElement>('a[href^="#"]');
      if (!a) return;
      const target = document.getElementById(a.getAttribute("href")!.slice(1));
      if (!target) return;
      event.preventDefault();
      const still = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
      target.scrollIntoView({ behavior: still ? "auto" : "smooth", block: "start" });
      history.replaceState(null, "", a.getAttribute("href")!);
    };
    document.addEventListener("click", glide);

    return () => {
      io.disconnect();
      document.removeEventListener("click", glide);
    };
  }
}
