import type { Metadata, Viewport } from "next";
import localFont from "next/font/local";
import "./globals.css";
import "./ui.css";
import "./app.css";
import "./admin.css";
import "./landing.css";
import "./product.css";
import "./analytics.css";
import "./charts.css";
import "./diary.css";
import "./beauty.css";

// The font files live in the repository rather than being fetched from Google
// at build time. next/font/google downloads them during `next build`, so a host
// that cannot reach fonts.googleapis.com fails the build outright — which is
// what happens on the server. Vendoring the subsets we use makes the build
// depend on nothing but the checkout.
//
// The Cyrillic subset is not optional here: the whole interface is Russian.
const inter = localFont({
  src: [
    {
      path: "./fonts/inter-latin-wght-normal.woff2",
      style: "normal",
      weight: "100 900",
    },
    {
      path: "./fonts/inter-cyrillic-wght-normal.woff2",
      style: "normal",
      weight: "100 900",
    },
  ],
  display: "swap",
  variable: "--font-sans",
});

// The display face carries the identity; Inter carries the work.
//
// Fixel Display is the face hbshop.tj sets its own headings and buttons in: a
// geometric grotesk with full Cyrillic, drawn wide and upright. Using the shop's
// face rather than one chosen beside it is what makes the assistant read as the
// shop's, not as a tool that was pointed at it. Four static weights, vendored
// from the shop's own bundle; the light weight is for big numbers, semibold for
// the wordmark and headings, medium for labels and buttons.
const fixel = localFont({
  src: [
    { path: "./fonts/fixel-display-light.woff2", style: "normal", weight: "300" },
    { path: "./fonts/fixel-display-regular.woff2", style: "normal", weight: "400" },
    { path: "./fonts/fixel-display-medium.woff2", style: "normal", weight: "500" },
    { path: "./fonts/fixel-display-semibold.woff2", style: "normal", weight: "600" },
  ],
  display: "swap",
  variable: "--font-display",
});

export const metadata: Metadata = {
  title: "Hayat Beauty — ассистент",
  description:
    "Ассистент Hayat Beauty отвечает покупателям по реальным остаткам магазинов, ведёт дневник кожи, предсказывает спрос и сам оформляет заявки поставщикам в пределах заданного бюджета.",
  icons: {
    icon: "/brand/hb-favicon.png",
    apple: "/brand/hb-apple-touch-180.png",
  },
  // Installable: the tracker opens as an app from the home screen, with the
  // manifest's shortcuts, and the same routes serve a future native shell.
  manifest: "/manifest.webmanifest",
  appleWebApp: { capable: true, statusBarStyle: "default", title: "Hayat Beauty" },
};

export const viewport: Viewport = {
  width: "device-width",
  initialScale: 1,
  themeColor: [
    { media: "(prefers-color-scheme: light)", color: "#f7f7f8" },
    { media: "(prefers-color-scheme: dark)", color: "#0b0b0d" },
  ],
};

// Runs before the first paint, so a stored theme never flashes the other one.
// Kept tiny and dependency-free on purpose: it is the only script on the
// critical path. The key matches lib/theme.ts.
const themeBoot = `(function(){try{var t=localStorage.getItem("hb-theme");if(t==="light"||t==="dark"){document.documentElement.setAttribute("data-theme",t)}}catch(e){}})();`;

export default function RootLayout({
  children,
}: Readonly<{ children: React.ReactNode }>) {
  return (
    <html lang="ru" className={`${inter.variable} ${fixel.variable}`} suppressHydrationWarning>
      <head>
        <script dangerouslySetInnerHTML={{ __html: themeBoot }} />
      </head>
      <body>{children}</body>
    </html>
  );
}
