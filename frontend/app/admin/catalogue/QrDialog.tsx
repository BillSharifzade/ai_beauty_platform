"use client";

import { useEffect, useState } from "react";
import QRCode from "qrcode";
import { Button, Dialog } from "@/components/ui";
import type { CatalogueProduct } from "@/lib/types";

/**
 * The code that goes on the shelf.
 *
 * It encodes an id — `/app?product=<id>` — and deliberately not a name or a
 * price. A label is printed once and lives on a shelf for months; a name
 * printed into it is wrong the first time the shop renames the product, and a
 * price is wrong by the next markdown. The id is the only part that does not
 * expire.
 *
 * The origin comes from the browser rather than from configuration. This app
 * has no notion of its own public address — every call it makes is relative —
 * and the person printing the label is standing on the same origin the buyer
 * will land on. Reading it off the address bar is both simpler and harder to
 * get wrong than a variable somebody has to remember to set.
 */
export function QrDialog({
  product,
  onClose,
}: {
  product: CatalogueProduct;
  onClose: () => void;
}) {
  const [png, setPng] = useState<string | null>(null);
  const [error, setError] = useState(false);

  const url = `${window.location.origin}/app?product=${product.id}`;

  useEffect(() => {
    let alive = true;

    QRCode.toDataURL(url, {
      // Correction level M and a wide quiet zone, because this is printed
      // small and read off a shelf under shop lighting by a phone held at an
      // angle. A denser code that scans on the first try beats a smaller one
      // the customer gives up on.
      errorCorrectionLevel: "M",
      margin: 2,
      width: 512,
      color: { dark: "#000000", light: "#ffffff" },
    })
      .then((data) => {
        if (alive) setPng(data);
        return data;
      })
      .catch(() => {
        if (alive) setError(true);
      });

    return () => {
      alive = false;
    };
  }, [url]);

  return (
    <Dialog
      title="QR-код на полку"
      onClose={onClose}
      footer={
        <>
          {png && (
            // Named after the product so a folder of fifty labels can still be
            // matched to fifty shelves.
            <a
              className="btn btn-secondary btn-sm"
              href={png}
              download={`qr-${product.id}.png`}
            >
              Скачать
            </a>
          )}
          <Button variant="primary" onClick={onClose}>
            Готово
          </Button>
        </>
      }
    >
      <p className="text-sm">{product.name}</p>

      {error ? (
        <p className="notice notice-danger" role="alert">
          Не удалось построить код.
        </p>
      ) : png ? (
        // Not next/image: the source is a data: URI built in the browser a
        // moment ago. There is nothing for the optimizer to fetch, cache or
        // resize, and routing a base64 string through it would only cost a
        // round trip to render a picture we already hold.
        // eslint-disable-next-line @next/next/no-img-element
        <img
          src={png}
          alt={`QR-код на товар ${product.name}`}
          width={256}
          height={256}
          style={{ display: "block", margin: "0 auto", imageRendering: "pixelated" }}
        />
      ) : (
        <span className="spinner" aria-label="Загрузка" />
      )}

      <p className="faint text-sm">
        Покупатель наводит камеру и попадает в чат с вопросом об этом товаре.
        Ссылка: <code>{url}</code>
      </p>
    </Dialog>
  );
}
