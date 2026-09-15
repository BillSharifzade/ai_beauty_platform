/**
 * Excel export, from what is on the screen.
 *
 * Built in the browser from the rows the page already holds, so the file
 * always matches the table the person is looking at — same filter, same
 * period, same numbers. The library is loaded on the first click, not with
 * the page: nobody pays for it until they ask for a spreadsheet.
 *
 * Every workbook has the same shape. A «Сводка» sheet first: what the report
 * is, when it was made, what it was filtered by, the headline figures, and a
 * contents list. Then the data sheets — a title, a brand-coloured header row, typed
 * columns (money, counts, percentages and dates formatted as such rather
 * than as text), a frozen header with a filter, and a totals row where one
 * makes sense. A spreadsheet is the one place this product reaches that is
 * not its own screen, and it should look like it came from the same hands.
 */

import { BRAND, BRAND_CAPS } from "@/lib/brand";
export type ColumnFormat = "text" | "int" | "money" | "pct" | "date" | "datetime" | "bool";

export interface Column {
  /** The row key. */
  key: string;
  /** The header; the key when absent. */
  header?: string;
  /** Characters; measured from the data when absent. */
  width?: number;
  /** How the cells are typed; guessed from the values when absent. */
  format?: ColumnFormat;
}

export interface Sheet {
  /** At most 31 characters, Excel's own limit; trimmed here. */
  name: string;
  rows: object[];
  /** Column order, headers and formats. Absent — the keys of the first row. */
  columns?: Column[];
  /** A caption above the table; the sheet name when absent. */
  title?: string;
  /** One line under the caption: what the rows are, how they were filtered. */
  note?: string;
  /** Keys summed into a bold «Итого» row at the bottom. */
  totals?: string[];
}

export interface WorkbookMeta {
  title: string;
  subtitle?: string;
  period?: string;
  /** «Магазин: Сиема Молл», «Статус: ждут приёмки» — whatever the page was narrowed by. */
  filters?: Record<string, string>;
  /** The headline figures, as they sit in the tiles. */
  facts?: { label: string; value: string | number; format?: ColumnFormat }[];
  notes?: string[];
}

const BRAND_COLOUR = "C8197C";
const INK = "0B0B0D";
const MUTED = "5C5C66";
const FAINT = "8C8C96";
const LINE = "E6E6EA";
const SOFT = "FDE6F5";

const NUMBER_FORMAT: Record<ColumnFormat, string> = {
  text: "@",
  int: "#,##0",
  money: "#,##0.00",
  pct: '0.0"%"',
  date: "dd.mm.yyyy",
  datetime: "dd.mm.yyyy hh:mm",
  bool: "@",
};

export async function exportXlsx(filename: string, sheets: Sheet[], meta?: WorkbookMeta): Promise<void> {
  const mod = await import("exceljs");
  const ExcelJS = (mod as unknown as { default?: typeof mod }).default ?? mod;
  const book = new ExcelJS.Workbook();
  book.creator = BRAND;
  book.created = new Date();

  const used = new Set<string>();
  const names = sheets.map((s) => uniqueSheetName(s.name, used));

  if (meta) {
    writeSummary(book.addWorksheet("Сводка", { views: [{ showGridLines: false }] }), meta, sheets, names);
  }

  sheets.forEach((sheet, i) => {
    const ws = book.addWorksheet(names[i] ?? `Лист ${i + 1}`, {
      views: [{ state: "frozen", ySplit: 3, showGridLines: false }],
    });
    writeSheet(ws, sheet);
  });

  const buffer = await book.xlsx.writeBuffer();
  const blob = new Blob([buffer], {
    type: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
  });
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = filename.endsWith(".xlsx") ? filename : `${filename}.xlsx`;
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 5000);
}

/* ---- Sheets ---------------------------------------------------------------- */

type Worksheet = import("exceljs").Worksheet;
type Cell = import("exceljs").Cell;

function get(row: object, key: string): unknown {
  return (row as Record<string, unknown>)[key];
}

function writeSummary(ws: Worksheet, meta: WorkbookMeta, sheets: Sheet[], names: string[]) {
  ws.columns = [{ width: 30 }, { width: 44 }, { width: 18 }];

  let r = 1;
  const brand = ws.getCell(r, 1);
  brand.value = BRAND_CAPS;
  brand.font = { name: "Arial", size: 9, bold: true, color: { argb: BRAND_COLOUR } };
  r += 1;

  const title = ws.getCell(r, 1);
  title.value = meta.title;
  title.font = { name: "Arial", size: 18, bold: true, color: { argb: INK } };
  ws.getRow(r).height = 28;
  r += 1;

  if (meta.subtitle) {
    const sub = ws.getCell(r, 1);
    sub.value = meta.subtitle;
    sub.font = { name: "Arial", size: 11, color: { argb: MUTED } };
    r += 1;
  }
  r += 1;

  const info: [string, string][] = [["Сформирован", formatStamp(new Date())]];
  if (meta.period) info.push(["Период", meta.period]);
  for (const [k, v] of Object.entries(meta.filters ?? {})) info.push([k, v]);
  for (const [k, v] of info) {
    label(ws.getCell(r, 1), k);
    ws.getCell(r, 2).value = v;
    ws.getCell(r, 2).font = { name: "Arial", size: 10, color: { argb: INK } };
    r += 1;
  }

  if (meta.facts && meta.facts.length > 0) {
    r += 1;
    caption(ws.getCell(r, 1), "Главные цифры");
    r += 1;
    for (const f of meta.facts) {
      label(ws.getCell(r, 1), f.label);
      const cell = ws.getCell(r, 2);
      cell.value = typeof f.value === "number" ? f.value : String(f.value);
      cell.font = { name: "Arial", size: 12, bold: true, color: { argb: INK } };
      cell.alignment = { horizontal: "left" };
      if (typeof f.value === "number") cell.numFmt = NUMBER_FORMAT[f.format ?? guessNumberFormat([f.value])];
      r += 1;
    }
  }

  r += 1;
  caption(ws.getCell(r, 1), "Листы");
  r += 1;
  sheets.forEach((s, i) => {
    label(ws.getCell(r, 1), names[i] ?? s.name);
    ws.getCell(r, 2).value = s.note ?? s.title ?? "";
    ws.getCell(r, 2).font = { name: "Arial", size: 10, color: { argb: MUTED } };
    ws.getCell(r, 3).value = `${s.rows.length} строк`;
    ws.getCell(r, 3).font = { name: "Arial", size: 10, color: { argb: FAINT } };
    r += 1;
  });

  if (meta.notes && meta.notes.length > 0) {
    r += 1;
    caption(ws.getCell(r, 1), "Примечания");
    r += 1;
    for (const n of meta.notes) {
      ws.mergeCells(r, 1, r, 3);
      const cell = ws.getCell(r, 1);
      cell.value = n;
      cell.font = { name: "Arial", size: 10, color: { argb: MUTED } };
      cell.alignment = { wrapText: true, vertical: "top" };
      ws.getRow(r).height = Math.min(90, 15 * Math.ceil(n.length / 90));
      r += 1;
    }
  }
}

function writeSheet(ws: Worksheet, sheet: Sheet) {
  const rows = sheet.rows;
  const columns = resolveColumns(sheet);

  // Caption and note, then a header row on line 3 (frozen above).
  ws.mergeCells(1, 1, 1, Math.max(1, columns.length));
  const cap = ws.getCell(1, 1);
  cap.value = sheet.title ?? sheet.name;
  cap.font = { name: "Arial", size: 14, bold: true, color: { argb: INK } };
  ws.getRow(1).height = 24;

  ws.mergeCells(2, 1, 2, Math.max(1, columns.length));
  const note = ws.getCell(2, 1);
  note.value = sheet.note ?? (rows.length === 0 ? "Нет данных" : `${rows.length} строк · ${formatStamp(new Date())}`);
  note.font = { name: "Arial", size: 9, color: { argb: FAINT } };

  const headerRow = ws.getRow(3);
  columns.forEach((c, i) => {
    const cell = headerRow.getCell(i + 1);
    cell.value = c.header ?? c.key;
    cell.font = { name: "Arial", size: 10, bold: true, color: { argb: "FFFFFF" } };
    cell.fill = { type: "pattern", pattern: "solid", fgColor: { argb: BRAND_COLOUR } };
    cell.alignment = { vertical: "middle", horizontal: isNumeric(c.format) ? "right" : "left", wrapText: true };
    cell.border = { bottom: { style: "thin", color: { argb: BRAND_COLOUR } } };
  });
  headerRow.height = 22;

  rows.forEach((row, ri) => {
    const line = ws.getRow(4 + ri);
    columns.forEach((c, ci) => {
      const cell = line.getCell(ci + 1);
      setCell(cell, get(row, c.key), c.format ?? "text");
      cell.border = { bottom: { style: "hair", color: { argb: LINE } } };
    });
  });

  if (rows.length === 0) {
    ws.mergeCells(4, 1, 4, Math.max(1, columns.length));
    const empty = ws.getCell(4, 1);
    empty.value = "— нет данных за выбранный период —";
    empty.font = { name: "Arial", size: 10, italic: true, color: { argb: FAINT } };
    empty.alignment = { horizontal: "center" };
  }

  if (sheet.totals && sheet.totals.length > 0 && rows.length > 0) {
    const r = 4 + rows.length;
    const total = ws.getRow(r);
    columns.forEach((c, ci) => {
      const cell = total.getCell(ci + 1);
      if (ci === 0 && !sheet.totals?.includes(c.key)) cell.value = "Итого";
      if (sheet.totals?.includes(c.key)) {
        const sum = rows.reduce((s, row) => s + (typeof get(row, c.key) === "number" ? (get(row, c.key) as number) : 0), 0);
        cell.value = sum;
        cell.numFmt = NUMBER_FORMAT[c.format ?? "money"];
        cell.alignment = { horizontal: "right" };
      }
      cell.font = { name: "Arial", size: 10, bold: true, color: { argb: INK } };
      cell.fill = { type: "pattern", pattern: "solid", fgColor: { argb: SOFT } };
      cell.border = { top: { style: "thin", color: { argb: BRAND_COLOUR } } };
    });
  }

  ws.columns = columns.map((c) => ({ width: c.width ?? measure(c, rows) }));
  if (rows.length > 0) {
    ws.autoFilter = { from: { row: 3, column: 1 }, to: { row: 3 + rows.length, column: columns.length } };
  }
}

/* ---- Cells ------------------------------------------------------------------ */

function setCell(cell: Cell, value: unknown, format: ColumnFormat) {
  cell.font = { name: "Arial", size: 10, color: { argb: INK } };
  cell.alignment = { vertical: "top", horizontal: isNumeric(format) ? "right" : "left", wrapText: format === "text" };

  if (value === null || value === undefined || value === "") {
    cell.value = null;
    return;
  }
  switch (format) {
    case "int":
    case "money":
    case "pct": {
      const n = typeof value === "number" ? value : Number(value);
      if (Number.isFinite(n)) {
        cell.value = n;
        cell.numFmt = NUMBER_FORMAT[format];
      } else {
        cell.value = String(value);
      }
      return;
    }
    case "date":
    case "datetime": {
      const d = value instanceof Date ? value : new Date(String(value));
      if (!Number.isNaN(d.getTime())) {
        cell.value = d;
        cell.numFmt = NUMBER_FORMAT[format];
      } else {
        cell.value = String(value);
      }
      return;
    }
    case "bool":
      cell.value = value === true || value === "да" ? "да" : value === false || value === "нет" || value === "" ? "нет" : String(value);
      return;
    default:
      cell.value = typeof value === "number" ? value : String(value);
      if (typeof value === "number") {
        cell.numFmt = NUMBER_FORMAT[guessNumberFormat([value])];
        cell.alignment = { vertical: "top", horizontal: "right" };
      }
  }
}

function label(cell: Cell, text: string) {
  cell.value = text;
  cell.font = { name: "Arial", size: 10, color: { argb: MUTED } };
}

function caption(cell: Cell, text: string) {
  cell.value = text.toUpperCase();
  cell.font = { name: "Arial", size: 9, bold: true, color: { argb: BRAND_COLOUR } };
}

/* ---- Columns ------------------------------------------------------------------ */

function resolveColumns(sheet: Sheet): Column[] {
  if (sheet.columns && sheet.columns.length > 0) return sheet.columns;
  const first = sheet.rows[0] ?? {};
  return Object.keys(first).map((key) => ({ key, header: key, format: guessFormat(key, sheet.rows.map((r) => get(r, key))) }));
}

function guessFormat(key: string, values: unknown[]): ColumnFormat {
  const present = values.filter((v) => v !== null && v !== undefined && v !== "");
  if (present.length === 0) return "text";
  if (present.every((v) => typeof v === "number")) return guessNumberFormat(present as number[], key);
  if (present.every((v) => typeof v === "boolean")) return "bool";
  if (present.every((v) => typeof v === "string" && /^\d{4}-\d{2}-\d{2}T/.test(v))) return "datetime";
  if (present.every((v) => typeof v === "string" && /^\d{4}-\d{2}-\d{2}$/.test(v))) return "date";
  return "text";
}

function guessNumberFormat(values: number[], key = ""): ColumnFormat {
  const k = key.toLowerCase();
  if (k.includes("%")) return "pct";
  if (values.every((v) => Number.isInteger(v))) return "int";
  return "money";
}

function isNumeric(format?: ColumnFormat): boolean {
  return format === "int" || format === "money" || format === "pct";
}

function measure(c: Column, rows: object[]): number {
  const header = (c.header ?? c.key).length;
  const longest = rows.reduce((max, row) => {
    const v = get(row, c.key);
    const len = v === null || v === undefined ? 0 : typeof v === "number" ? String(Math.round(v)).length + 4 : String(v).length;
    return Math.max(max, len);
  }, header);
  if (c.format === "date") return 12;
  if (c.format === "datetime") return 17;
  return Math.min(60, Math.max(9, longest + 2));
}

function uniqueSheetName(name: string, used: Set<string>): string {
  const base = name.replace(/[\\/?*[\]:]/g, " ").trim().slice(0, 31) || "Лист";
  let candidate = base;
  let n = 2;
  while (used.has(candidate.toLowerCase())) {
    const suffix = ` ${n}`;
    candidate = base.slice(0, 31 - suffix.length) + suffix;
    n += 1;
  }
  used.add(candidate.toLowerCase());
  return candidate;
}

function formatStamp(d: Date): string {
  return d.toLocaleString("ru-RU", { day: "2-digit", month: "2-digit", year: "numeric", hour: "2-digit", minute: "2-digit" });
}

/** Today's date for a file name: «отчёт-2026-09-05.xlsx». */
export function stamp(): string {
  const d = new Date();
  const p = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`;
}
