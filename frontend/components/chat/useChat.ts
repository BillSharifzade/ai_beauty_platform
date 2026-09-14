"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { api, RequestError } from "@/lib/api";
import type {
  Cart,
  ChatMessage,
  Refinement,
  SendMessageResponse,
  SessionStage,
  SessionSummary,
  VisionResult,
  CartOptions,
} from "@/lib/types";

/**
 * All of the chat's state in one place.
 *
 * The view used to hold eleven pieces of state and every request inline, which
 * made it impossible to see which of them could disagree with each other. Here
 * the rule is visible: the cart always comes from the server, never from local
 * edits, so what the buyer sees is what was actually stored.
 */
export function useChat(onSignedOut: () => void) {
  const [sessions, setSessions] = useState<SessionSummary[]>([]);
  const [activeId, setActiveId] = useState<number | null>(null);
  const [title, setTitle] = useState(NEW_CHAT_TITLE);
  const [messages, setMessages] = useState<ChatMessage[]>([]);
  const [cart, setCart] = useState<Cart | null>(null);
  const [refinement, setRefinement] = useState<Refinement | null>(null);

  // Which of the four states this chat is in. It comes from the server on
  // every turn rather than being guessed from which fields arrived: "a basket
  // and no question means we must be at the basket" stops being true the
  // moment somebody edits a list that already has one.
  const [stage, setStage] = useState<SessionStage>("clarifying");

  const [origin, setOrigin] = useState<string | undefined>();
  const [disclaimer, setDisclaimer] = useState<string | undefined>();

  // What the last photograph turned out to be, and where in the conversation
  // it was read. The card is not a message — nothing about it is stored — so
  // without the anchor it has no place of its own and is drawn after whatever
  // the transcript ends with, which meant it slid downwards ahead of every
  // sentence the buyer wrote afterwards and stayed under their nose all
  // session. The count is the number of messages that stood above it.
  const [vision, setVision] = useState<VisionResult | null>(null);
  const [visionAt, setVisionAt] = useState(0);

  const [sending, setSending] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const scrollRef = useRef<HTMLDivElement>(null);

  const refreshSessions = useCallback(async () => {
    try {
      setSessions(await api.listSessions());
    } catch {
      // The history is a convenience; failing to load it must not block the
      // chat itself.
    }
  }, []);

  useEffect(() => {
    void refreshSessions();
  }, [refreshSessions]);

  // Scrolls when the conversation grows, and only then. Following the cart as
  // well meant that picking a different product — which replaces the cart —
  // yanked the page to the bottom, away from the list being edited.
  useEffect(() => {
    const node = scrollRef.current;
    if (node) node.scrollTop = node.scrollHeight;
  }, [messages.length, sending]);

  const startNewChat = useCallback(() => {
    setActiveId(null);
    setTitle(NEW_CHAT_TITLE);
    setMessages([]);
    setCart(null);
    setRefinement(null);
    setStage("clarifying");
    setOrigin(undefined);
    setDisclaimer(undefined);
    setVision(null);
    setError(null);
  }, []);

  const openSession = useCallback(async (id: number) => {
    setError(null);
    setRefinement(null);
    setOrigin(undefined);
    setDisclaimer(undefined);

    // The anchor counts messages in the chat the photograph was shown in, and
    // means nothing in another one.
    setVision(null);

    try {
      const detail = await api.getSession(id);
      setActiveId(id);
      setTitle(detail.session.title || "Без названия");
      setMessages(detail.messages);
      setCart(detail.cart ?? null);
      setStage(detail.session.stage);
    } catch (err) {
      setError(messageOf(err, "Не удалось открыть чат"));
    }
  }, []);

  // The one place the assistant speaks first.
  //
  // Asked for on mount rather than pushed, because there is no socket here and
  // adding one for a message that is due at most once a day would be a great
  // deal of machinery for a shampoo. The server decides whether anything is
  // due, writes it, and answers with the chat it landed in; this only opens
  // that chat. Nothing on the client decides what is said or whether it is
  // said — a client that could decide would be a client that could nag.
  const greeted = useRef(false);
  useEffect(() => {
    if (greeted.current) return;
    greeted.current = true;

    void api
      .nudge()
      .then(async (response) => {
        if (!response.delivered || !response.session_id) return;
        void refreshSessions();
        await openSession(response.session_id);
      })
      .catch(() => {
        // A reminder is a courtesy. Failing to fetch one is not something the
        // buyer asked for and not something they should be told about.
      });
  }, [openSession, refreshSessions]);

  /**
   * A photograph came back read. It takes its place at the end of the
   * transcript as it stands now, and stays there while the conversation goes
   * on below it, exactly as a message would.
   */
  const showVision = useCallback(
    (result: VisionResult) => {
      setVision(result);
      setVisionAt(messages.length);
    },
    [messages.length],
  );

  const dismissVision = useCallback(() => setVision(null), []);

  const applyResponse = useCallback((response: SendMessageResponse) => {
    setOrigin(response.origin);
    setDisclaimer(response.disclaimer);
    setRefinement(response.refinement ?? null);
    setStage(response.stage);

    // A question turn carries no basket. Leaving the previous one on screen
    // would look like an answer to a question that has not been asked yet.
    if (response.type === "question") {
      setMessages((current) => [
        ...current,
        {
          id: -Date.now() - 1,
          role: "assistant",
          content: response.refinement?.question ?? "Уточните, пожалуйста.",
          created_at: new Date().toISOString(),
        },
      ]);
      return;
    }

    // A list waiting to be approved. It keeps the server's own message id
    // rather than a placeholder, because the approval button sends that id
    // back: a basket must only ever be assembled from the list that was
    // actually on screen.
    if (response.type === "plan") {
      setMessages((current) => [
        ...current,
        {
          id: response.message_id ?? -Date.now() - 1,
          role: "assistant",
          content: response.reply ?? "Проверьте список:",
          plan: response.plan,
          created_at: new Date().toISOString(),
        },
      ]);
      return;
    }

    // Nothing was assembled, so there is no basket to swap in — and the one
    // already on screen belongs to an earlier request that is still valid.
    // Only the explanation is appended.
    if (response.type === "nothing") {
      setMessages((current) => [
        ...current,
        {
          id: -Date.now() - 1,
          role: "assistant",
          content: response.reply ?? "Не получилось собрать список.",
          created_at: new Date().toISOString(),
        },
      ]);
      return;
    }

    setCart(response.cart ?? null);

    setMessages((current) => [
      ...current,
      {
        id: -Date.now() - 1,
        role: "assistant",
        content: replyFor(response),
        cart_id: response.cart?.id,
        created_at: new Date().toISOString(),
      },
    ]);
  }, []);

  const send = useCallback(
    async (text: string) => {
      const content = text.trim();
      if (!content || sending) return;

      setError(null);
      setSending(true);
      setRefinement(null);

      // Shown immediately with a negative id so it cannot collide with a real
      // one; the server's copy replaces it on the next load.
      const optimistic: ChatMessage = {
        id: -Date.now(),
        role: "user",
        content,
        created_at: new Date().toISOString(),
      };
      setMessages((current) => [...current, optimistic]);

      try {
        let sessionId = activeId;
        if (sessionId === null) {
          const created = await api.createSession();
          sessionId = created.id;
          setActiveId(sessionId);
          setTitle(content.slice(0, 48));
        }

        const response = await api.sendMessage(sessionId, content);
        applyResponse(response);
        void refreshSessions();
      } catch (err) {
        setError(messageOf(err, "Не удалось отправить сообщение"));
      } finally {
        setSending(false);
      }
    },
    [activeId, applyResponse, refreshSessions, sending],
  );

  /** A turn the buyer starts with a button rather than with words. */
  const act = useCallback(
    async (run: () => Promise<SendMessageResponse>, fallback: string) => {
      if (sending) return;

      setError(null);
      setSending(true);
      try {
        applyResponse(await run());
        void refreshSessions();
      } catch (err) {
        setError(messageOf(err, fallback));
      } finally {
        setSending(false);
      }
    },
    [applyResponse, refreshSessions, sending],
  );

  /**
   * Agreement to a list, and the only thing that assembles a basket.
   *
   * It sends the id of the message it agrees to. Typing "да" does not reach
   * here at all: a sentence can be a yes and a correction at the same time
   * ("да, только без моркови"), and a button cannot.
   */
  const approvePlan = useCallback(
    (messageId: number) => {
      if (activeId === null) return;
      return act(
        () => api.approvePlan(activeId, messageId),
        "Не удалось собрать корзину",
      );
    },
    [act, activeId],
  );

  /** Ends the questions early. Not agreement — the list still has to be
   *  approved afterwards. */
  const skipQuestions = useCallback(() => {
    if (activeId === null) return;
    return act(() => api.skipQuestions(activeId), "Не удалось показать список");
  }, [act, activeId]);

  /** Every cart edit follows the same shape: run it, take the server's cart. */
  const mutate = useCallback(async (run: () => Promise<Cart>) => {
    setBusy(true);
    setError(null);
    try {
      setCart(await run());
    } catch (err) {
      setError(messageOf(err, "Не удалось изменить список"));
    } finally {
      setBusy(false);
    }
  }, []);

  const confirmCart = useCallback(async (redeemPoints = 0, options?: CartOptions) => {
    if (activeId === null) return false;

    setBusy(true);
    setError(null);
    try {
      const response = await api.confirmCart(activeId, redeemPoints, options);
      setCart(response.cart);

      // The chat closes here. The composer reads this and stops accepting
      // anything, which is the whole point of confirming.
      setStage(response.stage);
      setRefinement(null);

      void refreshSessions();
      return true;
    } catch (err) {
      setError(messageOf(err, "Не удалось подтвердить список"));
      return false;
    } finally {
      setBusy(false);
    }
  }, [activeId, refreshSessions]);

  /**
   * Starts a fresh chat for the positions a closed basket never bought.
   *
   * The old chat stays closed — that is what confirming meant — so the way
   * forward is a new one, opened with the list already proposed.
   */
  const spinoff = useCallback(async () => {
    if (activeId === null) return;

    setBusy(true);
    setError(null);
    try {
      const created = await api.spinoff(activeId);
      await openSession(created.session.id);
      void refreshSessions();
    } catch (err) {
      setError(messageOf(err, "Не удалось начать новый чат"));
    } finally {
      setBusy(false);
    }
  }, [activeId, openSession, refreshSessions]);

  const removeSession = useCallback(
    async (id: number) => {
      try {
        await api.deleteSession(id);
        if (id === activeId) startNewChat();
        void refreshSessions();
      } catch {
        setError("Не удалось удалить чат");
      }
    },
    [activeId, refreshSessions, startNewChat],
  );

  const signOut = useCallback(async () => {
    try {
      await api.logout();
    } finally {
      onSignedOut();
    }
  }, [onSignedOut]);

  return {
    sessions,
    activeId,
    title,
    messages,
    cart,
    refinement,
    stage,
    origin,
    disclaimer,
    sending,
    busy,
    error,
    scrollRef,
    vision,
    visionAt,

    send,
    showVision,
    dismissVision,
    approvePlan,
    skipQuestions,
    spinoff,
    openSession,
    startNewChat,
    removeSession,
    signOut,
    confirmCart,
    sessionId: activeId,
    clearError: () => setError(null),

    selectProduct: (itemId: number, productId: number, qty?: number) =>
      mutate(() => api.selectProduct(itemId, productId, qty)),
    excludeItem: (itemId: number, excluded: boolean) =>
      mutate(() => api.excludeItem(itemId, excluded)),
    addAlternative: (itemId: number, productId: number) =>
      mutate(() => api.addAlternative(itemId, productId)),
    deleteItem: (itemId: number) => mutate(() => api.deleteItem(itemId)),
    clearCart: () =>
      activeId === null ? undefined : mutate(() => api.clearCart(activeId)),
  };
}

export const NEW_CHAT_TITLE = "Новый вопрос";

/**
 * What the assistant says over an assembled basket.
 *
 * The server's own sentence, always — it is the one written into the chat
 * history, it names the products that actually went in, and it is the only
 * side that knows whether anything moved at all. This used to compose its own
 * out of `added` and the number of goals, and that version had no branch for
 * the approval that changed nothing: every position was already in the basket,
 * the stored message said so, and the screen said "Добавил в список:".
 *
 * The fallback is for a response that carries no reply, and says only what can
 * be read off the basket itself.
 */
function replyFor(response: SendMessageResponse): string {
  if (response.reply) return response.reply;

  const cart = response.cart;
  if (!cart || cart.item_count === 0) {
    return "Список собрал, но в наличии нет ни одной позиции — ни в одном из подключённых магазинов.";
  }
  return "Собрал список:";
}

function messageOf(error: unknown, fallback: string): string {
  return error instanceof RequestError ? error.message : fallback;
}
