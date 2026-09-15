"use client";

import { useId, useState, type FormEvent } from "react";
import { ThemeToggle } from "@/components/ThemeToggle";
import { rememberUser } from "@/lib/session";
import { api, RequestError } from "@/lib/api";
import type { User } from "@/lib/types";
import { Button, Field } from "@/components/ui";
import { Brand } from "@/components/Brand";
import { ArrowRightIcon, EyeIcon, EyeOffIcon } from "@/components/icons";
import GlassSurface from "@/components/ui/GlassSurface";

/*
 * The sign-in page.
 *
 * Nothing is borrowed for the backdrop: the one image is the mark itself —
 * the L and its light — drawn at the size of the viewport in the flat brand
 * colour and drifting slowly behind the glass, so the glass has a crisp
 * edge to bend. In the dark theme it is the lit sign above the door.
 *
 * Every account is a Tajik number (the store's whole book is +992), so the
 * country code is a fixed chip and the person types the nine digits after it.
 */

const COUNTRY = "992";
const NATIONAL = 9;

/** The digits after +992, at most nine; a pasted full number loses its code. */
function nationalDigits(raw: string): string {
  let digits = raw.replace(/\D/g, "");
  if (digits.length > NATIONAL && digits.startsWith(COUNTRY)) {
    digits = digits.slice(COUNTRY.length);
  }
  return digits.slice(0, NATIONAL);
}

/** «90 000 00 01» — grouped the way the shop prints its own numbers. */
function groupNational(digits: string): string {
  return [digits.slice(0, 2), digits.slice(2, 5), digits.slice(5, 7), digits.slice(7, 9)]
    .filter(Boolean)
    .join(" ");
}

type Mode = "login" | "register";

export function AuthForm({ onSignedIn }: { onSignedIn: (user: User) => void }) {
  const [mode, setMode] = useState<Mode>("login");
  const [digits, setDigits] = useState("");
  const [password, setPassword] = useState("");
  const [shown, setShown] = useState(false);
  const [name, setName] = useState("");

  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [fields, setFields] = useState<Record<string, string>>({});

  const tabsId = useId();
  const registering = mode === "register";
  const phoneText = groupNational(digits);

  const switchMode = (next: Mode) => {
    if (next === mode) return;
    setMode(next);
    setError(null);
    setFields({});
  };

  const onPhone = (raw: string) => {
    let next = nationalDigits(raw);
    // Backspace over a space between groups: the digits did not change, so
    // take the digit before the space instead of doing nothing.
    if (raw.length < phoneText.length && next === digits) {
      next = digits.slice(0, -1);
    }
    setDigits(next);
  };

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    if (busy) return;

    if (digits.length < NATIONAL) {
      setError(null);
      setFields({ phone: `После +${COUNTRY} нужно ${NATIONAL} цифр` });
      return;
    }

    setBusy(true);
    setError(null);
    setFields({});

    const phone = COUNTRY + digits;
    try {
      const response = registering
        ? await api.register(phone, password, name)
        : await api.login(phone, password);
      rememberUser(response.user);
      onSignedIn(response.user);
    } catch (err) {
      if (err instanceof RequestError) {
        setError(err.message);
        setFields(err.fields ?? {});
      } else {
        setError("Не удалось связаться с сервисом");
      }
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="auth" data-mode={mode}>
      <header className="auth-top">
        <Brand size={30} />
        <ThemeToggle size="sm" />
      </header>

      <div className="auth-stage">
        <div className="auth-hero">
          <h1 className="auth-title">
            Расскажите,
            <br />
            что нужно
            <br />
            вашей коже.
          </h1>
          <p className="auth-lead">
            Ассистент подберёт уход и макияж из того, что сейчас стоит на полках
            магазина.
          </p>
        </div>

        <div className="auth-panel">
          {/* The mark's glyph — the same L and dot as the 28px mark, outlined. */}
          <svg className="auth-ring" viewBox="0 0 64 64" aria-hidden="true">
            <path
              d="M22 17v25a5 5 0 0 0 5 5h17"
              fill="none"
              stroke="currentColor"
              strokeWidth="1.5"
              strokeLinecap="round"
              strokeLinejoin="round"
            />
            <circle cx="40" cy="28" r="5.5" fill="currentColor" />
          </svg>

          <GlassSurface
            as="form"
            className="auth-card"
            onSubmit={submit}
            borderRadius={28}
            backgroundOpacity={0.66}
            saturation={1.4}
            displace={3}
            aria-labelledby={`${tabsId}-${mode}`}
          >
            <div className="auth-tabs" role="tablist" aria-label="Вход или регистрация">
              <span className="auth-tabs-thumb" aria-hidden="true" />
              <button
                type="button"
                role="tab"
                id={`${tabsId}-login`}
                aria-selected={!registering}
                onClick={() => switchMode("login")}
              >
                Вход
              </button>
              <button
                type="button"
                role="tab"
                id={`${tabsId}-register`}
                aria-selected={registering}
                onClick={() => switchMode("register")}
              >
                Регистрация
              </button>
            </div>

            <div className="auth-fields">
              <Field label="Телефон" error={fields.phone}>
                {(id) => (
                  <div className="auth-phone" data-invalid={fields.phone ? "" : undefined}>
                    <span className="auth-phone-code" aria-hidden="true">
                      +{COUNTRY}
                    </span>
                    <input
                      id={id}
                      className="auth-phone-input"
                      type="tel"
                      inputMode="numeric"
                      autoComplete="tel-national"
                      value={phoneText}
                      onChange={(event) => onPhone(event.target.value)}
                      placeholder="90 000 00 00"
                      aria-invalid={Boolean(fields.phone)}
                      aria-describedby={`${tabsId}-code`}
                      required
                    />
                    <span id={`${tabsId}-code`} hidden>
                      Код страны +{COUNTRY} уже подставлен
                    </span>
                  </div>
                )}
              </Field>

              <div className="auth-reveal" data-open={registering || undefined} inert={!registering}>
                <div className="auth-reveal-inner">
                  <Field label="Имя" hint="Необязательно" error={fields.name}>
                    {(id) => (
                      <input
                        id={id}
                        className="field-input"
                        autoComplete="name"
                        value={name}
                        onChange={(event) => setName(event.target.value)}
                      />
                    )}
                  </Field>
                </div>
              </div>

              <Field
                label="Пароль"
                hint={registering ? "Не короче 6 символов" : undefined}
                error={fields.password}
              >
                {(id) => (
                  <div className="auth-secret">
                    <input
                      id={id}
                      className="field-input"
                      type={shown ? "text" : "password"}
                      autoComplete={registering ? "new-password" : "current-password"}
                      value={password}
                      onChange={(event) => setPassword(event.target.value)}
                      aria-invalid={Boolean(fields.password)}
                      required
                    />
                    <button
                      type="button"
                      className="auth-eye"
                      aria-label={shown ? "Скрыть пароль" : "Показать пароль"}
                      aria-pressed={shown}
                      onClick={() => setShown((s) => !s)}
                    >
                      {shown ? <EyeOffIcon /> : <EyeIcon />}
                    </button>
                  </div>
                )}
              </Field>
            </div>

            {error && (
              <p className="notice notice-danger auth-notice" role="alert">
                {error}
              </p>
            )}

            <Button type="submit" variant="primary" busy={busy} className="auth-submit">
              {registering ? "Создать аккаунт" : "Войти"}
              {!busy && <ArrowRightIcon />}
            </Button>
          </GlassSurface>
        </div>
      </div>
    </div>
  );
}
