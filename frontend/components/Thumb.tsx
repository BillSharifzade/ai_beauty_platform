"use client";

/**
 * A small product photograph, or the designed stand-in for one.
 *
 * The stand-in takes a soft wash keyed off the product id, so a list of
 * unphotographed rows reads as distinct things rather than one repeated box.
 */
export function Thumb({
  src,
  alt = "",
  seed = 0,
  size = 40,
  eager = false,
}: {
  src?: string;
  alt?: string;
  seed?: number;
  size?: number;
  /** Load at once rather than when scrolled to: for a short list that is the screen. */
  eager?: boolean;
}) {
  if (src) {
    return (
      <span className="thumb" style={{ width: size, height: size }}>
        {/* eslint-disable-next-line @next/next/no-img-element */}
        <img src={src} alt={alt} loading={eager ? "eager" : "lazy"} decoding="async" />
      </span>
    );
  }
  const hue = 300 + ((seed * 47) % 90) - 45;
  return (
    <span
      className="thumb thumb--empty"
      style={{ width: size, height: size, "--wash": `${hue}` } as React.CSSProperties}
      aria-hidden="true"
    >
      <svg viewBox="0 0 32 40" width={size * 0.45} height={size * 0.56} fill="none">
        <path
          d="M13 3h6v5l4 5v22a2 2 0 0 1-2 2H11a2 2 0 0 1-2-2V13l4-5V3Z"
          stroke="currentColor"
          strokeWidth="1.6"
          strokeLinejoin="round"
        />
      </svg>
    </span>
  );
}
