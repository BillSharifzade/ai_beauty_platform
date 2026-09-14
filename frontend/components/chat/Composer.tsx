"use client";

import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { api } from "@/lib/api";
import type { VisionResult } from "@/lib/types";
import { Button } from "@/components/ui";
import { SendIcon, MicIcon, CameraIcon, StopIcon, PlusIcon } from "@/components/icons";

/**
 * The composer: typing, speaking, and showing a photograph.
 *
 * Three ways in, one way out. Voice and photographs do not bypass the
 * conversation — a voice note becomes text in this box that the person reads
 * and sends, and a photograph becomes a question the assistant answers in the
 * thread. Neither silently performs a search on the buyer's behalf, because
 * speech recognition mishears brand names and a label read at an angle is a
 * guess; both failures are invisible unless the person can see what was
 * understood before it is acted on.
 */
/** The backend refuses anything larger, per photograph. Checked here so the
 *  buyer hears about it before waiting out an upload. */
const MAX_PHOTO_BYTES = 8 * 1024 * 1024;

const HEIC_EXT = /\.(heic|heif)$/i;

/**
 * iPhones photograph in HEIC, and nothing downstream reads it.
 *
 * The camera roll hands over a .heic file with, on some versions, an empty
 * MIME type; the recogniser and the model behind it accept JPEG, PNG, WebP and
 * GIF. Safari can decode HEIC and re-encodes here in a couple of hundred
 * milliseconds. Chrome cannot, and the honest answer there is to say so — a
 * silent upload of bytes nobody can read comes back as an unexplained failure.
 */
async function asSupportedImage(file: File): Promise<File> {
  const heic = /hei[cf]/i.test(file.type) || (!file.type && HEIC_EXT.test(file.name));
  if (!heic) return file;

  let blob: Blob | null = null;
  try {
    const bitmap = await createImageBitmap(file);
    const canvas = document.createElement("canvas");
    canvas.width = bitmap.width;
    canvas.height = bitmap.height;
    const ctx = canvas.getContext("2d");
    if (!ctx) throw new Error("нет 2d-контекста");
    ctx.drawImage(bitmap, 0, 0);
    bitmap.close();

    blob = await new Promise<Blob | null>((resolve) =>
      canvas.toBlob(resolve, "image/jpeg", 0.9),
    );
  } catch {
    blob = null;
  }

  if (!blob) {
    throw new Error(
      "Этот браузер не открывает фотографии HEIC — отправьте снимок в JPEG или PNG " +
        "(на iPhone: Настройки → Камера → Форматы → «Наиболее совместимый»)",
    );
  }

  const name = (file.name.replace(HEIC_EXT, "") || "photo") + ".jpg";
  return new File([blob], name, { type: "image/jpeg" });
}

/**
 * Does the browser size the field itself?
 *
 * `field-sizing: content` in app.css is the real mechanism, and where it lands
 * the browser measures the value and sizes the box on every keystroke with no
 * script involved at all. An inline height written on top of that would fight
 * it on every character, so it is asked first.
 *
 * Asked of the element rather than of `CSS.supports`, because the question is
 * not "does this browser know the property" but "did the declaration reach this
 * box" — a CSS minifier that drops a property it has not heard of would answer
 * yes to the first and no to the second, and the field would then stop growing
 * in exactly the browsers that support it. The computed value is `content` only
 * when both are true; `fixed` if the rule was stripped, empty if unsupported.
 *
 * Cached: the answer cannot change within a session, and this sits on the path
 * of every keystroke.
 */
let browserSizesField: boolean | null = null;

function browserSizes(el: HTMLTextAreaElement): boolean {
  if (browserSizesField === null) {
    browserSizesField =
      getComputedStyle(el).getPropertyValue("field-sizing") === "content";
  }
  return browserSizesField;
}

/**
 * The fallback: measure the text, adopt its height.
 *
 * `scrollHeight` reports the height of the content only while the box is not
 * already taller than it — so the height is released to `auto` first, read, and
 * written back. Both writes happen inside one layout effect, before the browser
 * paints, so the collapse in between is never seen.
 *
 * `max-height` in CSS clamps the result: past eight lines the written height is
 * simply ignored and the textarea scrolls inside itself. The scroll position is
 * carried across because releasing the height can drop a scrolled field back to
 * the top, which would yank the caret out of view mid-sentence.
 *
 * Nothing here animates. Height is deliberately not transitioned anywhere in
 * this component — it changes on every keystroke, and a box easing its way to
 * the right size is a box that is always a beat behind the person typing.
 */
function fitToContent(el: HTMLTextAreaElement | null) {
  if (!el || browserSizes(el)) return;
  const scrolled = el.scrollTop;
  el.style.height = "auto";
  el.style.height = `${el.scrollHeight}px`;
  el.scrollTop = scrolled;
}

/**
 * `useLayoutEffect` is the point — the height has to be right in the same frame
 * the character appears, or the field visibly lags a line behind the typing. On
 * the server there is no layout to run and React says so loudly, so during
 * prerender it degrades to the ordinary effect.
 */
const useHeightEffect: typeof useEffect =
  typeof window === "undefined" ? useEffect : useLayoutEffect;

/**
 * The prompt in the empty field.
 *
 * A whole example sentence on a desktop, where it fits on one line and shows
 * the shape of a good question. On a phone the same sentence wraps to three
 * lines before anyone has typed, and the composer opens looking full — so the
 * phone gets the short form. Read once: the field is sized before the first
 * paint and a placeholder that changes on resize would resize it back.
 */
function usePlaceholder(): string {
  const [text, setText] = useState("Например: уход для жирной кожи, вечерний макияж, шампунь от перхоти");
  useEffect(() => {
    if (window.matchMedia("(max-width: 40rem)").matches) {
      setText("Что подобрать?");
    }
  }, []);
  return text;
}

export function Composer({
  disabled,
  locked,
  onSend,
  onNewChat,
  onVision,
  sessionId,
}: {
  disabled?: boolean;
  locked?: boolean;
  onSend: (text: string) => void;
  onNewChat?: () => void;
  /** Where a photograph's answer goes — the thread, not this component. */
  onVision?: (result: VisionResult) => void;
  /** The open conversation, so the reading is remembered beside it. */
  sessionId?: number | null;
}) {
  const [draft, setDraft] = useState("");
  const textarea = useRef<HTMLTextAreaElement | null>(null);
  const placeholder = usePlaceholder();

  const submit = () => {
    const text = draft.trim();
    if (!text || disabled) return;
    onSend(text);
    setDraft("");
  };
  const fileInput = useRef<HTMLInputElement | null>(null);

  const [recording, setRecording] = useState(false);
  const [busy, setBusy] = useState<"" | "voice" | "photo">("");
  const [error, setError] = useState("");

  const recorder = useRef<MediaRecorder | null>(null);
  const chunks = useRef<Blob[]>([]);
  const [seconds, setSeconds] = useState(0);

  // The recorder holds a live microphone. Releasing it on unmount is not
  // tidiness: a stream left open keeps the browser's recording indicator lit,
  // which is alarming and entirely our fault.
  useEffect(() => {
    return () => {
      const r = recorder.current;
      if (r && r.state !== "inactive") r.stop();
      r?.stream.getTracks().forEach((t) => t.stop());
    };
  }, []);

  useEffect(() => {
    if (!recording) return;
    const id = setInterval(() => setSeconds((s) => s + 1), 1000);
    return () => clearInterval(id);
  }, [recording]);

  // Keyed on the draft rather than hung off onChange, because the draft has
  // four authors: typing, a transcription appended to what was already there, a
  // sent message clearing it back to one line, and a photograph doing the same.
  // Only the first of those is a keystroke, and all four have to leave the box
  // the right height.
  useHeightEffect(() => {
    fitToContent(textarea.current);
  }, [draft]);

  const onKeyDown = (e: React.KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.key === "Enter" && !e.shiftKey) {
      e.preventDefault();
      submit();
    }
  };

  const startRecording = async () => {
    setError("");
    try {
      const stream = await navigator.mediaDevices.getUserMedia({ audio: true });
      const rec = new MediaRecorder(stream);
      chunks.current = [];
      rec.ondataavailable = (e) => {
        if (e.data.size) chunks.current.push(e.data);
      };
      rec.onstop = async () => {
        stream.getTracks().forEach((t) => t.stop());
        const blob = new Blob(chunks.current, { type: rec.mimeType || "audio/webm" });
        if (blob.size < 1200) {
          setError("Слишком короткая запись — попробуйте ещё раз");
          return;
        }
        setBusy("voice");
        try {
          // The filename is derived from what was actually recorded — Chrome
          // WebM, Firefox OGG, Safari MP4 — because the extension is all the
          // transcriber has to go on.
          const { text } = await api.transcribe(blob, "");
          // Appended, not replaced: someone who typed half a sentence and then
          // spoke the rest should not lose the half they typed.
          setDraft(draft ? `${draft} ${text}` : text);
          textarea.current?.focus();
        } catch (e) {
          setError((e as Error).message);
        } finally {
          setBusy("");
        }
      };
      rec.start();
      recorder.current = rec;
      setSeconds(0);
      setRecording(true);
    } catch {
      // The browser refuses without saying why in a way worth repeating.
      setError("Не удалось включить микрофон — проверьте разрешение в браузере");
    }
  };

  const stopRecording = () => {
    recorder.current?.stop();
    setRecording(false);
  };

  const onPhoto = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const files = Array.from(e.target.files ?? []);
    e.target.value = "";
    if (!files.length) return;

    setError("");
    setBusy("photo");
    try {
      const prepared: File[] = [];
      for (const file of files) {
        const ready = await asSupportedImage(file);
        if (ready.size > MAX_PHOTO_BYTES) {
          setError(
            `Фотография «${ready.name}» больше 8 МБ — пришлите снимок поменьше или снимите этикетку крупным планом`,
          );
          return;
        }
        prepared.push(ready);
      }

      // The typed draft rides along as a hint — "это её любимый крем" tells
      // the reader what to look for. It is checked against the photograph,
      // never believed over it.
      const result = await api.recognise(prepared, "", draft.trim(), sessionId);
      onVision?.(result);
      setDraft("");
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy("");
    }
  };

  if (locked) {
    return (
      <div className="composer-wrap">
        <div className="composer-locked">
          <p>Этот разговор завершён.</p>
          <Button variant="secondary" onClick={onNewChat}>
            <PlusIcon />
            Новый вопрос
          </Button>
        </div>
      </div>
    );
  }

  const working = busy !== "";

  return (
    <div className="composer-wrap">
      <div className="composer">
        <div className="composer-box">
          <label className="visually-hidden" htmlFor="composer-input">
            Что подобрать: уход, макияж, волосы, подарок
          </label>
          <textarea
            id="composer-input"
            ref={textarea}
            rows={1}
            value={draft}
            placeholder={
              recording
                ? "Говорите…"
                : busy === "voice"
                  ? "Расшифровываю…"
                  : busy === "photo"
                    ? "Смотрю фотографию…"
                    : placeholder
            }
            onChange={(event) => setDraft(event.target.value)}
            onKeyDown={onKeyDown}
            disabled={disabled || recording || working}
          />

          <div className="composer-tools">
            <input
              ref={fileInput}
              type="file"
              // Named rather than "image/*": the list is what the recogniser
              // accepts, and heic/heif are here so an iPhone offers the photo
              // at all — it is re-encoded to JPEG before it is sent.
              accept="image/jpeg,image/png,image/webp,image/gif,image/heic,image/heif"
              multiple
              className="visually-hidden"
              onChange={onPhoto}
              // No capture attribute: it forces the camera on a phone, and some
              // browsers then never offer the gallery — where the photograph of
              // a shopping list saved earlier actually lives.
            />

            <Button
              variant="ghost"
              className="btn-icon"
              onClick={() => fileInput.current?.click()}
              disabled={disabled || recording || working}
              aria-label="Показать фотографию"
              title="Сфотографируйте флакон или список — найду это у нас"
            >
              <CameraIcon />
            </Button>

            <Button
              variant={recording ? "primary" : "ghost"}
              className="btn-icon"
              onClick={recording ? stopRecording : startRecording}
              disabled={disabled || busy === "photo"}
              aria-label={recording ? "Остановить запись" : "Записать голосовое"}
              title={recording ? "Остановить и расшифровать" : "Расскажите голосом"}
            >
              {recording ? <StopIcon /> : <MicIcon />}
            </Button>

            <Button
              variant="primary"
              className="btn-icon send"
              onClick={submit}
              disabled={disabled || recording || working || draft.trim().length === 0}
              aria-label="Отправить"
            >
              <SendIcon />
            </Button>
          </div>
        </div>

        {/* Only states the buyer needs told about. The standing line listing
            what each button does was there permanently for something a person
            learns once — the icons and their labels already say it. Recording
            and errors still speak, because those are moments, not instructions. */}
        {recording ? (
          <p className="composer-hint composer-hint--live">
            <span className="composer-rec" aria-hidden="true" />
            Идёт запись, {seconds} с — нажмите квадрат, чтобы закончить
          </p>
        ) : error ? (
          <p className="composer-hint composer-hint--error" role="alert">
            {error}
          </p>
        ) : null}
      </div>
    </div>
  );
}
