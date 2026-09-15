import { BRAND } from "@/lib/brand";

/**
 * The mark and the wordmark, drawn once.
 *
 * The mark is a monoline L with a point of light in its crook — the L of the
 * name, the dot of its i, and the one idea behind it: something lit. It is
 * two primitives on a rounded tile, so the same drawing lives in this SVG,
 * in the share card's canvas, in the Android vector and in the SwiftUI view,
 * and stays crisp at 24px in a sidebar and at 96px on a sign-in card. Flat
 * brand colour, white ink: a gradient reads as generated, a colour reads as
 * a brand.
 */

export function Mark({
  size = 28,
  className,
  title = BRAND,
}: {
  size?: number;
  className?: string;
  title?: string;
}) {
  return (
    <svg
      className={className}
      width={size}
      height={size}
      viewBox="0 0 64 64"
      role="img"
      aria-label={title}
    >
      <rect width="64" height="64" rx="18" fill="#c8197c" />
      {/* The L: a stem, a soft inner corner, a foot. */}
      <path
        d="M22 17v25a5 5 0 0 0 5 5h17"
        fill="none"
        stroke="#fff"
        strokeWidth="7"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
      {/* The light in the crook. */}
      <circle cx="40" cy="28" r="5.5" fill="#fff" />
    </svg>
  );
}

/** The wordmark: wide, upright, all caps (the CSS sets the case). */
export function Wordmark({ className }: { className?: string }) {
  return <span className={["wordmark", className ?? ""].join(" ").trim()}>{BRAND}</span>;
}

/** The mark beside the wordmark — the lockup used at the top of every shell.
 *  `sub` names the surface under the wordmark: «ассистент» in the chat, «панель
 *  магазина» in the admin, so the two shells are the one brand, not two apps. */
export function Brand({
  size = 28,
  compact = false,
  sub = "ассистент",
}: {
  size?: number;
  compact?: boolean;
  sub?: string;
}) {
  return (
    <span className="brand" aria-label={BRAND}>
      <Mark size={size} className="brand-mark" title="" />
      {!compact && (
        <span className="brand-text">
          <Wordmark />
          <span className="brand-sub">{sub}</span>
        </span>
      )}
    </span>
  );
}
