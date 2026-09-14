"use client";

import { useEffect, useRef, useState } from "react";
import { api } from "@/lib/api";
import type { ChatMessage, Suggestion, User } from "@/lib/types";
import { CartIcon, MenuIcon } from "@/components/icons";
import { Mark } from "@/components/Brand";
import { Button } from "@/components/ui";
import { CartView } from "./CartView";
import { Composer } from "./Composer";
import { VisionCard } from "./VisionCard";
import { PlanCard } from "./PlanCard";
import { ReceiptModal } from "./ReceiptModal";
import { Sidebar } from "./Sidebar";
import { LifecycleBanner } from "@/components/LifecycleBanner";
import { useChat } from "./useChat";
import GlassSurface from "@/components/ui/GlassSurface";
import { VoteBar } from "./VoteBar";
import { reportVitals } from "@/lib/vitals";
import { Recommendations } from "@/components/Recommendations";

// The examples do two jobs: they show what can be asked, and they teach the
// shape of a good request. So they are specific — a budget, a skin type, an
// ingredient — because "подбери уход" is exactly the vague prompt that makes
// the assistant ask three questions before it can help.
const SUGGESTIONS = [
  "Кожа сухая, стягивает после умывания — что взять",
  "Какие духи у вас есть",
  "Сыворотка с ниацинамидом до 200 сомони",
  "Подарок маме, бюджет 500",
  "Высыпания на подбородке — чем умываться",
  "Еду на море — что нужно для защиты",
];

// Shown only for a list the model had no part in. Since an empty answer from
// the model no longer degrades to keyword splitting, reaching this notice
// really does mean the model was unreachable.
const ORIGIN_NOTICE: Record<string, string> = {
  keywords:
    "Помощник сейчас недоступен, поэтому запрос разобран по словам — список может быть неполным.",
};

/**
 * The chips: what the shop is asked most, and what this person is likely to
 * want, read once per open. The fixed six are the floor until the answer
 * arrives or when it does not.
 */
function useSuggestions(): Suggestion[] {
  const [chips, setChips] = useState<Suggestion[]>(
    SUGGESTIONS.map((text) => ({ text, kind: "default" as const })),
  );
  useEffect(() => {
    let alive = true;
    void api.event("app_open", { screen: "chat" });
    reportVitals("chat");
    api
      .suggestions()
      .then((items) => {
        if (alive && items.length > 0) setChips(items);
      })
      .catch(() => {});
    return () => {
      alive = false;
    };
  }, []);
  return chips;
}

export function Workspace({
  user,
  productId,
  onSignedOut,
}: {
  user: User;
  /** Set when the buyer arrived from a QR code on the shelf. */
  productId?: number | null;
  onSignedOut: () => void;
}) {
  const suggestions = useSuggestions();
  const chat = useChat(onSignedOut);
  const [menuOpen, setMenuOpen] = useState(false);
  const [collapsed, setCollapsed] = useState(false);
  const [receiptOpen, setReceiptOpen] = useState(false);

  const cart = chat.cart;
  const hasCart = Boolean(cart && cart.goals.length > 0);
  const locked = chat.stage === "locked";

  // Only the newest list can still be approved. The older ones stay on screen
  // as history — the buyer corrected them, and agreeing to a version that has
  // already been replaced would buy something they had changed their mind
  // about.
  const latestPlanId = chat.messages.reduce(
    (latest, message) => (message.plan ? Math.max(latest, message.id) : latest),
    Number.NEGATIVE_INFINITY,
  );

  // The photograph's answer is appended to the transcript, so on a long one it
  // arrives below the fold. Nothing else moves the view for it: the list only
  // follows new messages, and a recognised photograph is not one.
  const vision = chat.vision;
  const scrollRef = chat.scrollRef;
  useEffect(() => {
    const node = scrollRef.current;
    if (vision && node) node.scrollTop = node.scrollHeight;
  }, [vision, scrollRef]);

  // Where the card goes. Split at the anchor — what was said before the
  // photograph above it, what was said afterwards below — and it scrolls away
  // like any turn.
  const anchor = vision
    ? Math.min(chat.visionAt, chat.messages.length)
    : chat.messages.length;

  // The QR code on the shelf.
  //
  // It resolves to a plain buyer message — «Расскажите про <название>» — sent
  // programmatically rather than as hidden context, and that is the whole
  // design. Here the first line of the chat is the question, in their own
  // words, and they can edit the course of it from there like any other.
  //
  // Started in its own chat so scanning a second jar does not append to the
  // first conversation, and the param is dropped from the URL afterwards so a
  // refresh does not ask again.
  const send = chat.send;
  const startNewChat = chat.startNewChat;
  const scanned = useRef(false);

  useEffect(() => {
    if (!productId || scanned.current) return;
    scanned.current = true;

    void api
      .product(productId)
      .then((product) => {
        startNewChat();
        return send(`Расскажите про ${product.name}`);
      })
      .catch(() => {
        // A code for a product this shop no longer carries, or a number
        // somebody typed by hand. An error about a URL the buyer never read is
        // worse than an empty chat they can type into.
      })
      .finally(() => {
        const url = new URL(window.location.href);
        url.searchParams.delete("product");
        window.history.replaceState(null, "", url.toString());
      });
  }, [productId, send, startNewChat]);

  const toggleSidebar = () => {
    if (window.matchMedia("(min-width: 54.01rem)").matches) {
      setCollapsed((value) => !value);
      return;
    }
    setMenuOpen(true);
  };

  const openSession = (id: number) => {
    setMenuOpen(false);
    void chat.openSession(id);
  };

  const cartBlock = hasCart && cart && (
    <>
      <CartView
        cart={cart}
        busy={chat.busy}
        onSelect={chat.selectProduct}
        onExclude={chat.excludeItem}
        onAlternative={chat.addAlternative}
        onDelete={chat.deleteItem}
        onClear={() => chat.clearCart()}
        onConfirm={async (redeemPoints, options) => {
          if (await chat.confirmCart(redeemPoints, options)) setReceiptOpen(true);
        }}
        onShowReceipt={() => setReceiptOpen(true)}
        onSpinoff={() => void chat.spinoff()}
      />

      {chat.origin && ORIGIN_NOTICE[chat.origin] && (
        <p className="notice notice-warning">{ORIGIN_NOTICE[chat.origin]}</p>
      )}
      {chat.disclaimer && <p className="notice">{chat.disclaimer}</p>}
    </>
  );

  // The buyer speaks in a bubble on the right; the shop answers on the page,
  // under its mark. No container for the assistant — it is the host, not
  // another participant.
  const renderMessage = (message: ChatMessage) =>
    message.role === "user" ? (
      <div className="turn user" key={message.id}>
        <div className="bubble">{message.content}</div>
      </div>
    ) : (
      <div className="turn assistant" key={message.id}>
        <Mark size={28} className="turn-mark" title="" />
        <div className="assistant-body">
          <p className="assistant-text">{message.content}</p>
          {chat.sessionId ? <VoteBar sessionId={chat.sessionId} messageId={message.id} /> : null}

          {message.plan && (
            <PlanCard
              plan={message.plan}
              approvable={
                chat.stage === "proposed" && message.id === latestPlanId
              }
              busy={chat.sending}
              onApprove={() => void chat.approvePlan(message.id)}
            />
          )}

          {message.cart_id === cart?.id && cartBlock}
        </div>
      </div>
    );

  const fresh = chat.messages.length === 0 && !vision;

  const lastAssistantText =
    [...chat.messages].reverse().find((m) => m.role === "assistant")?.content.trim() ?? "";

  const composer = (
    <Composer
      disabled={chat.sending}
      locked={locked}
      onSend={(text) => void chat.send(text)}
      onNewChat={() => chat.startNewChat()}
      onVision={chat.showVision}
      sessionId={chat.activeId}
    />
  );

  return (
    <div className={collapsed ? "shell collapsed" : "shell"}>
      {menuOpen && (
        <div
          className="sidebar-scrim"
          onClick={() => setMenuOpen(false)}
          role="presentation"
        />
      )}

      <Sidebar
        user={user}
        sessions={chat.sessions}
        activeId={chat.activeId}
        open={menuOpen}
        onOpenSession={openSession}
        onNewChat={() => {
          setMenuOpen(false);
          chat.startNewChat();
        }}
        onRemoveSession={(id) => void chat.removeSession(id)}
        onSignOut={() => void chat.signOut()}
      />

      <main className="main">
        <GlassSurface as="header" className="topbar" borderRadius={0} backgroundOpacity={0.7} saturation={1.7} displace={10}>
          <Button
            variant="ghost"
            className="btn-icon menu-button"
            onClick={toggleSidebar}
            aria-label="Меню"
          >
            <MenuIcon />
          </Button>

          <span className="topbar-title">{fresh ? "" : chat.title}</span>

          {cart?.status === "confirmed" && (
            <Button
              variant="ghost"
              size="sm"
              onClick={() => setReceiptOpen(true)}
            >
              <CartIcon /> Список
            </Button>
          )}
        </GlassSurface>

        <div className="scroll" ref={chat.scrollRef}>
          {fresh ? (
            // A new conversation opens in the middle of the page: the greeting,
            // the composer, a few things to say. The composer is the same one
            // that sits at the bottom once the conversation has started — only
            // its frame is gone here.
            <div className="empty">
              <div className="empty-inner">
                <Mark size={48} className="brand-mark" title="" />
                <h1>{greeting(user)}</h1>
                <p>
                  Расскажите, что подобрать — уход, макияж, волосы, подарок — и
                  я соберу из того, что сейчас есть на полке Hayat Beauty, а
                  корзину — когда вы согласитесь. Можно прислать фото флакона
                  или наговорить голосом.
                </p>
              </div>

              <LifecycleBanner compact />

              {composer}

              <div className="suggestions">
                {suggestions.map((chip) => (
                  <button
                    key={chip.text}
                    type="button"
                    className={chip.kind === "personal" ? "suggestion suggestion-personal" : "suggestion"}
                    onClick={() => void chat.send(chip.text)}
                    title={
                      chip.kind === "personal"
                        ? "Подсказка по вашему профилю"
                        : chip.kind === "popular"
                          ? "Часто спрашивают"
                          : undefined
                    }
                  >
                    {chip.text}
                  </button>
                ))}
              </div>

              <Recommendations />
            </div>
          ) : (
            <div className="column">
              {chat.messages.slice(0, anchor).map(renderMessage)}

              {/* Inside the transcript, not beside it: one more turn, at the
                  point of the conversation where the photograph was shown, and
                  it scrolls away with the rest of it. */}
              {vision && (
                <div className="turn assistant">
                  <Mark size={28} className="turn-mark" title="" />
                  <div className="assistant-body">
                    <VisionCard
                      result={vision}
                      onDismiss={chat.dismissVision}
                      // The card stays. Asking about one of the products is a
                      // question about what is written on it, and the answer
                      // arrives below.
                      onAsk={(text) => void chat.send(text)}
                    />
                  </div>
                </div>
              )}

              {chat.messages.slice(anchor).map(renderMessage)}

              {chat.refinement && (
                // A continuation of the turn above, not a turn of its own: the
                // mark's place is kept blank so the chips hang under the
                // sentence they answer.
                <div className="turn assistant turn-continued">
                  <span className="turn-mark turn-mark--blank" aria-hidden="true" />
                  <div className="assistant-body">
                    <div className="refinement">
                      {/* Empty when the question was the consultation's own
                          answer, which is already above as a message of its
                          own — and skipped when the planner's question is the
                          same sentence the reply just said. */}
                      {chat.refinement.question &&
                        chat.refinement.question.trim() !== lastAssistantText && (
                          <p className="refinement-question">
                            {chat.refinement.question}
                          </p>
                        )}
                      {/* Chips are a shortcut, not the answer. A question can
                          arrive without any and still be worth asking, because
                          the composer is right there. */}
                      {chat.refinement.options.length > 0 && (
                        <div className="refinement-options">
                          {chat.refinement.options.map((option) => (
                            <button
                              key={option}
                              type="button"
                              className="chip"
                              onClick={() => void chat.send(option)}
                            >
                              {option}
                            </button>
                          ))}
                        </div>
                      )}

                      {/* The way out. Only under a question that is holding a
                          list back — the consultation's chips beside an answer
                          have no list to promote. */}
                      {chat.refinement.question && (
                        <button
                          type="button"
                          className="refinement-skip"
                          disabled={chat.sending}
                          onClick={() => void chat.skipQuestions()}
                        >
                          Хватит вопросов, показывайте список
                        </button>
                      )}
                    </div>
                  </div>
                </div>
              )}

              {chat.sending && (
                <div className="turn assistant">
                  <Mark size={28} className="turn-mark" title="" />
                  <div className="assistant-body">
                    <div className="typing" aria-label="Помощник думает">
                      <span />
                      <span />
                      <span />
                    </div>
                  </div>
                </div>
              )}

              {chat.error && (
                <div className="turn">
                  <p className="notice notice-danger" role="alert">
                    {chat.error}
                  </p>
                </div>
              )}
            </div>
          )}
        </div>

        {!fresh && composer}
      </main>

      {receiptOpen && cart && (
        <ReceiptModal cart={cart} onClose={() => setReceiptOpen(false)} />
      )}
    </div>
  );
}

/**
 * The first line of a new conversation.
 *
 * By the hour and by name, the way a person at the counter would open. The
 * question the page is really asking — what does your skin need — is the line
 * beneath, so the greeting can stay a greeting.
 */
function greeting(user: User): string {
  const hour = new Date().getHours();
  const part =
    hour < 5
      ? "Доброй ночи"
      : hour < 12
        ? "Доброе утро"
        : hour < 18
          ? "Добрый день"
          : "Добрый вечер";

  const first = user.name?.trim().split(/\s+/)[0];
  return first ? `${part}, ${first}` : `${part}`;
}
