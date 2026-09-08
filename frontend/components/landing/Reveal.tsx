"use client";

import { useEffect, useRef, useState, type ReactNode } from "react";

/**
 * Reveals its children once, when they first come into view.
 *
 * Two rules the usual implementation of this gets wrong, and both of them are
 * about not punishing the reader:
 *
 * 1. It reveals once and never hides again. Content that fades back out when
 *    scrolled past makes a page impossible to re-read, and re-reading is what
 *    people do when they are close to deciding.
 *
 * 2. The default state is visible, not hidden. If JavaScript fails, if the
 *    observer never fires, if the element is already on screen at load — the
 *    text is there. An animation that can hide content is a bug waiting for a
 *    slow connection.
 */
export function Reveal({
  children,
  delay = 0,
  as: Tag = "div",
  className = "",
}: {
  children: ReactNode;
  delay?: number;
  as?: "div" | "section" | "li" | "article" | "figure" | "dl" | "ul" | "aside";
  className?: string;
}) {
  const ref = useRef<HTMLDivElement | null>(null);
  const [shown, setShown] = useState(false);
  const [armed, setArmed] = useState(false);

  useEffect(() => {
    // Arming happens in an effect, so the server-rendered markup and the first
    // client paint both contain visible text. Only once JavaScript is running
    // — and therefore able to reveal it again — is anything allowed to hide.
    if (window.matchMedia("(prefers-reduced-motion: reduce)").matches) {
      setShown(true);
      return;
    }
    setArmed(true);

    const el = ref.current;
    if (!el) return;

    const io = new IntersectionObserver(
      (entries) => {
        const entry = entries[0];
        if (entry?.isIntersecting) {
          setShown(true);
          io.disconnect();
        }
      },
      { rootMargin: "0px 0px -12% 0px" },
    );
    io.observe(el);

    return () => io.disconnect();
  }, []);

  return (
    <Tag
      ref={ref as never}
      className={`reveal ${armed && !shown ? "reveal--hidden" : "reveal--shown"} ${className}`}
      style={{ transitionDelay: `${delay}ms` }}
    >
      {children}
    </Tag>
  );
}
