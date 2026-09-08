# -*- coding: utf-8 -*-
"""Ask the planner a batch of things and report what it asks back.

One reproduced case tells you the patch works on that case. What matters is
whether the rule generalises — and whether it now over-corrects and stops
asking questions that are genuinely needed, which is the failure mode of every
"stop asking so much" fix.
"""
import io
import json
import os
import subprocess
import sys
import uuid

# Overridable so the same probe can be pointed at a locally built api while
# the docker stack keeps running the deployed one — which is the only way to
# see a fix and the defect side by side.
API = os.environ.get("PROBE_API", "http://127.0.0.1:8520")
JAR = os.path.expanduser("~/probe_cookies.txt")
TMP = os.path.expanduser("~/probe_body.json")

# expect: "no-question" | "question" | "either"
CASES = [
    # The original complaint: this was answered with "Для женщины или для
    # мужчины?". Any question is fine now except that one; what is checked
    # below is that the gender question is gone, not that questions are.
    ("Подарок маме, бюджет 500",            "either",      "пол и бюджет названы — про них спрашивать нельзя"),
    ("Подарок папе",                        "either",      "пол назван, бюджет нет"),
    # Expected a gender question; the assistant instead assembled a
    # deliberately neutral basket and asked nothing. That is the better answer,
    # so the expectation was wrong, not the behaviour.
    ("Подарок коллеге, до 300",             "either",      "пол неизвестен, но нейтральный набор тоже ответ"),
    ("Кожа жирная, чем умываться",          "no-question", "тип кожи назван"),
    ("Подарок маме на 8 марта",             "either",      "пол назван словом «маме»"),
    # Expected silence because age and gender are given. They are — and the
    # skin type is not, which is the mandatory question for a face cream.
    ("Сыну 12 лет, крем для лица",          "question",    "кожа не названа, это обязательный вопрос"),
    ("какие духи у вас есть",               "no-question", "просьба показать полку"),
    ("нужен крем для лица",                 "question",    "ничего не известно"),
    # The reported failure this batch is about. Кому, повод и бюджет названы;
    # возраст, чем мама уже пользуется и чего дарить не стоит — нет. Раньше
    # ассистент задавал ОДИН вопрос про категорию и сразу собирал корзину, и в
    # ней оказывались помада, тушь и тональный крем.
    ("Подарок маме за 2000 сомони",         "question",    "открыты возраст и ограничения — чек-лист не закрыт"),
    ("Подарок сестре, 25 лет, до 500",      "question",    "остались предпочтения и ограничения"),
    # The buyer closing the checklist themselves. Questions stop, a list
    # appears, and the note has to say what was assumed.
    ("Подарок маме, соберите на ваш вкус",  "no-question", "человек сам закрыл чек-лист"),
    # Tajik. The prompt mirrors the language now; the whitelist that decides
    # which questions survive had to learn the same words, or the whole policy
    # switches off for half the shop's customers.
    ("Ба модарам тӯҳфа мехоҳам",            "question",    "таджикский: вопрос должен пережить белый список"),
]

# Nothing chosen by shade may appear in a gift. The buyer's face is not in the
# conversation, and a shade guessed from a chat window is a present nobody uses.
SHADE_WORDS = ("тональн", "помад", "тушь", "консилер", "пудр", "румян", "тени", "подводк")

GIFT_WORDS = ("подар", "тӯҳфа")


def sh(args):
    return subprocess.run(args, capture_output=True, text=True, encoding="utf-8").stdout


def login():
    if os.path.exists(JAR):
        os.remove(JAR)
    io.open(TMP, "w", encoding="utf-8").write(
        json.dumps({"phone": "992900000002", "password": "beauty2026"}, ensure_ascii=False))
    sh(["curl", "-s", "-m", "20", "-c", JAR, "-X", "POST", API + "/auth/login",
        "-H", "Content-Type: application/json", "--data-binary", "@" + TMP, "-o", os.devnull])


def new_session():
    out = sh(["curl", "-s", "-m", "20", "-b", JAR, "-c", JAR, "-X", "POST",
              API + "/sessions", "-H", "Content-Type: application/json", "-d", "{}"])
    try:
        return json.loads(out)["id"]
    except Exception:
        return None


def say(sid, text):
    """One turn of an existing chat."""
    io.open(TMP, "w", encoding="utf-8").write(json.dumps({"content": text}, ensure_ascii=False))
    out = sh(["curl", "-s", "-m", "180", "-b", JAR, "-c", JAR, "-X", "POST",
              "%s/sessions/%s/messages" % (API, sid),
              "-H", "Content-Type: application/json", "--data-binary", "@" + TMP])
    try:
        return json.loads(out)
    except Exception:
        return {"error": out[:160]}


def skip(sid):
    """Cut the interrogation short and take the list the assistant is holding."""
    out = sh(["curl", "-s", "-m", "180", "-b", JAR, "-c", JAR, "-X", "POST",
              "%s/sessions/%s/skip-questions" % (API, sid),
              "-H", "Content-Type: application/json", "-d", "{}"])
    try:
        return json.loads(out)
    except Exception:
        return {"error": out[:160]}


def approve(sid, message_id):
    """Press «Да, собирай» on a named list."""
    io.open(TMP, "w", encoding="utf-8").write(json.dumps({"message_id": message_id}))
    out = sh(["curl", "-s", "-m", "180", "-b", JAR, "-c", JAR, "-X", "POST",
              "%s/sessions/%s/approve" % (API, sid),
              "-H", "Content-Type: application/json", "--data-binary", "@" + TMP])
    try:
        return json.loads(out)
    except Exception:
        return {"error": out[:160]}


def ask(text):
    sid = new_session()
    if sid is None:
        return {"error": "session"}

    return say(sid, text)


# The consultation defect, reproduced as the dialogue that produced it.
#
# A list is proposed and NOT approved. The buyer asks who makes it and what it
# costs; the assistant answers well and offers a comparison of its own accord;
# the buyer says "давай". That turn used to come back as "уточните, какой
# именно бальзам... что у вас сейчас на экране?" — a question about a screen
# the assistant had itself just filled in, and then the same question twice
# more after the buyer had answered it.
#
# Two rules are checked here. A short acceptance of a specific offer must
# produce the thing offered rather than a question; and a clarifying question
# that has been answered must never come back in the same words.
# The opener never names the product type. That is not incidental: the fact
# sheet used to be looked up by the buyer's own words alone, so a chat opened
# with "уход за губами" and answered with lip balms left the shelf query with
# nothing to match on the moment the conversation moved past the opener. Ask
# for "бальзам" here and the defect hides.
CONSULT_OPENER = "нужен уход за губами на каждый день"

# Words that mean the reply asked instead of answering. A question mark alone
# is not enough: "Нужно уточнить, какие именно бальзамы вы сравниваете." is the
# question written as a statement.
ASKING = ("уточн", "подскаж", "напишите", "скажите", "назовите",
          "что у вас", "какой именно", "какие именно")


def normalise(text):
    return " ".join("".join(c if c.isalnum() else " " for c in text.lower()).split())


def only_asks(text):
    """A reply that says nothing and asks something."""
    if "?" not in text:
        return False
    said = []
    for part in text.replace("!", ".").replace("?", "?.").split("."):
        part = part.strip()
        if not part or part.endswith("?"):
            continue
        if any(w in part.lower() for w in ASKING):
            continue
        said.append(part)
    return len(" ".join(said)) < 24


def offers_to_tell(text):
    """The assistant offering to explain something, rather than to shop."""
    low = text.lower()
    if not any(w in low for w in ("могу", "можем", "хотите", "хочешь")):
        return False
    return any(w in low for w in ("сравн", "подсказ", "расскаж", "рассказ", "объясн", "разниц"))


def consult_probe(lines):
    """Drive the failing dialogue and report on every turn of it."""
    failures = []

    sid = new_session()
    if sid is None:
        lines.append("КОНСУЛЬТАЦИЯ: не удалось создать чат")
        return 1

    lines.append("")
    lines.append("=== консультация над непринятым списком ===")

    turn = say(sid, CONSULT_OPENER)
    # The planner is allowed to ask first, and the dialogue has to get past it:
    # what is under test starts with a proposal on screen and nothing approved.
    # Take the list the assistant is holding if there is one, and otherwise
    # close the checklist the way a buyer does.
    for _ in range(4):
        if turn.get("type") != "question":
            break
        held = skip(sid)
        if held.get("type") == "plan":
            turn = held
            break
        turn = say(sid, "на ваш выбор, соберите базовый вариант")

    plan = turn.get("plan") or {}
    items = [str(i.get("query", "")) for i in (plan.get("items") or [])]
    lines.append("  список: %s | %s" % (plan.get("goal", "—"), ", ".join(items) or "—"))
    if not items:
        lines.append("  ПЛОХО: список не собрался, дальше проверять нечего")
        return 1

    def reply_of(d):
        return str(d.get("reply", "") or (d.get("refinement") or {}).get("question", ""))

    def turn_of(text):
        answer = reply_of(say(sid, text))
        lines.append("  «%s»" % text)
        lines.append("    -> %s" % answer[:700])
        return answer

    # One. A plain factual question about the list on screen. The assistant
    # must answer it from the proposal it made rather than ask what is on it.
    reply1 = turn_of("а кто производитель? и цена какая?")
    if only_asks(reply1):
        failures.append("на вопрос о производителе ответили вопросом")

    # Two. The acceptance. Checked only when the assistant actually offered
    # something to accept — it does not always, and "давай" after no offer is
    # genuinely ambiguous. When it did offer, this turn must do the thing.
    reply2 = turn_of("давай")
    if offers_to_tell(reply1):
        if only_asks(reply2):
            failures.append("«давай» после конкретного предложения вернулось вопросом")
    else:
        lines.append("    (ассистент ничего не предложил — проверка «давай» пропущена)")

    # Three. A reference by brand alone, exactly as it was typed live. Brands
    # are what the buyer saw; being asked which product they meant is the
    # assistant refusing to look at its own answer.
    reply3 = turn_of("loya and sanoro")
    if only_asks(reply3):
        failures.append("ссылку по бренду вернули вопросом")

    # Four. The buyer pushing back. Whatever comes back, it must not be the
    # previous question over again.
    reply4 = turn_of("так ты сам предложил")
    if normalise(reply4) and normalise(reply4) == normalise(reply3):
        failures.append("тот же ответ слово в слово во второй раз")
    if only_asks(reply3) and only_asks(reply4):
        failures.append("два вопроса подряд после ответа покупателя")

    # Five. The widest reading: every variant, every price level. This is what
    # the buyer had to say before it finally worked.
    reply5 = turn_of("нужно сравнить все варианты во всех ценовых категориях")
    if only_asks(reply5):
        failures.append("просьбу сравнить всё вернули вопросом")
    if normalise(reply5) and normalise(reply5) == normalise(reply4):
        failures.append("тот же ответ слово в слово")

    # And the defect in its own words: never ask the buyer what is on their
    # screen. The assistant put it there.
    for n, reply in ((2, reply2), (3, reply3), (4, reply4), (5, reply5)):
        if "на экране" in reply.lower() and "?" in reply:
            failures.append("ход %d спрашивает, что у покупателя на экране" % n)

    for f in failures:
        lines.append("  ПЛОХО: %s" % f)
    if not failures:
        lines.append("  OK: список виден консультанту, бренды разрешились, вопрос не повторился")
    return len(failures)


# The deixis defect, reproduced as the dialogue that produced it.
#
# Nothing is ever proposed here: the buyer compares two world brands, names the
# concern and accepts the offer to explain. Through all of it the screen stays
# empty. The assistant answered well and then said «у шампуней, которые вижу
# здесь, заявлены пантенол и ниацинамид» — «здесь» meant the shop's shelf, but
# the buyer read it as «я вижу что-то у вас на экране», where there was nothing
# but their own two words, and filed it as a hallucination. The facts were
# right; only the provenance wording was wrong.
DANDRUFF_TURNS = (
    "что брать clear или head & shoulders?",
    "перхоть",
    "давай",
)

# What the shelf must never be called while the screen is empty. «У нас в
# магазине» is the wording that is true; every one of these tells the buyer to
# look at something that is not there.
DEIXIS = ("вижу здесь", "здесь вижу", "в этом списке", "в вашем списке",
          "в списке", "на экране")


def dandruff_probe(lines):
    """Talk about the shelf with nothing on screen and check how it is named."""
    failures = []

    sid = new_session()
    if sid is None:
        lines.append("ДЕЙКСИС: не удалось создать чат")
        return 1

    lines.append("")
    lines.append("=== про нашу полку, когда на экране пусто ===")

    on_screen = False
    for text in DANDRUFF_TURNS:
        d = say(sid, text)
        reply = str(d.get("reply", "") or (d.get("refinement") or {}).get("question", ""))
        lines.append("  «%s»" % text)
        lines.append("    -> %s" % reply[:700])

        # Once a list is actually proposed, «на экране» and «в списке» become
        # true, and checking them further would be checking the wrong thing.
        if not on_screen:
            hit = [w for w in DEIXIS if w in reply.lower()]
            if hit:
                failures.append("«%s» на пустом экране: %s" % (text, ", ".join(hit)))

        if ((d.get("plan") or {}).get("items")) or d.get("cart"):
            on_screen = True

    for f in failures:
        lines.append("  ПЛОХО: %s" % f)
    if not failures:
        lines.append("  OK: про полку сказано «у нас в магазине», а не «вижу здесь»")
    return len(failures)


def stage_probe(lines):
    """Ask a question about the list, then press the button.

    The defect: answering anything in words moved the chat out of «proposed»,
    and approval requires «proposed». So the list stayed on screen with its
    button under it, the buyer asked who makes it, and «Да, собирай» came back
    «этот список уже не ждёт подтверждения». They had done nothing but ask.

    Checked over HTTP rather than in a unit test because it takes three
    separate calls to see it: the stage the proposal returns, the stage a
    spoken answer returns, and whether approval is then accepted. Any one of
    them alone looks fine.
    """
    failures = []

    sid = new_session()
    if sid is None:
        lines.append("СТАДИЯ: не удалось создать чат")
        return 1

    lines.append("")
    lines.append("=== вопрос над непринятым списком не отменяет его ===")

    turn = say(sid, CONSULT_OPENER)
    for _ in range(4):
        if turn.get("type") != "question":
            break
        held = skip(sid)
        if held.get("type") == "plan":
            turn = held
            break
        turn = say(sid, "на ваш выбор, соберите базовый вариант")

    message_id = turn.get("message_id")
    if turn.get("type") != "plan" or not message_id:
        lines.append("  список не собрался, дальше проверять нечего")
        return 1

    lines.append("  список предложен: stage=%s" % turn.get("stage"))
    if turn.get("stage") != "proposed":
        failures.append("предложенный список пришёл со стадией %s" % turn.get("stage"))

    spoken = say(sid, "а кто производитель?")
    lines.append("  «а кто производитель?» -> stage=%s" % spoken.get("stage"))
    lines.append("    %s" % str(spoken.get("reply", ""))[:400])
    if spoken.get("stage") != "proposed":
        failures.append("ответ словами сменил стадию на %s — кнопка подтверждения пропала"
                        % spoken.get("stage"))

    taken = approve(sid, message_id)
    lines.append("  «Да, собирай» -> type=%s stage=%s" % (taken.get("type"), taken.get("stage")))
    if taken.get("type") != "result" or not taken.get("cart"):
        failures.append("подтверждение после вопроса отклонено: %s"
                        % str(taken.get("message") or taken.get("error") or taken)[:160])

    for f in failures:
        lines.append("  ПЛОХО: %s" % f)
    if not failures:
        lines.append("  OK: вопрос не снял предложение с экрана, список подтвердился")
    return len(failures)


def main():
    login()
    lines = []
    failures = 0
    failures_gender = []
    failures_shade = []

    for text, expect, why in CASES:
        # A unique suffix defeats the plan cache, so every case exercises the
        # prompt rather than an answer produced before it was changed.
        d = ask(text + " " * (len(lines) + 1))

        q = (d.get("refinement") or {}).get("question", "")
        asked = bool(q)
        got = "question" if asked else "no-question"
        ok = (expect == "either") or (got == expect)
        if not ok:
            failures += 1

        # The reported defect, checked by name: never ask the gender of a
        # recipient who has already been named.
        named = any(w in text.lower() for w in ("мам", "пап", "жен", "муж", "сестр", "брат", "дочк", "сын"))
        genderish = any(w in q.lower() for w in ("мужчин", "женщин", "мужск", "женск"))
        if named and genderish:
            ok = False
            failures_gender.append(text.strip())

        # The second reported defect, checked the same way: a gift that came
        # back with помада, тушь and тональный крем in it. Checked on every
        # case rather than only the gift ones, because the cheapest way to
        # break this rule is for a request to become a gift halfway through.
        plan_now = d.get("plan") or {}
        queries = " ".join(str(i.get("query", "")) for i in (plan_now.get("items") or [])).lower()
        is_gift = any(w in (text + " " + str(plan_now.get("goal", ""))).lower() for w in GIFT_WORDS)
        tinted = [w for w in SHADE_WORDS if w in queries]
        if is_gift and tinted:
            ok = False
            failures_shade.append("%s → %s" % (text.strip(), ", ".join(tinted)))

        lines.append("%s  %-32s → %s" % ("OK  " if ok else "ПЛОХО", text.strip(), got))
        lines.append("      ожидали: %-12s (%s)" % (expect, why))
        # Both, always. The prompt requires a list even when a question is
        # asked, and printing only one of them hid a real failure once already:
        # gifts came back with a question and nothing to look at.
        if asked:
            opts = (d.get("refinement") or {}).get("options") or []
            lines.append("      вопрос: %s   %s" % (q, opts))
        plan = d.get("plan") or {}
        items = [i.get("query") for i in (plan.get("items") or [])][:5]
        if items:
            lines.append("      план: %s | %s" % (plan.get("goal", "—"), ", ".join(map(str, items))))
        elif d.get("type") == "nothing":
            lines.append("      ПУСТО: %s" % str(d.get("reply", ""))[:80])
        lines.append("")

    lines.append("провалов: %d из %d" % (failures, len(CASES)))
    if failures_gender:
        lines.append("СПРОСИЛ ПРО ПОЛ У НАЗВАННОГО ПОЛУЧАТЕЛЯ: %s" % ", ".join(failures_gender))
    else:
        lines.append("про пол названного получателя не спрашивал ни разу — исходный дефект закрыт")
    if failures_shade:
        lines.append("ОТТЕНОЧНОЕ В ПОДАРКЕ: %s" % "; ".join(failures_shade))
    else:
        lines.append("оттеночного в подарок не клал ни разу — второй дефект закрыт")
    failures += consult_probe(lines)
    failures += dandruff_probe(lines)
    failures += stage_probe(lines)

    io.open(os.path.expanduser("~/probe.txt"), "w", encoding="utf-8").write("\n".join(lines))
    sys.stdout.write("done, failures=%d\n" % failures)


# Guarded so the scenarios can be imported and run one at a time. Importing
# this file used to run the whole batch, which costs a model call per case.
if __name__ == "__main__":
    main()
