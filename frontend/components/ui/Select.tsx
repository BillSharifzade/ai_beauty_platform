"use client";

import {
  useCallback,
  useEffect,
  useId,
  useRef,
  useState,
  type KeyboardEvent,
} from "react";
import { CheckIcon } from "../icons";
import GlassSurface from "./GlassSurface";

export interface SelectOption {
  value: string;
  label: string;
  hint?: string;
}

interface SelectProps {
  id?: string;
  value: string;
  options: SelectOption[];
  onChange: (value: string) => void;
  placeholder?: string;
  disabled?: boolean;
  "aria-label"?: string;
}

/**
 * A select that belongs to this interface.
 *
 * The native control cannot be styled: its popup is drawn by the operating
 * system, so it ignores the palette, the radii and the dark theme, and looks
 * like a visitor from another program. This is a listbox that reads the same
 * as everything around it — and keeps the keyboard behaviour people expect
 * from a select, because that is the part of the native control worth having.
 */
export function Select({
  id,
  value,
  options,
  onChange,
  placeholder = "— выберите —",
  disabled,
  "aria-label": ariaLabel,
}: SelectProps) {
  const [open, setOpen] = useState(false);
  const [active, setActive] = useState(() =>
    Math.max(0, options.findIndex((option) => option.value === value)),
  );

  const root = useRef<HTMLDivElement>(null);
  const list = useRef<HTMLUListElement>(null);
  const listId = useId();

  const selected = options.find((option) => option.value === value);

  const close = useCallback((focusTrigger = true) => {
    setOpen(false);
    if (focusTrigger) {
      root.current?.querySelector("button")?.focus();
    }
  }, []);

  const pick = useCallback(
    (index: number) => {
      const option = options[index];
      if (!option) return;
      onChange(option.value);
      close();
    },
    [close, onChange, options],
  );

  // Clicking anywhere else closes it, the way a real select does.
  useEffect(() => {
    if (!open) return;

    const onPointerDown = (event: PointerEvent) => {
      if (!root.current?.contains(event.target as Node)) {
        setOpen(false);
      }
    };

    document.addEventListener("pointerdown", onPointerDown);
    return () => document.removeEventListener("pointerdown", onPointerDown);
  }, [open]);

  // Keep the highlighted option in view when moving with the keyboard.
  useEffect(() => {
    if (!open) return;
    list.current
      ?.querySelector<HTMLElement>('[data-active="true"]')
      ?.scrollIntoView({ block: "nearest" });
  }, [active, open]);

  const openAt = (index: number) => {
    setActive(Math.max(0, index));
    setOpen(true);
  };

  const onKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    if (disabled) return;

    switch (event.key) {
      case "ArrowDown":
        event.preventDefault();
        if (!open) {
          openAt(options.findIndex((option) => option.value === value));
        } else {
          setActive((current) => Math.min(current + 1, options.length - 1));
        }
        break;

      case "ArrowUp":
        event.preventDefault();
        if (!open) {
          openAt(options.findIndex((option) => option.value === value));
        } else {
          setActive((current) => Math.max(current - 1, 0));
        }
        break;

      case "Home":
        if (open) {
          event.preventDefault();
          setActive(0);
        }
        break;

      case "End":
        if (open) {
          event.preventDefault();
          setActive(options.length - 1);
        }
        break;

      case "Enter":
      case " ":
        event.preventDefault();
        if (open) {
          pick(active);
        } else {
          openAt(options.findIndex((option) => option.value === value));
        }
        break;

      case "Escape":
        if (open) {
          event.preventDefault();
          event.stopPropagation();
          close();
        }
        break;

      case "Tab":
        if (open) close(false);
        break;

      default:
        // Type-ahead: jumping to "м" is how people actually use a long list.
        if (event.key.length === 1) {
          const from = open ? active + 1 : 0;
          const index = findByPrefix(options, event.key, from);
          if (index >= 0) {
            setActive(index);
            if (!open) setOpen(true);
          }
        }
    }
  };

  return (
    <div className="select" ref={root} onKeyDown={onKeyDown}>
      <button
        type="button"
        id={id}
        className="select-trigger"
        disabled={disabled}
        aria-haspopup="listbox"
        aria-expanded={open}
        aria-controls={open ? listId : undefined}
        aria-label={ariaLabel}
        onClick={() =>
          open
            ? close(false)
            : openAt(options.findIndex((option) => option.value === value))
        }
      >
        <span className={selected ? "select-value" : "select-value faint"}>
          {selected?.label ?? placeholder}
        </span>
        <ChevronIcon />
      </button>

      {open && (
        <GlassSurface
          as="ul"
          borderRadius={14}
          backgroundOpacity={0.86}
          saturation={1.7}
          displace={8}
          className="select-list"
          id={listId}
          role="listbox"
          ref={list}
          tabIndex={-1}
          aria-activedescendant={`${listId}-${active}`}
        >
          {options.map((option, index) => (
            <li
              key={option.value}
              id={`${listId}-${index}`}
              role="option"
              aria-selected={option.value === value}
              data-active={index === active}
              className="select-option"
              onPointerEnter={() => setActive(index)}
              onClick={() => pick(index)}
            >
              <span className="select-option-body">
                <span>{option.label}</span>
                {option.hint && <span className="faint text-sm">{option.hint}</span>}
              </span>
              {option.value === value && <CheckIcon size={16} />}
            </li>
          ))}
        </GlassSurface>
      )}
    </div>
  );
}

function findByPrefix(
  options: SelectOption[],
  key: string,
  from: number,
): number {
  const needle = key.toLowerCase();

  for (let step = 0; step < options.length; step++) {
    const index = (from + step) % options.length;
    if (options[index]?.label.toLowerCase().startsWith(needle)) {
      return index;
    }
  }
  return -1;
}

function ChevronIcon() {
  return (
    <svg width="14" height="14" viewBox="0 0 16 16" fill="none" aria-hidden="true">
      <path
        d="M4 6.5L8 10.5L12 6.5"
        stroke="currentColor"
        strokeWidth="1.6"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </svg>
  );
}
