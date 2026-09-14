"use client";

import { createPortal } from "react-dom";
import { type ButtonHTMLAttributes, type InputHTMLAttributes, type ReactNode, type TextareaHTMLAttributes, useCallback, useEffect, useId, useRef, useState } from "react";
import { CheckIcon, CloseIcon } from "../icons";
import GlassSurface from "./GlassSurface";

export { Select, type SelectOption } from "./Select";
export {
  Skeleton,
  SkeletonChart,
  SkeletonTable,
  SkeletonText,
  SkeletonTiles,
} from "./Skeleton";

/* ---- Button ------------------------------------------------------------ */

type ButtonVariant = "primary" | "secondary" | "ghost" | "danger";

interface ButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: ButtonVariant;
  size?: "md" | "sm";
  busy?: boolean;
}

export function Button({
  variant = "secondary",
  size = "md",
  busy = false,
  className,
  children,
  disabled,
  ...rest
}: ButtonProps) {
  const classes = [
    "btn",
    `btn-${variant}`,
    size === "sm" ? "btn-sm" : "",
    className ?? "",
  ]
    .filter(Boolean)
    .join(" ");

  return (
    <button className={classes} disabled={disabled || busy} {...rest}>
      {busy && <span className="spinner" aria-hidden="true" />}
      {children}
    </button>
  );
}

/* ---- Field ------------------------------------------------------------- */

interface FieldProps {
  label: string;
  hint?: string;
  error?: string;
  children: (id: string) => ReactNode;
}

/** Wraps a control with its label, hint and error, tied together by id. */
export function Field({ label, hint, error, children }: FieldProps) {
  const id = useId();

  return (
    <div className="field">
      <label className="field-label" htmlFor={id}>
        {label}
      </label>
      {children(id)}
      {hint && !error && <span className="field-hint">{hint}</span>}
      {error && (
        <span className="field-error" role="alert">
          {error}
        </span>
      )}
    </div>
  );
}

export function TextInput(props: InputHTMLAttributes<HTMLInputElement>) {
  return <input className="field-input" {...props} />;
}

export function TextArea(props: TextareaHTMLAttributes<HTMLTextAreaElement>) {
  return <textarea className="field-textarea" {...props} />;
}

/* ---- Badge ------------------------------------------------------------- */

type BadgeTone = "neutral" | "ok" | "warn" | "danger" | "accent";

export function Badge({
  tone = "neutral",
  children,
}: {
  tone?: BadgeTone;
  children: ReactNode;
}) {
  const classes = ["badge", tone === "neutral" ? "" : `badge-${tone}`]
    .filter(Boolean)
    .join(" ");
  return <span className={classes}>{children}</span>;
}

/* ---- Checkbox ---------------------------------------------------------- */

export function Checkbox({
  checked,
  onChange,
  label,
  disabled,
}: {
  checked: boolean;
  onChange: (next: boolean) => void;
  label: string;
  disabled?: boolean;
}) {
  return (
    <button
      type="button"
      role="checkbox"
      aria-checked={checked}
      aria-label={label}
      className="check"
      disabled={disabled}
      onClick={() => onChange(!checked)}
    >
      {checked && <CheckIcon size={14} />}
    </button>
  );
}

/* ---- Tick ---------------------------------------------------------------- */

/**
 * The tracker's round check. The mark is a path that draws itself; the
 * control never dims while saving, so a tap reads as done the moment it
 * lands (the save is optimistic and rolls back on failure).
 */
export function Tick({
  checked,
  onChange,
  label,
  disabled,
}: {
  checked: boolean;
  onChange: (next: boolean) => void;
  label: string;
  disabled?: boolean;
}) {
  return (
    <button
      type="button"
      role="checkbox"
      aria-checked={checked}
      aria-label={label}
      className="tick"
      disabled={disabled}
      onClick={() => onChange(!checked)}
    >
      <svg viewBox="0 0 16 16" aria-hidden="true">
        <path d="M3 8.5l3.2 3.2L13 4.8" />
      </svg>
    </button>
  );
}

/* ---- Switch ------------------------------------------------------------ */

export function Switch({
  checked,
  onChange,
  label,
  disabled,
}: {
  checked: boolean;
  onChange: (next: boolean) => void;
  label: string;
  disabled?: boolean;
}) {
  return (
    <label className="switch">
      <input
        type="checkbox"
        checked={checked}
        disabled={disabled}
        onChange={(event) => onChange(event.target.checked)}
      />
      <span className="switch-track" aria-hidden="true" />
      <span className="text-sm">{label}</span>
    </label>
  );
}

/* ---- Dialog ------------------------------------------------------------ */

interface DialogProps {
  title: string;
  onClose: () => void;
  children: ReactNode;
  footer?: ReactNode;
  wide?: boolean;
}

/**
 * A modal that behaves like one: Escape closes it, focus moves inside and
 * cannot tab out, and the page behind it stops scrolling.
 */
export function Dialog({ title, onClose, children, footer, wide }: DialogProps) {
  const panel = useRef<HTMLDivElement>(null);
  const titleId = useId();

  // Mounted on <body> through a portal, never inline. An ancestor with a
  // transform or an animation (a screen sliding in, a card lifting) would
  // otherwise become the containing block of the fixed scrim, and the
  // sticky bar above it would paint over the dialog. The host is read once,
  // synchronously, so the children mount on the first client render: a
  // child that draws on a canvas in its first effect must find the canvas
  // there. Dialogs open on interaction, so the server never renders one.
  const [host] = useState<HTMLElement | null>(() =>
    typeof document === "undefined" ? null : document.body,
  );

  const focusables = useCallback(() => {
    const node = panel.current;
    if (!node) return [] as HTMLElement[];
    return Array.from(
      node.querySelectorAll<HTMLElement>(
        'a[href], button:not([disabled]), textarea, input, select, [tabindex]:not([tabindex="-1"])',
      ),
    );
  }, []);

  useEffect(() => {
    const previous = document.activeElement as HTMLElement | null;
    focusables()[0]?.focus();

    const { overflow } = document.body.style;
    document.body.style.overflow = "hidden";

    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        event.stopPropagation();
        onClose();
        return;
      }
      if (event.key !== "Tab") return;

      const items = focusables();
      if (items.length === 0) return;

      const first = items[0];
      const last = items[items.length - 1];
      if (!first || !last) return;

      if (event.shiftKey && document.activeElement === first) {
        event.preventDefault();
        last.focus();
      } else if (!event.shiftKey && document.activeElement === last) {
        event.preventDefault();
        first.focus();
      }
    };

    document.addEventListener("keydown", onKeyDown);
    return () => {
      document.removeEventListener("keydown", onKeyDown);
      document.body.style.overflow = overflow;
      previous?.focus();
    };
  }, [focusables, onClose, host]);

  if (!host) return null;

  return createPortal(
    <div
      className="dialog-scrim"
      onClick={(event) => {
        if (event.target === event.currentTarget) onClose();
      }}
    >
      <GlassSurface
        className={wide ? "dialog dialog-wide" : "dialog"}
        role="dialog"
        aria-modal="true"
        aria-labelledby={titleId}
        ref={panel}
        borderRadius={28}
        backgroundOpacity={0.86}
        saturation={1.7}
        displace={10}
      >
        <div className="dialog-head">
          <h2 className="dialog-title" id={titleId}>
            {title}
          </h2>
          <Button
            variant="ghost"
            className="btn-icon"
            onClick={onClose}
            aria-label="Закрыть"
          >
            <CloseIcon />
          </Button>
        </div>

        <div className="dialog-body">{children}</div>

        {footer && <div className="dialog-foot">{footer}</div>}
      </GlassSurface>
    </div>,
    host,
  );
}

/* ---- Empty state ------------------------------------------------------- */

export function EmptyState({
  title,
  description,
  action,
}: {
  title: string;
  description?: string;
  action?: ReactNode;
}) {
  return (
    <div className="empty-state">
      <h3>{title}</h3>
      {description && <p>{description}</p>}
      {action}
    </div>
  );
}

/* ---- Money ------------------------------------------------------------- */

/** Prices are shown with tabular figures so columns of them line up. */
export function Money({ value }: { value: string | number }) {
  const amount = typeof value === "number" ? value : Number(value);
  const text = Number.isFinite(amount)
    ? amount.toLocaleString("ru-RU", {
        minimumFractionDigits: 2,
        maximumFractionDigits: 2,
      })
    : String(value);

  return <span className="tabular">{text}&nbsp;с.</span>;
}
