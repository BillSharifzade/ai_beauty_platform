/**
 * The product's name, in one place.
 *
 * Everything that prints the brand — the wordmark, the page title, the PWA
 * manifest text, the share card, the XLSX author cell, the take-back
 * programme, the points on a receipt — reads it from here, so a rename is
 * a one-line change and never a grep.
 */
export const BRAND = "Lumi";

/** The wordmark as it is set: wide, upright, all caps. */
export const BRAND_CAPS = "LUMI";

/** The empty-container take-back programme. */
export const REFRESH = `${BRAND} Refresh`;

/** The loyalty points, as they are named on a receipt. */
export const POINTS = `Баллы ${BRAND}`;

/** The share card's hashtag. */
export const HASHTAG = `#${BRAND}`;
