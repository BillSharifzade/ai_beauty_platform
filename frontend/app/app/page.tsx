"use client";

import { Suspense } from "react";
import { useSearchParams } from "next/navigation";
import { useSession } from "@/lib/session";
import { AuthForm } from "@/components/AuthForm";
import { PageLoading } from "@/components/PageLoading";
import { Workspace } from "@/components/chat/Workspace";


/**
 * The chat, optionally opened on one product.
 *
 * `?product=<id>` is what a QR code on a shelf resolves to. The buyer is
 * holding a jar and wants to know about that jar, and typing its name off the
 * box is exactly the friction the code exists to remove.
 *
 * It is read here rather than inside the chat because `useSearchParams` opts
 * the whole subtree out of static rendering, and the Suspense boundary that
 * contains that has to sit above whatever reads it.
 */
function Chat() {
  const { user, checking, setUser } = useSession();

  const params = useSearchParams();
  const raw = params.get("product");
  const productId = raw && /^\d+$/.test(raw) ? Number(raw) : null;

  if (checking) {
    return <PageLoading />;
  }

  if (!user) {
    // The product survives the sign-in: the param is still in the URL when the
    // form swaps itself for the chat, and the effect that acts on it runs
    // then. A buyer who scanned a code and had to log in should not have to
    // scan it again.
    return <AuthForm onSignedIn={setUser} />;
  }

  return (
    <Workspace
      user={user}
      productId={productId}
      onSignedOut={() => setUser(null)}
    />
  );
}

export default function Home() {
  return (
    <Suspense fallback={<PageLoading />}>
      <Chat />
    </Suspense>
  );
}
