"use client";

import { useState } from "react";
import { api, RequestError } from "@/lib/api";
import { Button, Dialog, Field, TextArea } from "@/components/ui";
import type { CatalogueProduct } from "@/lib/types";

/**
 * The composition, as printed on the box.
 *
 * A textarea and nothing else, and the plainness is the design. The shop does
 * not hold an INCI list in any structured form; what it holds is a person
 * standing at a shelf with a jar in one hand, and the only thing that person
 * can do accurately is retype the line off the label. A form that asked them
 * to split it into rows, normalise the names or mark concentrations would be
 * filled in wrongly or, far more likely, not filled in at all — and an empty
 * field is exactly the state this screen exists to get rid of.
 *
 * Order is preserved because INCI is sorted by concentration, so the text goes
 * to the server the way it was typed, minus the whitespace at the ends. What
 * the assistant later reads back to a buyer is this string, verbatim.
 *
 * Emptying it is allowed on purpose. Somebody who typed the wrong jar's list
 * has to be able to take it back, and leaving a wrong composition in the
 * database because the form refuses a blank is the worse of the two failures:
 * the assistant will read it out to a customer with an allergy.
 */
export function IngredientsDialog({
  product,
  onSaved,
  onClose,
}: {
  product: CatalogueProduct;
  onSaved: (updated: CatalogueProduct) => void;
  onClose: () => void;
}) {
  const [text, setText] = useState(product.ingredients ?? "");
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const dirty = text.trim() !== (product.ingredients ?? "").trim();

  async function save() {
    setSaving(true);
    try {
      const updated = await api.setIngredients(product.id, text.trim());
      setError(null);
      onSaved(updated);
      onClose();
    } catch (err) {
      setError(
        err instanceof RequestError ? err.message : "Не удалось сохранить состав",
      );
    } finally {
      setSaving(false);
    }
  }

  return (
    <Dialog
      title="Состав"
      wide
      onClose={onClose}
      footer={
        <>
          <Button variant="secondary" onClick={onClose} disabled={saving}>
            Отмена
          </Button>
          <Button variant="primary" onClick={() => void save()} disabled={saving || !dirty}>
            {saving ? "Сохраняем…" : "Сохранить"}
          </Button>
        </>
      }
    >
      <p className="text-sm">{product.name}</p>

      {error && (
        <p className="notice notice-danger" role="alert">
          {error}
        </p>
      )}

      <Field
        label="Полный список ингредиентов"
        hint="Одной строкой, в том же порядке, что на упаковке — он идёт по убыванию концентрации. Ассистент читает его покупателю дословно; чего здесь нет, того для него нет."
      >
        {(id) => (
          <TextArea
            id={id}
            value={text}
            rows={10}
            maxLength={2000}
            disabled={saving}
            placeholder="Aqua, Glycerin, Sodium Hyaluronate, Panthenol, Squalane, Phenoxyethanol, Parfum"
            onChange={(event) => setText(event.target.value)}
          />
        )}
      </Field>

      <p className="faint text-sm">
        {text.trim().length > 0
          ? `${text.trim().length} из 2000 символов`
          : "Пусто — на вопрос о составе ассистент честно ответит, что он не указан и напечатан на упаковке."}
      </p>
    </Dialog>
  );
}
