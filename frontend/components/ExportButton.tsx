"use client";

import { useState } from "react";
import { Button } from "@/components/ui";
import { DownloadIcon } from "@/components/icons";
import { exportXlsx, stamp, type Sheet, type WorkbookMeta } from "@/lib/xlsx";

/**
 * «Экспорт XLSX», the same on every report.
 *
 * `sheets` and `meta` are functions so the rows are read at click time —
 * after a filter change, after a page of results, after the person edited
 * something. The workbook opens with a summary sheet built from `meta`:
 * what this is, when it was made, what it was narrowed by, the headline
 * figures — so the file explains itself to whoever it is forwarded to.
 */
export function ExportButton({
  name,
  sheets,
  meta,
  disabled,
  size = "sm",
  label = "Экспорт XLSX",
}: {
  name: string;
  sheets: () => Sheet[];
  meta?: () => WorkbookMeta;
  disabled?: boolean;
  size?: "sm" | "md";
  label?: string;
}) {
  const [busy, setBusy] = useState(false);

  return (
    <Button
      variant="secondary"
      size={size}
      busy={busy}
      disabled={disabled}
      className="no-print"
      onClick={async () => {
        setBusy(true);
        try {
          await exportXlsx(`${name}-${stamp()}.xlsx`, sheets(), meta?.());
        } finally {
          setBusy(false);
        }
      }}
    >
      <DownloadIcon />
      {label}
    </Button>
  );
}
