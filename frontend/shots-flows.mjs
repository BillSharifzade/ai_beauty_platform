/* Drives the flows added on 2026-09-10 through the real UI and checks each
 * result through the API the page itself uses. Prints OK/FAIL per flow.
 * Run from frontend/: CHROME=/usr/bin/google-chrome-stable node shots-flows.mjs */
import { chromium } from "playwright";
import { mkdirSync, writeFileSync } from "node:fs";

const BASE = process.env.BASE ?? "http://localhost:3020";
const OUT = process.env.OUT ?? "shots-flows";
const PASS = process.env.PASS ?? "Testpass123";
const CUSTOMER = "992900009999";
const ADMIN = "992900000001";
const GUIDE_PRODUCT = 83258; // MIXSOON Bean cream
const ONLY = (process.env.ONLY ?? "").split(",").filter(Boolean);
const want = (k) => ONLY.length === 0 || ONLY.includes(k);

mkdirSync(OUT, { recursive: true });
const browser = await chromium.launch(process.env.CHROME ? { executablePath: process.env.CHROME } : {});
const results = [];
const problems = [];
const ok = (name, detail = "") => results.push(`OK   ${name}${detail ? " — " + detail : ""}`);
const fail = (name, detail = "") => results.push(`FAIL ${name}${detail ? " — " + detail : ""}`);

async function ctxFor(phone) {
  const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 }, locale: "ru-RU", colorScheme: "light" });
  const page = await ctx.newPage();
  page.on("pageerror", (e) => problems.push(`pageerror: ${e.message.slice(0, 200)}`));
  page.on("console", (m) => {
    if (m.type() === "error" && !/401|404|Failed to load resource/.test(m.text())) problems.push(`console: ${m.text().slice(0, 200)}`);
  });
  await page.goto(BASE + "/app", { waitUntil: "networkidle", timeout: 60000 });
  const tel = page.locator('input[type="tel"]').first();
  if (await tel.count()) {
    await tel.fill(phone);
    await page.locator('input[type="password"]').first().fill(PASS);
    await page.getByRole("button", { name: /войти/i }).click();
    await page.waitForTimeout(3000);
  }
  if (await page.locator('input[type="password"]').count()) throw new Error("sign-in failed for " + phone);
  return { ctx, page };
}
const api = (page, path, init) =>
  page.evaluate(async ([p, i]) => {
    const r = await fetch("/api" + p, i ? { ...i, headers: { "content-type": "application/json" } } : undefined);
    const t = await r.text();
    try { return { status: r.status, body: JSON.parse(t) }; } catch { return { status: r.status, body: t }; }
  }, [path, init]);
const shot = (page, name) => page.screenshot({ path: `${OUT}/${name}.png` }).catch(() => {});

/* ---------- customer ---------- */
{
  const { ctx, page } = await ctxFor(CUSTOMER);

  // 1. Lifecycle banner → «Да, закончился»
  if (want("lifecycle")) try {
    const before = await api(page, "/me/lifecycle");
    const dueBefore = (before.body.items ?? before.body ?? []).length;
    const banner = page.locator(".lifecycle").first();
    await banner.waitFor({ timeout: 15000 });
    const title = await banner.locator("h2").first().innerText();
    await shot(page, "01-lifecycle-banner");
    await banner.getByRole("button", { name: /да, (закончился|заменить)/i }).first().click();
    await page.waitForTimeout(4000);
    await shot(page, "02-lifecycle-answered");
    const text = await banner.innerText().catch(() => "");
    const after = await api(page, "/me/lifecycle");
    const dueAfter = (after.body.items ?? after.body ?? []).length;
    const cartLink = await banner.getByRole("link", { name: /открыть корзину/i }).count();
    (dueAfter < dueBefore ? ok : fail)("lifecycle banner → answered", `«${title}», due ${dueBefore}→${dueAfter}, link to cart: ${cartLink}, text: ${text.replace(/\s+/g, " ").slice(0, 160)}`);
  } catch (e) { fail("lifecycle banner", String(e.message).slice(0, 160)); }

  // 2. Chip sends; typed request → plan → «Да, собирай» → cart
  if (want("chat")) try {
    await page.goto(BASE + "/app", { waitUntil: "networkidle", timeout: 60000 });
    const chip = page.locator(".suggestion").first();
    await chip.waitFor({ timeout: 15000 });
    const chipText = await chip.innerText();
    await chip.click();
    await page.locator(".turn.user").first().waitFor({ timeout: 10000 });
    const sentByChip = (await page.locator(".turn.user").first().innerText()).trim() === chipText.trim();
    await page.goto(BASE + "/app", { waitUntil: "networkidle", timeout: 60000 });
    const box = page.locator("textarea").first();
    await box.fill("Уход из 5 шагов для жирной кожи с расширенными порами, до 1000 сомони");
    await page.getByRole("button", { name: "Отправить" }).click();
    const approve = page.getByRole("button", { name: /да, собирай/i }).last();
    await approve.waitFor({ timeout: 150000 });
    const items = await page.locator(".plan").count();
    await shot(page, "03-chat-plan");
    await approve.click();
    await page.waitForTimeout(12000);
    await shot(page, "04-chat-approved");
    const body = (await page.locator("main").first().innerText()).replace(/\s+/g, " ");
    const hasCart = /корзин|итог|заказ|оформ/i.test(body.slice(-1500));
    const notif = await api(page, "/me/notifications");
    (sentByChip && items > 0 && hasCart ? ok : fail)("chip sends; typed → plan → approve", `chip «${chipText}» sent ${sentByChip}; plan cards ${items}; notifications ${notif.status} (${(notif.body.items ?? notif.body ?? []).length}); tail: …${body.slice(-220)}`);
  } catch (e) { fail("chat plan/approve", String(e.message).slice(0, 160)); }

  // 3. Routine editor: remove a step, save
  if (want("editor")) try {
    await page.goto(BASE + "/app/diary", { waitUntil: "networkidle", timeout: 60000 });
    const routineBefore = await api(page, "/skin/routine?time_of_day=morning");
    const nBefore = (routineBefore.body.steps ?? routineBefore.body.routine?.steps ?? []).length;
    await page.getByRole("button", { name: /^изменить$/i }).first().click();
    const editor = page.locator(".diary-editor").first();
    await editor.waitFor({ timeout: 10000 });
    const rows = await editor.getByRole("button", { name: "Убрать шаг" }).count();
    await shot(page, "05-routine-editor");
    await editor.getByRole("button", { name: "Убрать шаг" }).last().click();
    await editor.getByRole("button", { name: /сохранить план/i }).click();
    await page.waitForTimeout(4000);
    await shot(page, "06-routine-saved");
    const routineAfter = await api(page, "/skin/routine?time_of_day=morning");
    const nAfter = (routineAfter.body.steps ?? routineAfter.body.routine?.steps ?? []).length;
    (rows > 0 && nAfter === rows - 1 ? ok : fail)("routine editor remove+save", `editor rows ${rows}, API steps ${nBefore}→${nAfter}`);
  } catch (e) { fail("routine editor", String(e.message).slice(0, 160)); }

  // 4. Recommendations + progress panel presence
  if (want("panels")) try {
    await page.goto(BASE + "/app/diary", { waitUntil: "networkidle", timeout: 60000 });
    const recs = await page.locator(".recs", { hasText: /вам подойдёт/i }).count();
    const recsApi = await api(page, "/me/recommendations");
    const n = (recsApi.body.items ?? recsApi.body ?? []).length;
    (recs > 0 || n === 0 ? ok : fail)("recommendations block", `rendered ${recs}, API items ${n}`);
    await page.goto(BASE + "/app/diary?tab=diary", { waitUntil: "networkidle", timeout: 60000 });
    await page.waitForTimeout(1500);
    const prog = await page.locator('[class*="progress"]').count();
    const progApi = await api(page, "/me/progress/narrative");
    await shot(page, "07-diary-progress");
    (prog > 0 && progApi.status === 200 ? ok : fail)("progress panel", `elements ${prog}, narrative ${progApi.status}: ${String(progApi.body.text ?? progApi.body.narrative ?? "").slice(0, 100)}`);
  } catch (e) { fail("recommendations/progress", String(e.message).slice(0, 160)); }

  // 5. Client memory: toggle, add a note, delete it
  if (want("memory")) try {
    await page.goto(BASE + "/app/diary?tab=profile", { waitUntil: "networkidle", timeout: 60000 });
    const mem = page.locator(".memory-toggle input[type=checkbox]").first();
    await mem.waitFor({ timeout: 10000 });
    const startOn = await mem.isChecked();
    await mem.click({ force: true });
    await page.waitForTimeout(2000);
    const offS = { body: { memory_enabled: (await api(page, "/me/profile")).body.card?.memory_enabled } };
    const midOn = await mem.isChecked();
    await mem.click({ force: true });
    await page.waitForTimeout(2000);
    const onS = { body: { memory_enabled: (await api(page, "/me/profile")).body.card?.memory_enabled } };
    const toggled = startOn && !midOn && offS.body.memory_enabled === false && onS.body.memory_enabled === true;
    const note = "не люблю сильные отдушки (тест)";
    await page.getByPlaceholder(/добавить своими словами/i).fill(note);
    await page.getByPlaceholder(/добавить своими словами/i).press("Enter");
    await page.waitForTimeout(2500);
    const notesMid = await api(page, "/me/profile");
    const midHas = JSON.stringify(notesMid.body).includes(note);
    await shot(page, "08-memory-note");
    const row = page.locator("li, .note, .memory-note", { hasText: note }).first();
    await row.getByRole("button", { name: /удалить/i }).click();
    await page.waitForTimeout(2500);
    const notesAfter = await api(page, "/me/profile");
    const afterHas = JSON.stringify(notesAfter.body).includes(note);
    (toggled && midHas && !afterHas ? ok : fail)("client memory toggle/add/delete", `toggle ${toggled}, added ${midHas}, deleted ${!afterHas}`);
  } catch (e) { fail("client memory", String(e.message).slice(0, 160)); }

  await ctx.close();
}

/* ---------- admin ---------- */
{
  const { ctx, page } = await ctxFor(ADMIN);

  // 6. Lifecycle defaults: lips 30 → 25 → 30
  if (want("defaults")) try {
    await page.goto(BASE + "/admin/lifecycle", { waitUntil: "networkidle", timeout: 60000 });
    const row = page.locator("tr", { hasText: "(lips)" }).first();
    await row.waitFor({ timeout: 15000 });
    const usage = row.locator("input").first();
    const original = await usage.inputValue();
    await usage.fill("25");
    await row.getByRole("button", { name: /сохранить/i }).click();
    await page.waitForTimeout(2000);
    const d1 = await api(page, "/admin/lifecycle/defaults");
    const lips = (d1.body.items ?? d1.body.defaults ?? d1.body ?? []).find((x) => x.step === "lips");
    await shot(page, "09-lifecycle-defaults");
    await usage.fill(original);
    await row.getByRole("button", { name: /сохранить/i }).click();
    await page.waitForTimeout(2000);
    const d2 = await api(page, "/admin/lifecycle/defaults");
    const lips2 = (d2.body.items ?? d2.body.defaults ?? d2.body ?? []).find((x) => x.step === "lips");
    (lips?.usage_days === 25 && String(lips2?.usage_days) === original ? ok : fail)("admin lifecycle defaults edit", `lips ${original}→${lips?.usage_days}→${lips2?.usage_days}`);
  } catch (e) { fail("admin lifecycle defaults", String(e.message).slice(0, 160)); }

  // 7. Catalogue row: per-product usage days
  if (want("cell")) try {
    await page.goto(BASE + "/admin/catalogue", { waitUntil: "networkidle", timeout: 60000 });
    const search = page.getByPlaceholder(/сыворотка|поиск|назван/i).first();
    await search.fill("MIXSOON Bean cream");
    await page.getByRole("button", { name: /найти/i }).click();
    await page.waitForTimeout(2500);
    const row = page.locator("tr", { hasText: "MIXSOON Bean cream" }).first();
    await row.waitFor({ timeout: 15000 });
    const inp = row.getByLabel("Хватает, дней").first();
    await inp.fill("45");
    await inp.blur();
    await page.waitForTimeout(2500);
    await shot(page, "10-catalogue-lifecycle-cell");
    const lc = await api(page, `/admin/products/${GUIDE_PRODUCT}/lifecycle`);
    ok("catalogue lifecycle cell typed+blurred", `API ${lc.status}: ${JSON.stringify(lc.body).slice(0, 120)} (DB check follows)`);
  } catch (e) { fail("catalogue lifecycle cell", String(e.message).slice(0, 160)); }

  // 8. Guide editor with a real file
  if (want("guide")) try {
    await page.goto(BASE + `/admin/catalogue/${GUIDE_PRODUCT}/guide`, { waitUntil: "networkidle", timeout: 60000 });
    await page.getByPlaceholder(/как наносить сыворотку/i).fill("Как наносить крем (тест UI)");
    await page.getByPlaceholder(/когда, сколько/i).fill("Тонким слоем на чистую кожу утром и вечером.");
    await page.getByRole("button", { name: /\+ шаг/i }).click();
    const stepTitle = page.getByPlaceholder("Шаг коротко").last();
    await stepTitle.fill("Разогреть");
    await page.getByPlaceholder("Что сделать").last().fill("Растереть между пальцами");
    const png = Buffer.concat([Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]), Buffer.alloc(300, 7)]);
    await page.locator('input[type="file"]').setInputFiles({ name: "guide.png", mimeType: "image/png", buffer: png });
    await page.getByPlaceholder("Подпись").last().waitFor({ timeout: 20000 });
    await page.getByPlaceholder("Подпись").last().fill("Так выглядит слой");
    await shot(page, "11-guide-editor");
    await page.getByRole("button", { name: /^сохранить$/i }).click();
    await page.waitForTimeout(3000);
    const g = await api(page, `/products/${GUIDE_PRODUCT}/guide`);
    const guide = g.body.guide ?? g.body;
    const media = guide.media ?? [];
    const url = media[0]?.url ?? "";
    const served = url ? await page.evaluate(async (u) => (await fetch("/api" + u)).status, url) : 0;
    (guide.title?.includes("тест UI") && media.length >= 1 && served === 200 ? ok : fail)("guide editor + upload", `title «${guide.title}», steps ${(guide.steps ?? []).length}, media ${media.length}, first /api${url} → HTTP ${served}`);
  } catch (e) { fail("guide editor", String(e.message).slice(0, 160)); }

  // 9. Client 360
  if (want("client360")) try {
    await page.goto(BASE + "/admin/users", { waitUntil: "networkidle", timeout: 60000 });
    await page.locator('a[href="/admin/users/2"]').first().click();
    await page.waitForURL(/\/admin\/users\/2$/, { timeout: 15000 });
    await page.waitForTimeout(2500);
    const heads = (await page.locator("h2, h3").allInnerTexts()).map((t) => t.trim()).filter(Boolean).slice(0, 10);
    await shot(page, "12-client-360");
    const p = await api(page, "/admin/users/2/profile");
    (p.status === 200 && heads.length >= 3 ? ok : fail)("client 360 page", `profile ${p.status}; sections: ${heads.join(" · ")}`);
  } catch (e) { fail("client 360", String(e.message).slice(0, 160)); }

  // 10. Slow movers: Боевой → active rows → Теневой
  if (want("slow")) try {
    await page.goto(BASE + "/admin/markdowns", { waitUntil: "networkidle", timeout: 60000 });
    const panel = page.locator(".panel", { hasText: /залежалось/i }).first();
    await panel.waitFor({ timeout: 15000 });
    await panel.getByRole("button", { name: /^боевой$/i }).click();
    await page.waitForTimeout(6000);
    const a = await api(page, "/analytics/markdowns/slow");
    const rowsA = a.body.rows ?? a.body.items ?? [];
    const active = rowsA.filter((r) => r.status === "active").length;
    await shot(page, "13-slow-active");
    await panel.getByRole("button", { name: /^теневой$/i }).click();
    await page.waitForTimeout(6000);
    const b = await api(page, "/analytics/markdowns/slow");
    const rowsB = b.body.rows ?? b.body.items ?? [];
    const shadow = rowsB.filter((r) => r.status === "shadow").length;
    (active > 0 && shadow > 0 && rowsB.filter((r) => r.status === "active").length === 0 ? ok : fail)("slow movers active↔shadow", `mode ${a.body.mode}: active ${active}/${rowsA.length}; back to ${b.body.mode}: shadow ${shadow}/${rowsB.length}`);
  } catch (e) { fail("slow movers mode switch", String(e.message).slice(0, 160)); }

  await ctx.close();
}

/* ---------- reduced transparency fallback ---------- */
if (want("glass")) {
  for (const reduce of [false, true]) {
    const { ctx, page } = await ctxFor(CUSTOMER);
    const cdp = await ctx.newCDPSession(page);
    if (reduce) await cdp.send("Emulation.setEmulatedMedia", { features: [{ name: "prefers-reduced-transparency", value: "reduce" }] });
    await page.goto(BASE + "/app/diary", { waitUntil: "networkidle", timeout: 60000 });
    const bf = await page.evaluate(() => {
      const el = document.querySelector(".today") ?? document.querySelector(".card");
      const cs = getComputedStyle(el);
      return { backdrop: cs.backdropFilter || cs.webkitBackdropFilter, bg: cs.backgroundColor, matches: matchMedia("(prefers-reduced-transparency: reduce)").matches };
    });
    await shot(page, reduce ? "15-reduced-transparency" : "14-glass");
    const expectNone = reduce;
    ((expectNone ? bf.backdrop === "none" : bf.backdrop.startsWith("blur")) && bf.matches === reduce ? ok : fail)(reduce ? "reduced-transparency fallback" : "glass pane", `backdrop-filter: ${bf.backdrop}, bg ${bf.bg}, media matches ${bf.matches}`);
    await ctx.close();
  }
}

await browser.close();
const report = results.join("\n") + (problems.length ? "\n\nPAGE PROBLEMS:\n" + [...new Set(problems)].join("\n") : "\n\nno page errors");
writeFileSync(`${OUT}/report.txt`, report);
console.log(report);
