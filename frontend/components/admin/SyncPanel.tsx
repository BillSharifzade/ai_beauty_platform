"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { api, RequestError } from "@/lib/api";
import type { SourceView, SyncRun } from "@/lib/types";
import { Badge, Button } from "@/components/ui";
import { SyncIcon } from "@/components/icons";

const STATUS_LABEL: Record<SyncRun["status"], string> = {
  ok: "обновлено",
  unchanged: "без изменений",
  failed: "ошибка",
  blocked: "остановлено",
};

const STATUS_TONE: Record<SyncRun["status"], "ok" | "neutral" | "danger" | "warn"> = {
  ok: "ok",
  unchanged: "neutral",
  failed: "danger",
  blocked: "warn",
};

export function SyncPanel({
  source,
  onSynced,
}: {
  source: SourceView;
  onSynced: () => void;
}) {
  const [runs, setRuns] = useState<SyncRun[]>([]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const fileInput = useRef<HTMLInputElement>(null);

  const loadRuns = useCallback(async () => {
    try {
      setRuns(await api.syncRuns(source.id));
    } catch {
      // History is informational: a failure to load it must not hide the
      // controls that let an admin fix the actual problem.
    }
  }, [source.id]);

  useEffect(() => {
    void loadRuns();
  }, [loadRuns]);

  const run = async (action: () => Promise<SyncRun>) => {
    setBusy(true);
    setError(null);
    try {
      await action();
      await loadRuns();
      onSynced();
    } catch (err) {
      setError(err instanceof RequestError ? err.message : "Синхронизация не удалась");
      await loadRuns();
    } finally {
      setBusy(false);
    }
  };

  const upload = async (file: File) => {
    const text = await file.text();
    await run(() => api.uploadCSV(source.id, text));
  };

  const isCsv = source.connection?.kind === "csv";
  const connected = Boolean(source.connection);

  return (
    <section className="panel">
      <div className="panel-head">
        <h2 className="panel-title">Синхронизация</h2>
        {source.sync?.last_ok_at && (
          <span className="faint text-sm">
            последняя удачная: {formatDate(source.sync.last_ok_at)}
          </span>
        )}
      </div>

      {!connected && (
        <p className="panel-hint">
          Сначала настройте подключение — синхронизировать пока нечего.
        </p>
      )}

      {connected && (
        <div className="row row-wrap">
          {isCsv ? (
            <>
              <input
                ref={fileInput}
                type="file"
                accept=".csv,text/csv"
                className="visually-hidden"
                onChange={(event) => {
                  const file = event.target.files?.[0];
                  if (file) void upload(file);
                  event.target.value = "";
                }}
              />
              <Button
                variant="primary"
                busy={busy}
                onClick={() => fileInput.current?.click()}
              >
                Загрузить CSV
              </Button>
              <span className="faint text-sm">
                Файл заменяет каталог целиком: чего в нём нет — уходит из продажи.
              </span>
            </>
          ) : (
            <>
              <Button
                variant="primary"
                busy={busy}
                onClick={() => void run(() => api.syncSource(source.id))}
              >
                <SyncIcon />
                Синхронизировать сейчас
              </Button>
              <span className="faint text-sm">
                Автоматически каждые {source.connection?.interval_seconds ?? 300} с
              </span>
            </>
          )}
        </div>
      )}

      {source.sync?.last_error && (
        <p className="notice notice-danger">{source.sync.last_error}</p>
      )}

      {error && (
        <p className="notice notice-danger" role="alert">
          {error}
        </p>
      )}

      {runs.length > 0 && (
        <div className="runs">
          {runs.map((entry, index) => (
            <div className="run" key={`${entry.started_at}-${index}`}>
              <Badge tone={STATUS_TONE[entry.status]}>
                {STATUS_LABEL[entry.status]}
              </Badge>
              <span className="run-time">
                {entry.started_at ? formatDate(entry.started_at) : "—"}
              </span>
              <span className="run-counts">
                прочитано {entry.seen} · новых {entry.inserted} · изменено{" "}
                {entry.updated} · убрано {entry.deleted}
              </span>
              {entry.took && <span className="faint">{entry.took}</span>}
              {entry.error && <span className="run-error">{entry.error}</span>}
            </div>
          ))}
        </div>
      )}
    </section>
  );
}

function formatDate(raw: string): string {
  const date = new Date(raw);
  if (Number.isNaN(date.getTime())) return raw;

  return date.toLocaleString("ru-RU", {
    day: "2-digit",
    month: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
  });
}
