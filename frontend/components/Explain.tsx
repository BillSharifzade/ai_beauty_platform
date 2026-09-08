"use client";

import type { ReactNode } from "react";
import { InfoIcon } from "@/components/icons";

/**
 * The method behind a screen, folded away.
 *
 * One line is always visible — enough to know there is a method and what it
 * is called. The paragraph opens on request. A page that leads with three
 * paragraphs of how the numbers were made is a page whose numbers arrive
 * after the reader has left.
 */
export function Explain({ title, children }: { title: string; children: ReactNode }) {
  return (
    <details className="explain no-print">
      <summary>
        <InfoIcon />
        {title}
      </summary>
      <div className="explain-body">{children}</div>
    </details>
  );
}
