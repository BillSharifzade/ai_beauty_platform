"use client";

import { ThemeToggle } from "@/components/ThemeToggle";
import { rememberUser } from "@/lib/session";
import { useState, type FormEvent } from "react";
import { api, RequestError } from "@/lib/api";
import type { User } from "@/lib/types";
import { Button, Field, TextInput } from "@/components/ui";
import { Mark } from "@/components/Brand";

export function AuthForm({ onSignedIn }: { onSignedIn: (user: User) => void }) {
  const [mode, setMode] = useState<"login" | "register">("login");
  const [phone, setPhone] = useState("");
  const [password, setPassword] = useState("");
  const [name, setName] = useState("");

  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [fields, setFields] = useState<Record<string, string>>({});

  const registering = mode === "register";

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    if (busy) return;

    setBusy(true);
    setError(null);
    setFields({});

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
    <div className="auth">
      <div className="auth-corner">
        <ThemeToggle compact />
      </div>
      <form className="auth-card" onSubmit={submit}>
        <div className="auth-head">
          <Mark size={56} className="brand-mark" title="" />
          <h1>{registering ? "Регистрация" : "Вход"}</h1>
          <p>
            Ассистент Hayat Beauty: расскажите, что нужно вашей коже — подберу
            из того, что есть на полке.
          </p>
        </div>

        <Field label="Телефон" error={fields.phone}>
          {(id) => (
            <TextInput
              id={id}
              type="tel"
              inputMode="tel"
              autoComplete="tel"
              value={phone}
              onChange={(event) => setPhone(event.target.value)}
              placeholder="992 900 00 00"
              aria-invalid={Boolean(fields.phone)}
              required
            />
          )}
        </Field>

        {registering && (
          <Field label="Имя" hint="Необязательно" error={fields.name}>
            {(id) => (
              <TextInput
                id={id}
                autoComplete="name"
                value={name}
                onChange={(event) => setName(event.target.value)}
              />
            )}
          </Field>
        )}

        <Field
          label="Пароль"
          hint={registering ? "Не короче 6 символов" : undefined}
          error={fields.password}
        >
          {(id) => (
            <TextInput
              id={id}
              type="password"
              autoComplete={registering ? "new-password" : "current-password"}
              value={password}
              onChange={(event) => setPassword(event.target.value)}
              aria-invalid={Boolean(fields.password)}
              required
            />
          )}
        </Field>

        {error && (
          <p className="notice notice-danger" role="alert">
            {error}
          </p>
        )}

        <Button type="submit" variant="primary" busy={busy}>
          {registering ? "Зарегистрироваться" : "Войти"}
        </Button>

        <p className="auth-switch">
          {registering ? "Уже есть аккаунт?" : "Ещё нет аккаунта?"}{" "}
          <button
            type="button"
            className="link-button"
            onClick={() => {
              setMode(registering ? "login" : "register");
              setError(null);
              setFields({});
            }}
          >
            {registering ? "Войти" : "Зарегистрироваться"}
          </button>
        </p>
      </form>
    </div>
  );
}
