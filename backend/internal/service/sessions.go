package service

import (
	"beauty-ai/internal/apperr"
	"beauty-ai/internal/db/sqlc"
	"beauty-ai/internal/dto"
	"beauty-ai/internal/planner"
	"beauty-ai/internal/retrieve"
	"beauty-ai/internal/source"
	"context"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
	"go.uber.org/zap"
)

const (
	maxTitleRunes = 48

	sessionListLimit = 100
)

// maxQuestionsPerGoal bounds the interrogation.
//
// The model has no sense of "enough": there is always another thing it could
// ask about, and once a question is allowed to hold back the list, an
// unbounded supply of them is a chat that can never be finished, confirmed or
// closed.
//
// The budget is spent per task rather than per session, because "добавь ещё
// лекарства" after a finished pilaf is a new request, and arriving at it with
// nothing left would mean nobody is asked anything about the medicine. It is
// not per round of edits either: that is no budget at all — correct the list,
// earn five more questions, forever.
const maxQuestionsPerGoal = 5

const (
	assistantFoundReply = "Собрал корзину:"
	assistantAddedReply = "Добавил в корзину:"

	// assistantNothingNewReply answers an approval that changed nothing.
	//
	// Every position of the approved list was already in the basket, and
	// "Добавил в корзину" over an untouched basket is a claim about work that
	// did not happen. It is the sentence that made "добавь туда шампунь" look
	// as though it had worked on the turn it silently had not, so the one case
	// where nothing moved now says so.
	assistantNothingNewReply = "Всё из этого уже есть в списке — ничего не добавлял."

	// assistantUpdatedReply opens what an approval changed rather than added.
	//
	// «Добавь мне 3 таких штук» about a bottle already in the list is not a
	// second bottle, so "Добавил в корзину" would be a lie — and the sentence
	// that was actually said, "ничего не добавлял", was the other lie: the list
	// now says four where it said one. This is the third thing an approval can
	// do, and it needed its own words.
	assistantUpdatedReply = "Обновил количество:"

	// assistantProposedReply is the fallback for a turn where the planner had
	// nothing of its own to say.
	//
	// It used to be what every proposal said, every time, and that was the
	// whole problem: a buyer who wrote "а что насчёт цитрамона?" got back the
	// identical paragraph they had just read, with no word about the thing
	// they had asked for. The list had changed; nothing said so. What the
	// assistant says now comes from plan.Note, and this is only what is left
	// when the model offers nothing.
	assistantProposedReply = "Вот что получилось."

	// assistantSkippedReply answers the buyer who cut the questions short.
	assistantSkippedReply = "Хорошо, больше не спрашиваю. Вот список:"

	// assistantSkipRequest is what pressing «пропустить вопросы» says when there is
	// no list yet to skip to. It is a buyer's sentence — the one the prompt names
	// as closing the checklist — because the button means exactly that, and a
	// planner that only reads the conversation has to be told in it.
	assistantSkipRequest = "Соберите на ваш вкус, без уточнений."

	// noAmountsNote is appended when the planner left quantities out.
	//
	// It refuses to compute an amount it was never given the basis for — one
	// gram of onion invented on the spot is worse than a blank — so a list can
	// legitimately arrive with no numbers on it. That is exactly what cutting
	// the questions short produces, and the buyer has to be told: an empty
	// amount next to "рис" reads as "one" to anyone who is not looking for the
	// difference, and then they approve a quantity nobody chose.
	noAmountsNote = " Количества у части позиций не указаны — прикиньте их " +
		"на месте или напишите, сколько нужно."

	// Reached only after the list was priced in every live shop and none of
	// them had a single position. Saying "ничего не нашлось" alone read as if
	// the request had not been understood, when in fact it was: what is
	// missing is the stock.
	assistantNotFoundReply = "Список собрал, но в наличии нет ни одной позиции — " +
		"ни в одном из подключённых магазинов."

	// assistantNothingChosenReply is the same moment when the shops did have
	// the products and the assembly chose none of them — a budget nothing fits
	// into, usually. Saying «нет в наличии» over a list of cards in stock was
	// the assistant blaming the shelf for its own restraint.
	assistantNothingChosenReply = "Варианты нашёл, но сам ничего не выбрал — " +
		"отметьте подходящее в карточках или назовите бюджет, в который уложиться."

	// assistantEmptyReply answers a request the assistant could not turn into
	// a list. Building a basket out of the request's own words instead is how
	// "собираюсь в сша, что мне купить?" became two positions missing from the
	// shop, which reads as the shop's fault rather than ours.
	assistantEmptyReply = "Не получилось собрать список по этому запросу. " +
		"Напишите, что именно нужно — например «уход для сухой кожи», " +
		"«какие есть духи» или «подарок маме до 300 сомони»."

	// assistantOfflineReply is the same turn while the model is unavailable:
	// then it really is the assistant that cannot read the request, and
	// saying so is better than a list of stray words.
	assistantOfflineReply = "Помощник сейчас недоступен, а по этим словам " +
		"в магазине ничего не нашлось. Попробуйте позже или назовите товары " +
		"напрямую: «гречка, мыло, тетради»."

	// assistantSpinoffReply opens a chat started from what a closed basket
	// never managed to buy.
	assistantSpinoffReply = "Это то, что не удалось купить в прошлый раз. " +
		"Проверьте список и нажмите «Да, собирай» — поищу заново."
)

const errChatLocked = "этот чат закрыт: список подтверждён. Начните новый чат"

// emptyPlanReply explains a turn with nothing in it, in the terms of whatever
// produced it.
// isQuestionGoal reports the marker the planner sets on a question.
//
// Compared loosely because the goal is written by a model: it obeys "пиши
// ровно слово вопрос" most of the time and returns "Вопрос" or "вопрос о
// составе" the rest of it, and neither should fall through to a shopping list.
// lastUserMessage is what the buyer just said, ignoring anything the
// assistant said after it.
func lastUserMessage(messages []dto.Message) string {
	for _, m := range slices.Backward(messages) {
		if m.Role != dto.RoleAssistant {
			return m.Content
		}
	}
	return ""
}

// carryBrand puts the brand the message named onto the positions the planner
// left without one.
//
// The planner is asked to fill brand and mostly does; this is for the turn
// where it did not, because a list of «помада» for someone who typed
// «vivene sabo помада» is the wrong list however well it is priced. Applied
// only when the message names exactly one brand and the plan has one
// position, where there is nothing else the brand could have meant.
func (s *Service) carryBrand(ctx context.Context, plan *planner.Plan, text string) {
	if plan == nil || len(plan.Items) != 1 || plan.Items[0].Brand != "" || s.retriever == nil {
		return
	}
	var sourceID int16
	if err := s.store.Pool().QueryRow(ctx,
		`SELECT id FROM sources WHERE code = $1`, string(plan.Source)).Scan(&sourceID); err != nil {
		return
	}
	hit, err := s.retriever.DetectBrand(ctx, sourceID, text)
	if err != nil || hit == nil {
		return
	}
	plan.Items[0].Brand = hit.Name
}

// namesBrandOnly reports whether a message names one of the shop's brands
// and nothing else worth searching by: «мне нужен vivene sabo», «а loya?».
func (s *Service) namesBrandOnly(ctx context.Context, source dto.Source, text string) bool {
	if s.retriever == nil {
		return false
	}
	norm := retrieve.Normalize(text)
	words := retrieve.Words(norm)
	if len(words) == 0 || len(words) > 4 {
		return false
	}
	var sourceID int16
	if err := s.store.Pool().QueryRow(ctx,
		`SELECT id FROM sources WHERE code = $1`, string(source)).Scan(&sourceID); err != nil {
		return false
	}
	brand, err := s.retriever.DetectBrand(ctx, sourceID, strings.Join(words, " "))
	if err != nil || brand == nil {
		return false
	}
	rest := " " + strings.Join(words, " ") + " "
	for _, w := range strings.Fields(brand.Matched) {
		rest = strings.ReplaceAll(rest, " "+w+" ", " ")
	}
	return strings.TrimSpace(rest) == ""
}

func isQuestionGoal(goal string) bool {
	g := strings.ToLower(strings.TrimSpace(goal))
	return g == "вопрос" || strings.HasPrefix(g, "вопрос ")
}

func emptyPlanReply(origin planner.Origin) string {
	if origin == planner.OriginKeywords {
		return assistantOfflineReply
	}
	return assistantEmptyReply
}

// storedPlan is a list of positions frozen into the message that displayed it.
//
// The planner is not deterministic. Planning the same conversation twice comes
// back with a slightly different set of positions, so approving a list and
// then re-planning would sell the buyer something other than what they agreed
// to — six of the seven positions they saw, plus one they never did. Approval
// reads this copy and never calls the model again.
type storedPlan struct {
	Goal   string           `json:"goal,omitempty"`
	Note   string           `json:"note,omitempty"`
	Source dto.Source       `json:"source,omitempty"`
	Items  []dto.SearchItem `json:"items"`

	// Budget is the sum the buyer named for this list, frozen with it for the
	// same reason the positions are. The assembly re-picks the list to fit it,
	// so a budget left out here would be a basket assembled without the ceiling
	// the card on screen was drawn under — the products named in the proposal
	// and the products bought would differ by exactly the fix.
	Budget float64 `json:"budget,omitempty"`

	// Picked is the product each position resolved to when the list was shown,
	// index for index with Items and empty where nothing was found.
	//
	// Frozen with the list for the same reason the list is frozen. Re-opening
	// the chat must show the card the buyer read and the sentence stored above
	// it must still be describing it — resolving again on every reload would
	// let a message and its own card drift apart overnight, which is the defect
	// this field exists to close, only slower.
	//
	// Older messages have none, and their cards fall back to the positions.
	Picked []string `json:"picked,omitempty"`

	// PickedIDs and PickedImages are the same products by id and photograph,
	// frozen for the same reason, so a card re-opened later shows the jar the
	// sentence above it named.
	PickedIDs    []int64   `json:"picked_ids,omitempty"`
	PickedImages []string  `json:"picked_images,omitempty"`
	PickedPrices []float64 `json:"picked_prices,omitempty"`
}

func encodePlan(plan *planner.Plan) ([]byte, error) {
	return encodeProposal(plan, nil, nil, nil, nil)
}

// encodeProposal freezes a list together with what its positions resolved to
// at the moment it went on screen.
func encodeProposal(plan *planner.Plan, picked []string, ids []int64, images []string, prices []float64) ([]byte, error) {
	return json.Marshal(storedPlan{
		Goal:         plan.Goal,
		Note:         plan.Note,
		Budget:       plan.Budget,
		Source:       plan.Source,
		Items:        plan.Items,
		Picked:       picked,
		PickedIDs:    ids,
		PickedImages: images,
		PickedPrices: prices,
	})
}

func decodePlan(raw []byte) (storedPlan, bool) {
	var out storedPlan
	if len(raw) == 0 {
		return out, false
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return out, false
	}
	return out, len(out.Items) > 0
}

// planView is what the buyer is shown to judge the list by: the thing, how
// much of it, and whether the task survives without it.
func planView(plan storedPlan) *dto.PlanView {
	items := make([]dto.PlanItem, 0, len(plan.Items))
	for i, it := range plan.Items {
		item := dto.PlanItem{
			Query:    it.Query,
			Qty:      it.Qty,
			Unit:     it.Unit,
			Optional: it.Role == dto.RoleOptional,
			For:      it.For,
			Reason:   it.Reason,
		}

		// Bounded rather than assumed to line up: the two travel in one jsonb
		// column, but a plan stored before this field existed has no products
		// at all, and a line reading its neighbour's bottle would be worse than
		// the category it replaced.
		if i < len(plan.Picked) {
			item.Picked = plan.Picked[i]
		}
		if item.Picked != "" {
			if i < len(plan.PickedIDs) {
				item.ProductID = plan.PickedIDs[i]
			}
			if i < len(plan.PickedImages) {
				item.ImageURL = plan.PickedImages[i]
			}
			if i < len(plan.PickedPrices) {
				item.Price = plan.PickedPrices[i]
			}
		}

		items = append(items, item)
	}
	return &dto.PlanView{Goal: plan.Goal, Items: items}
}

// amountsMissing reports whether the planner left any position without a
// quantity. Zero is its way of saying "not computed" rather than "none".
func amountsMissing(items []dto.SearchItem) bool {
	for _, item := range items {
		if item.Qty <= 0 {
			return true
		}
	}
	return false
}

// goalKey normalises a task name for comparison.
func goalKey(goal string) string {
	return strings.ToLower(strings.Join(strings.Fields(goal), " "))
}

// taskWord is the shortest word that says anything about which task this is.
//
// Four runes clears the joining words a goal is built from — "на", "от", "для",
// "и" — along with any bare number, so that "Плов на 6" is recognised by
// "плов" rather than by the 6.
const taskWord = 4

// sameTask reports whether two goal names describe the same task.
//
// Comparing them outright does not work, and the failure is not cosmetic. The
// planner calls the dish "Плов" on the turn it asks how many people and "Плов
// на 6" on the turn that answer arrives — so an exact test sees a new task
// every time it is refined, resets the question budget, and the cap that is
// supposed to end the interrogation never binds. A model that renames its goal
// each turn could ask forever.
//
// Sharing one substantial word is the test. "Плов" and "Плов на 6" share
// "плов"; "Плов на 6" and "Лекарства от температуры" share nothing. Where it
// errs it errs towards treating two tasks as one, which spends a budget that
// is already there rather than inventing a new one — the safe direction, since
// the budget exists to stop questions rather than to guarantee them.
func sameTask(a, b string) bool {
	if a == "" || b == "" {
		return a == b
	}

	seen := make(map[string]struct{})
	for word := range strings.FieldsSeq(a) {
		if word = trimWord(word); len([]rune(word)) >= taskWord {
			seen[word] = struct{}{}
		}
	}

	for word := range strings.FieldsSeq(b) {
		if word = trimWord(word); len([]rune(word)) < taskWord {
			continue
		}
		if _, ok := seen[word]; ok {
			return true
		}
	}
	return false
}

// trimWord drops the punctuation a goal picks up from a list read back as a
// sentence, so that "рис," and "рис" are one word.
func trimWord(word string) string {
	return strings.TrimFunc(word, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

func (s *Service) CreateSession(ctx context.Context, userID int64) (*dto.SessionSummary, error) {
	row, err := s.store.CreateSession(ctx, sqlc.CreateSessionParams{
		UserID: userID,
		Title:  "",
	})
	if err != nil {
		return nil, apperr.Internal("failed to create session", err)
	}

	return &dto.SessionSummary{
		ID:        row.ID,
		Title:     row.Title,
		Stage:     dto.SessionStage(row.Stage),
		CreatedAt: row.CreatedAt.Time.Format(time.RFC3339),
		UpdatedAt: row.UpdatedAt.Time.Format(time.RFC3339),
	}, nil
}

func (s *Service) ListSessions(ctx context.Context, userID int64) ([]dto.SessionSummary, error) {
	rows, err := s.store.ListSessions(ctx, sqlc.ListSessionsParams{
		UserID:   userID,
		RowLimit: sessionListLimit,
	})
	if err != nil {
		return nil, apperr.Internal("failed to list sessions", err)
	}

	out := make([]dto.SessionSummary, 0, len(rows))
	for _, r := range rows {
		out = append(out, dto.SessionSummary{
			ID:               r.ID,
			Title:            r.Title,
			Stage:            dto.SessionStage(r.Stage),
			MessageCount:     r.MessageCount,
			HasConfirmedCart: r.HasConfirmedCart,
			CreatedAt:        r.CreatedAt.Time.Format(time.RFC3339),
			UpdatedAt:        r.UpdatedAt.Time.Format(time.RFC3339),
		})
	}
	return out, nil
}

func (s *Service) GetSession(ctx context.Context, userID, sessionID int64) (*dto.SessionDetail, error) {
	session, err := s.ownedSession(ctx, userID, sessionID)
	if err != nil {
		return nil, err
	}

	messages, err := s.store.ListMessages(ctx, sessionID)
	if err != nil {
		return nil, apperr.Internal("failed to read messages", err)
	}

	history := make([]dto.ChatMessage, 0, len(messages))
	for _, m := range messages {
		message := dto.ChatMessage{
			ID:        m.ID,
			Role:      dto.Role(m.Role),
			Content:   m.Content,
			CartID:    m.CartID,
			CreatedAt: m.CreatedAt.Time.Format(time.RFC3339),
		}
		if plan, ok := decodePlan(m.Plan); ok {
			message.Plan = planView(plan)
		}
		history = append(history, message)
	}

	detail := &dto.SessionDetail{
		Session: dto.SessionSummary{
			ID:           session.ID,
			Title:        session.Title,
			Stage:        dto.SessionStage(session.Stage),
			MessageCount: int64(len(history)),
			CreatedAt:    session.CreatedAt.Time.Format(time.RFC3339),
			UpdatedAt:    session.UpdatedAt.Time.Format(time.RFC3339),
		},
		Messages: history,
	}

	if cart, err := s.currentCart(ctx, userID, sessionID); err == nil {
		detail.Cart = cart
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}

	return detail, nil
}

func (s *Service) DeleteSession(ctx context.Context, userID, sessionID int64) error {
	if _, err := s.ownedSession(ctx, userID, sessionID); err != nil {
		return err
	}

	err := s.store.DeleteSession(ctx, sqlc.DeleteSessionParams{ID: sessionID, UserID: userID})
	if err != nil {
		return apperr.Internal("failed to delete session", err)
	}
	return nil
}

// SendMessage advances the chat by one turn.
//
// The turn ends in exactly one of four places, and which one is the whole
// protocol: a question, a list awaiting approval, an apology for a request
// that named nothing buyable, or a refusal because the chat is closed. What it
// never ends in is a basket — a basket is only ever assembled by the buyer
// pressing the button, in ApprovePlan.
func (s *Service) SendMessage(
	ctx context.Context,
	userID, sessionID int64,
	req dto.SendMessageRequest,
) (*dto.SendMessageResponse, error) {
	if err := s.validate.Struct(req); err != nil {
		return nil, apperr.FromValidator(err)
	}

	session, err := s.ownedSession(ctx, userID, sessionID)
	if err != nil {
		return nil, err
	}
	s.recordEvent(ctx, userID, "chat_message", map[string]any{"session_id": sessionID, "chars": len(req.Content)})
	if session.Stage == sqlc.SessionStageLocked {
		return nil, apperr.Conflict(errChatLocked)
	}

	content := strings.TrimSpace(req.Content)

	if _, err := s.store.AddMessage(ctx, sqlc.AddMessageParams{
		SessionID: sessionID,
		Role:      string(dto.RoleUser),
		Content:   content,
	}); err != nil {
		return nil, apperr.Internal("failed to store message", err)
	}

	if err := s.store.SetSessionTitle(ctx, sqlc.SetSessionTitleParams{
		ID:    sessionID,
		Title: makeTitle(content),
	}); err != nil {
		s.log.Warn("failed to set session title",
			zap.Int64("session_id", sessionID), zap.Error(err))
	}

	stored, err := s.store.ListMessages(ctx, sessionID)
	if err != nil {
		return nil, apperr.Internal("failed to read conversation", err)
	}

	conversation := make([]dto.Message, 0, len(stored))
	for _, m := range stored {
		conversation = append(conversation, dto.Message{
			Role:    dto.Role(m.Role),
			Content: m.Content,
		})
	}

	// The list the buyer is looking at travels to the planner separately from
	// the conversation, and so do the products the assistant itself last named.
	//
	// Separately, because `conversation` is also what the consultation and the
	// question budget read, and both of them read it as the buyer's own words:
	// consultSubject joins every non-assistant message into the phrase it looks
	// facts up by, and lastUserMessage answers "what did they just say". A
	// description of their own basket appended to that slice would be answered
	// as if they had typed it.
	forPlanner := s.withClientCard(ctx, userID,
		s.withRecommended(ctx, sessionID, s.withActiveList(ctx, sessionID, conversation)))

	// What this turn taught us about the person, taken after the reply is
	// sent: a note is a fact about the buyer, and the model that takes it
	// reads only the buyer's own words.
	defer func() {
		snapshot := append([]dto.Message(nil), conversation...)
		go s.rememberClient(userID, sessionID, snapshot)
	}()

	// The small deterministic intents — tonight's plan, «объясни чек», «что
	// изменилось», a cheaper twin, a shelf audit — are answered from the
	// tables, in words, before the model is asked at all: they work while the
	// model is down, and a short reply to a list stays a reply to the list.
	if !shortReply(content) {
		if said, ok := s.intentReply(ctx, userID, sessionID, content, s.preferredSource()); ok && said.Text != "" {
			return s.replyInWords(ctx, sessionID, said, session.Stage, planner.OriginModel, s.preferredSource())
		}
	}
	plan, err := s.planner.Plan(ctx, forPlanner, "")
	if err != nil {
		// The model could not be asked. The buyer is told so, in the chat,
		// rather than handed a basket built out of the words of their
		// message — which is what the keyword fallback used to do, and what
		// turned «подберите уход… жирная кожа» into a hair mask on the day
		// the resolver lost api.openai.com.
		var down *planner.ErrModelDown
		if errors.As(err, &down) {
			return s.replyInWords(ctx, sessionID, Consultation{Text: modelDownReply},
				session.Stage, planner.OriginModel, s.preferredSource())
		}
		return nil, apperr.Unavailable("failed to plan the request", err)
	}
	s.carryBrand(ctx, plan, content)

	defer func() {
		if err := s.store.TouchSession(ctx, sessionID); err != nil {
			s.log.Warn("failed to touch session",
				zap.Int64("session_id", sessionID), zap.Error(err))
		}
	}()

	// The budget belongs to the task, so a new task starts with a full one —
	// and a task that has merely been renamed keeps what it has spent.
	key := goalKey(plan.Goal)
	asked := session.QuestionsAsked
	if !sameTask(key, session.QuestionsGoal) {
		asked = 0
	}

	// The buyer is answering the assistant's own question.
	//
	// The turn before this one was a refinement: the session is still
	// clarifying, a question has been spent, and the last thing the assistant
	// said carries the plan it was holding back. A reply to it — «Уход», «Для
	// лица», one word — is planner input and nothing else. Routed to the
	// consultation it came back as a paragraph recommending one cream and an
	// offer to go on, and the list the question was in aid of never appeared.
	//
	// The same holds for a short reply under a proposed list: «Уход» after a
	// card is a correction to the card, not a question for the consultation.
	answering := false
	lastQuestion := ""
	for i := len(stored) - 1; i >= 0; i-- {
		if stored[i].Role != string(dto.RoleAssistant) {
			continue
		}
		if len(stored[i].Plan) > 0 {
			answering = shortReply(content)
			if session.Stage == sqlc.SessionStageClarifying {
				lastQuestion = strings.TrimSpace(stored[i].Content)
			}
		}
		break
	}

	// A conversation that has to end in a list: a budget, a gift, a person
	// to buy for. Questions on the way are fine — the buyer asked to be asked
	// — but prose in place of the list is not, and this is what turns prose
	// back into a list below.
	listWanted := answering || wantsList(conversation)

	// A question is answered, not interrogated.
	//
	// This sits ahead of the refinement branch on purpose. Asked whether
	// niacinamide layers with retinol, the planner would otherwise reply
	// "какой у вас тип кожи?" — a question about the person in answer to a
	// question about chemistry, which reads as the assistant not having
	// listened. The planner marks these itself rather than the service
	// inferring them from an empty plan: two of the three questions tried
	// during development produced a refinement or a list, so emptiness caught
	// only a third of them.
	if !answering && isQuestionGoal(plan.Goal) {
		if said := s.Consult(ctx, sessionID, plan.Source, conversation); said.Text != "" {
			return s.replyInWords(ctx, sessionID, said, session.Stage, plan.Origin, plan.Source)
		}
	}

	// «Можно ли их вместе» is a question, whatever the planner made of it.
	//
	// It names two products and the word «вместе», which the planner reads
	// as a list of two; the consultation has the compositions and the table.
	if !answering && asksCompatibility(lastUserMessage(conversation)) {
		if said := s.Consult(ctx, sessionID, plan.Source, conversation); said.Text != "" {
			return s.replyInWords(ctx, sessionID, said, session.Stage, plan.Origin, plan.Source)
		}
	}

	// A question about the photograph is answered about the photograph.
	//
	// «А этот товар у вас есть?» after a photo card is not a shopping request
	// and not a question the planner can read: the thing it refers to is on
	// the card, and the consultation is the one turn that has the card.
	if !answering && refersToPhoto(lastUserMessage(conversation)) {
		if photo, _ := s.recentPhoto(ctx, sessionID); photo != nil {
			if said := s.Consult(ctx, sessionID, plan.Source, conversation); said.Text != "" {
				return s.replyInWords(ctx, sessionID, said, session.Stage, plan.Origin, plan.Source)
			}
		}
	}

	// A brand on its own is a question, not a list.
	//
	// «Мне нужен vivene sabo» names a hundred and ninety-five products. The
	// planner turned that into one position and the shelf answered with
	// whichever of them was cheapest, or with nothing when the spelling did
	// not match. The consultation knows the brand's kinds and asks which.
	if !answering && s.namesBrandOnly(ctx, plan.Source, lastUserMessage(conversation)) {
		if said := s.Consult(ctx, sessionID, plan.Source, conversation); said.Text != "" {
			return s.replyInWords(ctx, sessionID, said, session.Stage, plan.Origin, plan.Source)
		}
	}

	// A question about the chosen products is answered, never re-shopped.
	//
	// "Сделай сравнение тех, которых я выбрал" was planned as a task: it asked
	// for a scalp type and then built a second list out of the two products
	// being compared. The prompt now calls this a question, and this makes it
	// true regardless — but only when there is actually something on screen to
	// compare, so an ordinary "что лучше для сухой кожи" still shops.
	//
	// A proposal counts as something on screen. It is what the buyer is
	// looking at before they press the button, and "сравни все варианты" over
	// an unapproved list used to be re-planned as a new shopping request — the
	// list they were asking about was the one thing the turn did not consider.
	if !answering && AsksToCompare(lastUserMessage(conversation)) &&
		(len(s.chosenInList(ctx, sessionID)) > 1 || s.hasScreenOffer(ctx, sessionID)) {
		if said := s.Consult(ctx, sessionID, plan.Source, conversation); said.Text != "" {
			return s.replyInWords(ctx, sessionID, said, session.Stage, plan.Origin, plan.Source)
		}
	}

	// An acceptance is answered by the thing that was offered.
	//
	// "Могу коротко сравнить его с Sanoro по объёму и цене" — "давай". That
	// turn used to be planned, because one word is not a shopping request and
	// the planner had to make something of it anyway; it came back either as a
	// question about which balms were meant or as a list rebuilt from nothing.
	// The offer is the assistant's own, so the consultation is what owes the
	// answer.
	//
	// Either half is enough. The assistant offered in as many words to explain
	// something, or its previous turn was a consultation at all — and an
	// acceptance of a conversation is a request to carry on having it, not a
	// new shopping list built out of the word "давай".
	// «Собирай», «Покупаю», «Беру» after a consultation that named products
	// is the buyer taking those products, not asking for more words. The
	// consultation used to get this turn and repeat itself — «Есть BELITA
	// amore основа под макияж, 48 сомони — в наличии» four times over, and
	// no basket. The planner is asked once more with the named products in
	// front of it (see withRecommended) and told to pin them.
	if !answering && WantsToBuyNamed(lastUserMessage(conversation)) && s.lastReplyWasWords(ctx, sessionID) {
		if named := s.recommendedProducts(ctx, sessionID); len(named) > 0 {
			if forced := s.forceList(ctx, forPlanner, assistantPinRequest); forced != nil {
				s.rememberBudget(ctx, sessionID, goalKey(forced.Goal), maxQuestionsPerGoal)
				return s.propose(ctx, sessionID, forced, assistantPinnedReply)
			}
		}
	}

	if !answering && IsBareAcceptance(lastUserMessage(conversation)) &&
		(offersToTell(consultOffer(conversation)) || s.lastReplyWasWords(ctx, sessionID)) {
		if said := s.Consult(ctx, sessionID, plan.Source, conversation); said.Text != "" {
			return s.replyInWords(ctx, sessionID, said, session.Stage, plan.Origin, plan.Source)
		}
	}

	// A described reaction beats a clarifying question.
	//
	// "У меня кожа болит" was classified as a request one detail short of a
	// list, so this branch ran first and asked when the pain started and what
	// else hurt — a triage question, from a cosmetics shop, instead of the one
	// sentence that says stop using it and wash it off.
	//
	// The planner is told not to do that, and mostly will not. This does not
	// rely on it: whether somebody in pain gets the safe answer should not
	// turn on a model picking the right branch.
	//
	// Unless the message is a request for the shelf. «Покраснения после
	// умывания» inside «подберите уход из 5 ступеней, бюджет 1000» is a
	// feature of the skin the list is for; answered as a complaint, the buyer
	// got triage and a question about what they had been using, and the list
	// they asked for never appeared.
	if plan.Refinement != nil && DescribesReaction(lastUserMessage(conversation)) &&
		!AsksToBuy(lastUserMessage(conversation)) {
		if said := s.Consult(ctx, sessionID, plan.Source, conversation); said.Text != "" {
			return s.replyInWords(ctx, sessionID, said, session.Stage, plan.Origin, plan.Source)
		}
	}

	if plan.Refinement != nil && asked < maxQuestionsPerGoal {
		// The same question twice is not a clarification, it is a loop: the
		// buyer answered «Для лица» and was asked the age again, word for
		// word. The answer they gave is the answer; the list is built from it.
		if lastQuestion != "" && sameQuestion(plan.Refinement.Question, lastQuestion) {
			if len(plan.Items) > 0 {
				s.rememberBudget(ctx, sessionID, key, maxQuestionsPerGoal)
				plan.Refinement = nil
				return s.propose(ctx, sessionID, plan, assistantSkippedReply)
			}
			if listWanted {
				if forced := s.forceList(ctx, forPlanner, assistantSkipRequest); forced != nil {
					s.rememberBudget(ctx, sessionID, key, maxQuestionsPerGoal)
					return s.propose(ctx, sessionID, forced, assistantSkippedReply)
				}
			}
		}
		return s.askRefinement(ctx, sessionID, plan, key, asked+1)
	}

	// Nothing to buy and nothing left to ask.
	//
	// This is where a question lands. The planner could not turn it into a
	// list because it was never a purchase request — "можно ли ниацинамид с
	// ретинолом", "сколько хранится сыворотка после вскрытия" — and the
	// inherited behaviour was to tell the buyer to rephrase, which is the
	// assistant blaming them for asking.
	//
	// So the consultation gets the turn first, grounded in this shop's own
	// catalogue and INCI table. It returns an empty answer when the question
	// touches nothing we stock, and only then does the old reply stand: a
	// canned "не нашлось" is honest, and a fluent answer about products we do
	// not sell is not.
	if len(plan.Items) == 0 {
		// Not for a conversation that has to end in a list. The model
		// answered «Уход» with a paragraph about one cream and an offer to
		// continue; the buyer had named a budget and a recipient three turns
		// ago and was still waiting for the list. The same request the skip
		// button sends — «соберите на ваш вкус» — turns the paragraph into
		// positions, and only when that also comes back empty does the
		// consultation get the turn.
		if listWanted {
			if forced := s.forceList(ctx, forPlanner, assistantSkipRequest); forced != nil {
				s.rememberBudget(ctx, sessionID, key, maxQuestionsPerGoal)
				return s.propose(ctx, sessionID, forced, assistantSkippedReply)
			}
		}

		// The canned reply is a Consultation with no chips under it, which is
		// what it is: a sentence with nothing to choose between.
		said := Consultation{Text: emptyPlanReply(plan.Origin)}

		if answer := s.Consult(ctx, sessionID, plan.Source, conversation); answer.Text != "" {
			said = answer
		}

		return s.replyInWords(ctx, sessionID, said, session.Stage, plan.Origin, plan.Source)
	}

	// A list whose every position the shelf cannot answer is not a list.
	//
	// «Подарок маме на 400» planned as one «подарочный набор», the shop's only
	// set was out of stock, and the card went on screen with nothing under it
	// and a sentence saying so. The assortment rule lets the planner build a
	// gift from single products; it has to be told that the sets are gone.
	if listWanted && !s.anyResolves(ctx, sessionID, plan) {
		if forced := s.forceList(ctx, forPlanner, assistantSkipRequest+" "+assistantNoSetsHint); forced != nil &&
			s.anyResolves(ctx, sessionID, forced) {
			plan = forced
		}
	}

	s.rememberBudget(ctx, sessionID, key, asked)

	return s.propose(ctx, sessionID, plan, assistantProposedReply)
}

// assistantNoSetsHint is added to the forced request when a list resolved to
// nothing on the shelf: the planner's next try should build from what is there.
const assistantNoSetsHint = "Готовых наборов в наличии нет — подберите отдельные средства под получателя и бюджет."

// assistantPinRequest is what the buyer's «собирай» says to the planner: the
// products the previous answer named, as positions, each pinned by
// product_ref from the note the planner is shown.
const assistantPinRequest = "Соберите список ровно из товаров, которые вы посоветовали в прошлом ответе и которые есть в наличии: " +
	"одна позиция на товар, с product_ref из справки «ЧТО АССИСТЕНТ СОВЕТОВАЛ», ничего не добавляйте от себя, без вопросов."

// assistantPinnedReply introduces that list.
const assistantPinnedReply = "Собрал из того, что советовал:"

// modelDownReply is what the buyer reads when the model cannot be reached.
// A sentence, not a list: a list built without the model is a guess with a
// confident face, and the buyer has no way to tell it from an answer.
const modelDownReply = "Сейчас не получается связаться с моделью, и собирать список наугад я не буду. " +
	"Попробуйте ещё раз через минуту — ваше сообщение я сохранил."

// forceList asks the planner once more with the skip request appended, the
// way the «хватит вопросов» button does, and returns the list or nil.
//
// Nil rather than a question: a forced turn that comes back with another
// question has failed at the one thing it was for, and the caller falls
// through to whatever it would have done anyway.
func (s *Service) forceList(
	ctx context.Context,
	forPlanner []dto.Message,
	hint string,
) *planner.Plan {
	msgs := make([]dto.Message, 0, len(forPlanner)+1)
	msgs = append(msgs, forPlanner...)
	msgs = append(msgs, dto.Message{Role: dto.RoleUser, Content: hint})

	plan, err := s.planner.Plan(ctx, msgs, "")
	if err != nil {
		s.log.Warn("forced list: planner failed", zap.Error(err))
		return nil
	}
	if plan == nil || len(plan.Items) == 0 {
		return nil
	}
	plan.Refinement = nil
	return plan
}

// anyResolves reports whether at least one position of the plan lands on a
// product the shop has. The same resolution propose runs, one pass earlier.
func (s *Service) anyResolves(ctx context.Context, sessionID int64, plan *planner.Plan) bool {
	return s.preselected(ctx, sessionID, plan).titles() != nil
}

// listStems are the words that say a conversation is a purchase with a frame
// around it — money, a gift, a person — and so must end in a list.
var listStems = []string{
	"бюджет", "сомон", "подар", "маме", "мама", "жене", "девушк", "мужу", "парню",
	"сестр", "подруг", "брату", "папе", "уложи", "собер", "подбер", "хочу купить",
	"нужен набор", "нужно собрать",
}

// sameQuestion reports whether two questions ask the same thing.
//
// The model rewords: «Мама взрослая или это подарок для подростка?» came back
// as «Это подарок взрослой маме или подростку?» one turn later, and an exact
// comparison let it through. The words that carry the question — stems of
// anything four letters or longer — overlap almost entirely when it is the
// same question and hardly at all when it is a new one.
func sameQuestion(a, b string) bool {
	stems := func(text string) map[string]bool {
		out := map[string]bool{}
		for _, w := range strings.Fields(strings.ToLower(text)) {
			w = strings.Trim(w, "?!.,:;«»\"'()")
			r := []rune(w)
			if len(r) < 4 {
				continue
			}
			if len(r) > 5 {
				r = r[:5]
			}
			out[string(r)] = true
		}
		return out
	}
	sa, sb := stems(a), stems(b)
	if len(sa) == 0 || len(sb) == 0 {
		return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
	}
	common := 0
	for s := range sa {
		if sb[s] {
			common++
		}
	}
	union := len(sa) + len(sb) - common
	return float64(common)/float64(union) >= 0.5
}

// shortReply is an answer rather than a request: a few words, no question.
func shortReply(text string) bool {
	text = strings.TrimSpace(text)
	return text != "" && !strings.Contains(text, "?") && len(strings.Fields(text)) <= 4
}

// wantsList reads the buyer's own messages for the frame.
func wantsList(messages []dto.Message) bool {
	for _, m := range messages {
		if m.Role == dto.RoleAssistant {
			continue
		}
		text := strings.ToLower(m.Content)
		for _, stem := range listStems {
			if strings.Contains(text, stem) {
				return true
			}
		}
	}
	return false
}

// activeListHeading names the service note in a way the prompt can point at.
// The prompt quotes it; changing one without the other leaves the model
// reading a heading it was never told about.
const activeListHeading = "СПИСОК, КОТОРЫЙ УЖЕ СОБРАН"

// activeGroup is one task of the list the buyer currently has, reduced to what
// the planner needs to rewrite it: the exact name and the positions under it.
type activeGroup struct {
	Goal  string
	Items []dto.PlanItem
}

// withActiveList hands the planner the list the buyer is already looking at.
//
// It is the missing half of an amendment. The planner receives the words of
// each turn and nothing else — the positions live in the plan jsonb and in the
// cart, neither of which is a message — so "добавь туда шампунь" arrived as a
// request to build something out of one word. The model duly built a second
// list containing that one word, named it something new, and said it had added
// to the first.
//
// The context is appended rather than prepended because the planner keeps only
// the tail of a conversation; splitContext then lifts it out of the tail
// entirely, so it survives however long the chat gets.
func (s *Service) withActiveList(
	ctx context.Context,
	sessionID int64,
	conversation []dto.Message,
) []dto.Message {
	list := s.activeList(ctx, sessionID)
	if list == "" {
		return conversation
	}

	// Copied rather than appended in place: the caller's slice goes on to the
	// consultation, which reads every non-assistant message as the buyer's own
	// words, and appending onto a slice with spare capacity is how a note like
	// this one leaks into somebody else's view of the conversation.
	out := make([]dto.Message, 0, len(conversation)+1)
	out = append(out, conversation...)
	return append(out, dto.Message{Role: dto.RoleContext, Content: list})
}

// activeList reads whichever copy of the buyer's list is authoritative.
//
// This used to be gated on the session stage — proposed or cart, nothing else
// — and the gate was wrong in the one case that matters most. Answering a
// question in words sets the stage to clarifying (replyInWords), so a buyer
// who reads a proposed list and asks "а кто производитель?" leaves the stage
// saying they are mid-interrogation while seven positions sit on their screen.
// The next turn was then planned as if nothing were shown, and the assistant
// asked them what they were looking at.
//
// What decides it now is the message the plan hangs off, which is the thing
// the stage was standing in for: a plan stored on a question was never shown,
// and a plan stored on a proposal was. See screenPlan.
//
// The basket wins over the stored plan when both exist. It is what is on
// screen, it is what the buyer has since edited by hand, and it is what
// goalFor will be matching the next plan against.
func (s *Service) activeList(ctx context.Context, sessionID int64) string {
	groups := s.assembledList(ctx, sessionID)
	if len(groups) == 0 {
		groups = s.proposedList(ctx, sessionID)
	}
	return renderActiveList(groups)
}

// assembledList reads the draft basket. A failure is logged and returns
// nothing: the turn is worse without the context and impossible without the
// planner, so this must never be the thing that fails it.
func (s *Service) assembledList(ctx context.Context, sessionID int64) []activeGroup {
	cart, err := s.store.GetDraftCart(ctx, sessionID)
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			s.log.Warn("failed to read the cart for the planner",
				zap.Int64("session_id", sessionID), zap.Error(err))
		}
		return nil
	}

	goals, err := s.store.ListCartGoals(ctx, cart.ID)
	if err != nil {
		s.log.Warn("failed to read cart goals for the planner",
			zap.Int64("cart_id", cart.ID), zap.Error(err))
		return nil
	}

	rows, err := s.store.ListCartItems(ctx, cart.ID)
	if err != nil {
		s.log.Warn("failed to read cart items for the planner",
			zap.Int64("cart_id", cart.ID), zap.Error(err))
		return nil
	}

	byGoal := make(map[int64][]dto.PlanItem, len(goals))
	for _, row := range rows {
		// A position the buyer switched off is a position they said no to.
		// Listing it as part of their list invites the model to put it back.
		if row.GoalID == nil || row.Excluded {
			continue
		}

		qty, _ := row.RequestedQty.Float64()
		byGoal[*row.GoalID] = append(byGoal[*row.GoalID], dto.PlanItem{
			Query:    row.Query,
			Qty:      qty,
			Unit:     row.RequestedUnit,
			Optional: row.Role == sqlc.ItemRoleOptional,
		})
	}

	out := make([]activeGroup, 0, len(goals))
	for _, goal := range goals {
		if positions := byGoal[goal.ID]; len(positions) > 0 {
			out = append(out, activeGroup{Goal: goal.Goal, Items: positions})
		}
	}
	return out
}

// proposedList reads the list that is on screen but not yet approved.
func (s *Service) proposedList(ctx context.Context, sessionID int64) []activeGroup {
	held, ok := s.screenPlan(ctx, sessionID)
	if !ok {
		return nil
	}
	return []activeGroup{{Goal: held.Goal, Items: planView(held).Items}}
}

// hasScreenOffer reports whether a list is on screen awaiting approval.
//
// Cheap on purpose: it reads the stored plan and stops there. Resolving the
// products under it is the consultation's job, and doing it here would price a
// whole list on every turn just to decide which branch to take.
func (s *Service) hasScreenOffer(ctx context.Context, sessionID int64) bool {
	_, ok := s.screenPlan(ctx, sessionID)
	return ok
}

// renderActiveList writes the note the planner reads.
//
// It says twice over that this is the service talking, because the model
// receives it as prose next to the buyer's own sentences and the difference
// decides whether it answers the buyer or answers us.
func renderActiveList(groups []activeGroup) string {
	if len(groups) == 0 {
		return ""
	}

	var b strings.Builder
	b.WriteString("# " + activeListHeading + "\n\n")
	b.WriteString("Это служебная справка от системы, а не слова покупателя: " +
		"то, что у него сейчас на экране. Отвечай на его последнее сообщение.\n")

	for _, group := range groups {
		name := strings.TrimSpace(group.Goal)
		if name == "" {
			name = defaultGoal
		}

		fmt.Fprintf(&b, "\nСписок «%s»:\n", name)
		for _, item := range group.Items {
			fmt.Fprintf(&b, "  · %s", item.Query)
			if amount := amountOf(item.Qty, item.Unit); amount != "" {
				fmt.Fprintf(&b, " — %s", amount)
			}
			b.WriteString("\n")
		}
	}

	b.WriteString("\nПросьба меняет состав такого списка — goal повторяет его " +
		"имя дословно, а items содержат весь обновлённый состав, а не только " +
		"добавленное.\n")

	return b.String()
}

// amountOf renders a quantity, and renders nothing when there is none: an
// invented "1 шт" next to a position the planner never counted is a number
// nobody chose.
//
// A unit nobody stated prints the bare number rather than a trailing space —
// the planner is allowed to leave the unit out, and «4 » is the blank showing
// through.
func amountOf(qty float64, unit string) string {
	if qty <= 0 {
		return ""
	}
	if unit = strings.TrimSpace(unit); unit == "" {
		return trimFloat(qty)
	}
	return trimFloat(qty) + " " + unit
}

// replyInWords answers a turn that produced no list.
//
// Two callers now — a consultation and the older "could not build a list"
// fallback — and they must leave the session in the same state, or a chat that
// answered a question would land in a different stage from one that could not
// answer at all, and the composer would behave differently for no reason the
// buyer could see.
//
// The stage the chat was in is carried in rather than assumed. See
// stageAfterWords: an answer given in words is not a withdrawal of the list on
// screen, and this used to write "clarifying" over the top of it.
func (s *Service) replyInWords(
	ctx context.Context,
	sessionID int64,
	said Consultation,
	stage sqlc.SessionStage,
	origin planner.Origin,
	source dto.Source,
) (*dto.SendMessageResponse, error) {
	if _, err := s.store.AddMessage(ctx, sqlc.AddMessageParams{
		SessionID: sessionID,
		Role:      string(dto.RoleAssistant),
		Content:   said.Text,
	}); err != nil {
		return nil, apperr.Internal("failed to store reply", err)
	}

	next := stageAfterWords(stage)
	if next != stage {
		if err := s.setStage(ctx, sessionID, next); err != nil {
			return nil, err
		}
	}

	resp := &dto.SendMessageResponse{
		Type:   dto.ChatTypeNothing,
		Stage:  dto.SessionStage(next),
		Reply:  said.Text,
		Origin: string(origin),
		Source: source,
	}

	// The taps ride in the same field the planner's question uses, so the
	// client has one way of drawing a choice rather than two. The question is
	// left empty on purpose: it has already been said in Reply, and repeating
	// it inside the chip box would print the same sentence twice — see
	// dto.Refinement.
	if len(said.Options) > 0 {
		resp.Refinement = &dto.Refinement{Options: said.Options}
	}

	return resp, nil
}

// stageAfterWords is where a spoken answer leaves the chat.
//
// It used to leave it in "clarifying" unconditionally, and that was the bug
// that made the assistant argue with its own screen. A list is proposed, the
// buyer reads it and asks «а кто производитель?», the consultation answers —
// and the answer, by being an answer, moved the session out of "proposed". The
// list was still on screen with its button under it, but ApprovePlan requires
// "proposed", so pressing «Да, собирай» came back with «этот список уже не ждёт
// подтверждения». The buyer had done nothing wrong; asking a question had
// silently withdrawn the offer.
//
// So: answering in words does not withdraw anything. A proposal stays a
// proposal until it is approved or replaced, and a basket stays a basket. Only
// a chat with nothing on screen is left mid-clarification, which is what
// "clarifying" was always meant to mean.
//
// The response Stage travels to the client, which keeps the approve button live
// for "proposed" — so this is also what puts the button back where the buyer can
// see it after a question.
func stageAfterWords(stage sqlc.SessionStage) sqlc.SessionStage {
	switch stage {
	case sqlc.SessionStageProposed, sqlc.SessionStageCart:
		return stage
	default:
		return sqlc.SessionStageClarifying
	}
}

// askRefinement answers the turn with the question alone.
//
// The list is held back for every question now, not only the ones that rescale
// it. The buyer asked to be consulted on each point and to be asked for a yes
// at the end, and a basket assembled underneath an open question is an answer
// given before they had finished speaking.
//
// The plan is stored on the question anyway. It is what "Хватит, показывай
// список" promotes, and holding it here means cutting the questions short
// costs no second call to the model and cannot quietly produce a different
// list from the one the assistant already had in hand.
func (s *Service) askRefinement(
	ctx context.Context,
	sessionID int64,
	plan *planner.Plan,
	key string,
	asked int32,
) (*dto.SendMessageResponse, error) {
	encoded, err := encodePlan(plan)
	if err != nil {
		return nil, apperr.Internal("failed to encode the plan", err)
	}

	if _, err := s.store.AddMessage(ctx, sqlc.AddMessageParams{
		SessionID: sessionID,
		Role:      string(dto.RoleAssistant),
		Content:   plan.Refinement.Question,
		Plan:      encoded,
	}); err != nil {
		return nil, apperr.Internal("failed to store the question", err)
	}

	s.rememberBudget(ctx, sessionID, key, asked)

	if err := s.setStage(ctx, sessionID, sqlc.SessionStageClarifying); err != nil {
		return nil, err
	}

	return &dto.SendMessageResponse{
		Type:  dto.ChatTypeQuestion,
		Stage: dto.StageClarifying,
		Refinement: &dto.Refinement{
			Question: plan.Refinement.Question,
			Options:  plan.Refinement.Options,
		},
		QuestionsLeft: int(maxQuestionsPerGoal - asked),
		Origin:        string(plan.Origin),
		Source:        plan.Source,
	}, nil
}

// propose puts the list on screen and waits for the buyer to agree to it.
func (s *Service) propose(
	ctx context.Context,
	sessionID int64,
	plan *planner.Plan,
	reply string,
) (*dto.SendMessageResponse, error) {
	// The assistant's own sentence wins over the fallback: it is the only part
	// of the turn that can say what just changed.
	if note := strings.TrimSpace(plan.Note); note != "" {
		reply = note
	}

	if amountsMissing(plan.Items) {
		reply += noAmountsNote
	}

	// What the buyer is actually being asked to approve, named. The list on
	// screen used to speak in categories while the choice under each of them
	// had already been made — so the one resolution feeds both the sentence and
	// the card, and the card is stored already naming its products.
	//
	// The session goes in because the basket decides half the answer: a position
	// that would land on something already in the list is named by that, not by
	// what the shelf resolves to now.
	picked := s.preselected(ctx, sessionID, plan)

	// What the budget did to the list, after the assistant's own sentence and
	// before the products: it is a correction to what was just said, and the
	// products underneath are the result of it.
	if picked.Note != "" {
		reply = joinSentences(reply, picked.Note)
	}

	reply = withPreselected(reply, picked.Named)
	titles := picked.titles()
	ids, images := picked.identities()
	prices := picked.prices()
	if titles == nil {
		ids, images, prices = nil, nil, nil
	}

	encoded, err := encodeProposal(plan, titles, ids, images, prices)
	if err != nil {
		return nil, apperr.Internal("failed to encode the plan", err)
	}

	message, err := s.store.AddMessage(ctx, sqlc.AddMessageParams{
		SessionID: sessionID,
		Role:      string(dto.RoleAssistant),
		Content:   reply,
		Plan:      encoded,
	})
	if err != nil {
		return nil, apperr.Internal("failed to store the list", err)
	}

	if err := s.setStage(ctx, sessionID, sqlc.SessionStageProposed); err != nil {
		return nil, err
	}

	return &dto.SendMessageResponse{
		Type:  dto.ChatTypePlan,
		Stage: dto.StageProposed,

		// The words that introduce the list travel with it. The client used to
		// keep its own copy of every such sentence, which is how a change of
		// wording on one side quietly disagreed with the other.
		Reply:     reply,
		MessageID: message.ID,
		Plan: planView(storedPlan{
			Goal:         plan.Goal,
			Source:       plan.Source,
			Items:        plan.Items,
			Picked:       titles,
			PickedIDs:    ids,
			PickedImages: images,
			PickedPrices: prices,
		}),
		Origin: string(plan.Origin),
		Source: plan.Source,
	}, nil
}

// SkipQuestions is the way out of the interrogation.
//
// Five questions the buyer has no answer to — they do not know this shop's
// assortment any better than the model does — is a chat with no exit, because
// the list, the basket and the confirmation all sit behind them. This promotes
// the plan the assistant was already holding.
//
// It is not agreement. The list still has to be approved afterwards, so
// nothing is ever bought on the strength of somebody losing patience.
func (s *Service) SkipQuestions(
	ctx context.Context,
	userID, sessionID int64,
) (*dto.SendMessageResponse, error) {
	session, err := s.ownedSession(ctx, userID, sessionID)
	if err != nil {
		return nil, err
	}
	if session.Stage == sqlc.SessionStageLocked {
		return nil, apperr.Conflict(errChatLocked)
	}
	if session.Stage != sqlc.SessionStageClarifying {
		return nil, apperr.Conflict("сейчас нет открытых вопросов")
	}

	latest, err := s.store.LatestPlanMessage(ctx, sessionID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, apperr.Internal("failed to read the plan", err)
	}

	held, ok := decodePlan(latest.Plan)
	if errors.Is(err, pgx.ErrNoRows) || !ok {
		// The question was asked before any list existed. That is the
		// planner's branch C — one question, no list held back behind it —
		// and it used to make the button under the question fail with
		// «список ещё не собран»: the buyer pressed "skip the questions" and
		// was told to type the request they had just typed. Skipping is a
		// message, and the prompt already knows the message: «соберите на
		// ваш вкус» closes the checklist and goes straight to the list. So
		// that is what is sent, in the buyer's name, because it is what the
		// button says.
		return s.SendMessage(ctx, userID, sessionID, dto.SendMessageRequest{
			Content: assistantSkipRequest,
		})
	}

	// The budget is spent, not merely paused: "хватит" is about this task, and
	// a question that comes back after the buyer said stop is worse than the
	// one they stopped.
	s.rememberBudget(ctx, sessionID, goalKey(held.Goal), maxQuestionsPerGoal)

	defer func() {
		if err := s.store.TouchSession(ctx, sessionID); err != nil {
			s.log.Warn("failed to touch session",
				zap.Int64("session_id", sessionID), zap.Error(err))
		}
	}()

	return s.propose(ctx, sessionID, &planner.Plan{
		Goal:   held.Goal,
		Budget: held.Budget,
		Source: held.Source,
		Items:  held.Items,
	}, assistantSkippedReply)
}

// ApprovePlan is the buyer saying yes, and the only thing that assembles a
// basket.
//
// It names the message it approves. Without that, agreement would mean "build
// whatever you think I meant, now" — and what the assistant thinks now is not
// necessarily what was on screen when the buyer read it.
func (s *Service) ApprovePlan(
	ctx context.Context,
	userID, sessionID int64,
	req dto.ApproveRequest,
) (*dto.SendMessageResponse, error) {
	if err := s.validate.Struct(req); err != nil {
		return nil, apperr.FromValidator(err)
	}

	session, err := s.ownedSession(ctx, userID, sessionID)
	if err != nil {
		return nil, err
	}
	if session.Stage == sqlc.SessionStageLocked {
		return nil, apperr.Conflict(errChatLocked)
	}
	if session.Stage != sqlc.SessionStageProposed {
		return nil, apperr.Conflict("этот список уже не ждёт подтверждения")
	}

	latest, err := s.store.LatestPlanMessage(ctx, sessionID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, apperr.NotFound("список не найден")
		}
		return nil, apperr.Internal("failed to read the plan", err)
	}

	// Approving anything but the newest list means approving one that has
	// since been corrected — the buyer scrolled up and agreed to a version
	// they had already replaced.
	if latest.ID != req.MessageID {
		return nil, apperr.Conflict("список изменился — подтвердите последнюю версию")
	}

	held, ok := decodePlan(latest.Plan)
	if !ok {
		return nil, apperr.Conflict("список пуст — напишите, что нужно купить")
	}

	defer func() {
		if err := s.store.TouchSession(ctx, sessionID); err != nil {
			s.log.Warn("failed to touch session",
				zap.Int64("session_id", sessionID), zap.Error(err))
		}
	}()

	built, err := s.assembleCart(ctx, userID, sessionID, &planner.Plan{
		Goal:   held.Goal,
		Budget: held.Budget,
		Source: held.Source,
		Items:  held.Items,
	})
	if err != nil {
		return nil, err
	}

	cart := built.Cart
	reply := approveReply(built, cart.ItemCount)
	if cart.ItemCount == 0 && nothingChosen(cart) {
		reply = assistantNothingChosenReply
	}

	if _, err := s.store.AddMessage(ctx, sqlc.AddMessageParams{
		SessionID: sessionID,
		Role:      string(dto.RoleAssistant),
		Content:   reply,
		CartID:    &cart.ID,
	}); err != nil {
		return nil, apperr.Internal("failed to store reply", err)
	}

	// An empty basket still lands on the basket stage rather than rolling the
	// agreement back. Nothing is wrong with the list — the shops are out of
	// what it asks for — and re-opening the questions would interrogate the
	// buyer about a task whose ingredients do not exist. Leaving them here
	// leaves them where they can act: the composer is live, and "а если без
	// барбариса" reassembles.
	if err := s.setStage(ctx, sessionID, sqlc.SessionStageCart); err != nil {
		return nil, err
	}

	s.recordEvent(ctx, userID, "cart_approved", map[string]any{"session_id": sessionID, "message_id": req.MessageID})
	return &dto.SendMessageResponse{
		Type:  dto.ChatTypeResult,
		Stage: dto.StageCart,

		// The sentence travels with the basket, exactly as the proposal's does.
		// It used to be written into the chat and left out of the response, so
		// the client had to invent its own — and what it invented had no branch
		// for the approval that changed nothing: "Добавил в список:" over an
		// untouched basket, which is the claim the stored reply had already been
		// fixed not to make.
		Reply:      reply,
		Cart:       cart,
		Added:      built.Added,
		Updated:    built.Updated,
		Source:     held.Source,
		Disclaimer: disclaimerFor(s.sources, cart),
	}, nil
}

// maxNamedProducts bounds how much of the basket the reply reads out.
//
// Five, then a count. A reply that names twelve products is the basket printed
// twice — it is on screen directly underneath — and the point of naming any of
// them is to let the buyer check that what went in is what was talked about.
const maxNamedProducts = 5

// approveReply says what the approval actually did, in the names of the things
// it did it with.
//
// The order of the branches is the point. "Ничего не добавил" has to be tested
// before "добавил не всё", because an approval that moved nothing satisfies
// both — and answering it with "Добавил в корзину:" is how an amendment that
// silently did nothing still read as though it had worked.
//
// What follows the colon is the second half of the same defect. "Добавил в
// корзину: крем для тела 1 шт" repeats the position the buyer just approved,
// which is the one thing they already know; it says nothing about which of the
// shop's four body creams they will be handed, and it reads identically whether
// the assembly picked the product the assistant had been discussing or another
// one. The products are named because that is the claim worth checking.
// A quantity change is the third thing an approval can do, and it is neither
// of the other two: nothing was added, and something did happen. It is
// reported alongside the additions rather than instead of them, because one
// plan can do both — a new cream and a fourth bottle of the perfume — and the
// buyer approved the whole list.
// nothingChosen is an empty basket whose positions do have products: the
// shelf answered, the assembly did not take anything from it.
func nothingChosen(cart *dto.Cart) bool {
	for _, goal := range cart.Goals {
		for _, item := range goal.Items {
			if item.Excluded || len(item.Options) == 0 {
				continue
			}
			if firstChosen(item.Options) == nil {
				return true
			}
		}
	}
	return false
}

func approveReply(built assembled, itemCount int) string {
	switch {
	case itemCount == 0:
		return assistantNotFoundReply
	case built.Added == 0 && built.Updated == 0:
		return assistantNothingNewReply
	case built.Added == 0:
		return withUpdated("", built.Changed)
	case built.Added < itemCount:
		return withUpdated(withProducts(assistantAddedReply, built.Bought), built.Changed)
	default:
		return withUpdated(withProducts(assistantFoundReply, built.Bought), built.Changed)
	}
}

// withUpdated hangs the changed amounts off whatever the approval had already
// said, or stands on its own when adding was not what this approval did.
//
// Each line names the product actually in the basket and the amount it now
// asks for. The old number is left out: the buyer has just read it on screen,
// and "с 1 до 4" spends a line saying what «теперь 4 шт» already means.
func withUpdated(reply string, changed []requantified) string {
	if len(changed) == 0 {
		return reply
	}

	var b strings.Builder
	if reply = strings.TrimSpace(reply); reply != "" {
		b.WriteString(reply)
		b.WriteString("\n\n")
	}
	b.WriteString(assistantUpdatedReply)

	named := changed
	rest := 0
	if len(named) > maxNamedProducts {
		rest = len(named) - maxNamedProducts
		named = named[:maxNamedProducts]
	}

	for _, u := range named {
		fmt.Fprintf(&b, "\n· %s — теперь %s", u.Title, amountOf(u.Qty, u.Unit))
	}
	if rest > 0 {
		fmt.Fprintf(&b, "\n· и ещё %d %s", rest,
			plural(rest, "позиция", "позиции", "позиций"))
	}
	return b.String()
}

const (
	// preselectedHeading opens the list of what the proposal has already
	// chosen. Present tense and no claim of having done anything: nothing is in
	// the basket yet, and the button underneath is what would put it there.
	preselectedHeading = "Предвыбрано:"

	// preselectedFooter says the choice is still the buyer's. Naming a product
	// without it reads as a decision announced rather than offered — and the
	// card does carry the other variants.
	preselectedFooter = "Если всё так — нажмите «Да, собирай»."
)

// withPreselected appends what a proposal would actually add to the sentence
// that introduces it.
//
// The defect, from live QA: «какие духи подходят парням» → «свежий» was
// answered with a list reading "парфюмерная вода, 1 шт", while the card below
// already had one specific bottle pre-selected — Hanabi, восточные, 50 мл, 281
// сомони. Everything the buyer needed to catch the mismatch was on the server
// at that moment and none of it was in the sentence. Approving that list was
// agreeing to a product nobody had said out loud.
//
// The same five-then-a-count limit as the approval, for the same reason: the
// cards are directly underneath, and reading a dozen of them out is the screen
// printed twice.
//
// Nothing resolved means nothing is claimed. The positions are on screen with
// their own "не нашлось" against them, and a heading over an empty list would
// promise a choice that was never made.
func withPreselected(reply string, picked []boughtProduct) string {
	if len(picked) == 0 {
		return reply
	}

	var b strings.Builder
	if reply = strings.TrimSpace(reply); reply != "" {
		b.WriteString(reply)
		b.WriteString("\n\n")
	}
	b.WriteString(withProducts(preselectedHeading, picked))
	b.WriteString("\n")
	b.WriteString(preselectedFooter)
	return b.String()
}

// withProducts hangs the SKUs off the opening sentence.
//
// Nothing was found for any of the positions — every entry went in unpriced —
// leaves the opening sentence on its own rather than an empty colon: the basket
// under it says "не нашлось" against each line, and that is the honest version
// of the same news.
func withProducts(opening string, bought []boughtProduct) string {
	if len(bought) == 0 {
		return opening
	}

	named := bought
	rest := 0
	if len(named) > maxNamedProducts {
		rest = len(named) - maxNamedProducts
		named = named[:maxNamedProducts]
	}

	var b strings.Builder
	b.WriteString(opening)

	// A list for several people is read one person at a time. Printed flat it
	// is a column of products and a buyer counting on their fingers which of
	// the two baskets the hand cream belongs to — and that is the same question
	// the whole recipient axis exists to answer.
	last := ""
	grouped := servesSeveral(named)

	for _, p := range named {
		if grouped && p.For != last {
			last = p.For
			fmt.Fprintf(&b, "\n%s:", capitaliseFirst(orAnyone(p.For)))
		}
		line := productLine(p)
		if p.Reason != "" {
			line += ": " + p.Reason
		}
		fmt.Fprintf(&b, "\n· %s", line)
	}

	if rest > 0 {
		fmt.Fprintf(&b, "\n· и ещё %d %s", rest,
			plural(rest, "позиция", "позиции", "позиций"))
	}
	return b.String()
}

// servesSeveral reports whether these lines are for more than one person.
func servesSeveral(bought []boughtProduct) bool {
	first := ""
	for _, p := range bought {
		if p.For == "" {
			continue
		}
		if first == "" {
			first = p.For
			continue
		}
		if p.For != first {
			return true
		}
	}
	return false
}

// orAnyone names the group a line with nobody on it belongs to. It happens when
// the model attributed most of a list and left one line unmarked, and the
// honest heading for that line is that it is for the errand rather than for a
// person.
func orAnyone(who string) string {
	if who == "" {
		return "в общий набор"
	}
	return who
}

func capitaliseFirst(text string) string {
	runes := []rune(text)
	if len(runes) == 0 {
		return text
	}
	runes[0] = unicode.ToUpper(runes[0])
	return string(runes)
}

// productLine is one SKU as a sentence names it: «Бренд название, объём — цена».
//
// The brand is prefixed only when the name does not already carry it, and the
// volume only when it is not already printed in the name — this catalogue often
// spells both into the name itself, and "Loya Loya сыворотка, 15 мл, 15 мл" is
// what naive concatenation produces. Same test renderNudge makes, for the same
// reason.
func productLine(p boughtProduct) string {
	return productTitle(p) + " — " + trimDecimal(p.Price) + " сомони"
}

// productTitle is the same SKU without its price: «Бренд название, объём».
//
// What the card prints on a position's line. The price is left off there and
// only there — the sentence directly above the card has just read it out, and
// the basket underneath prints it again once the button is pressed — while the
// brand and the volume are the whole point of naming the product at all, so
// they are composed here rather than twice, differently.
func productTitle(p boughtProduct) string {
	line := p.Name
	if p.Brand != "" && !strings.Contains(strings.ToLower(line), strings.ToLower(p.Brand)) {
		line = p.Brand + " " + line
	}
	if p.Volume != nil {
		if volume := trimDecimal(*p.Volume); volume != "" &&
			!strings.Contains(line, volume+" мл") {
			line += ", " + volume + " мл"
		}
	}
	return line
}

// trimDecimal writes a number the way a price tag does: no trailing zeros on a
// whole number, two places when there are kopecks.
func trimDecimal(v decimal.Decimal) string {
	if v.Equal(v.Truncate(0)) {
		return v.StringFixed(0)
	}
	return v.StringFixed(2)
}

// Spinoff opens a new chat for what a closed basket never managed to buy.
//
// A confirmed basket is rendered from live data every time it is opened, so a
// position that was out of stock on Monday shows up as available on Tuesday.
// The chat it belongs to is closed for good, which is the deal — but telling
// somebody the rice is back and leaving them no way to buy it is not better
// than telling them nothing.
func (s *Service) Spinoff(ctx context.Context, userID, sessionID int64) (*dto.SpinoffResponse, error) {
	if _, err := s.ownedSession(ctx, userID, sessionID); err != nil {
		return nil, err
	}

	cart, err := s.currentCart(ctx, userID, sessionID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, apperr.NotFound("корзина ещё не собрана")
		}
		return nil, err
	}

	items, goal, err := s.missingAsPlan(ctx, cart)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, apperr.Conflict("в этом списке нечего добирать")
	}

	title := makeTitle(goal)

	created, err := s.store.CreateSession(ctx, sqlc.CreateSessionParams{
		UserID: userID,
		Title:  title,
	})
	if err != nil {
		return nil, apperr.Internal("failed to create session", err)
	}

	plan := &planner.Plan{Goal: goal, Source: s.preferredSource(), Items: items}
	if _, err := s.propose(ctx, created.ID, plan, assistantSpinoffReply); err != nil {
		return nil, err
	}

	return &dto.SpinoffResponse{Session: dto.SessionSummary{
		ID:        created.ID,
		Title:     title,
		Stage:     dto.StageProposed,
		CreatedAt: created.CreatedAt.Time.Format(time.RFC3339),
		UpdatedAt: created.UpdatedAt.Time.Format(time.RFC3339),
	}}, nil
}

// missingAsPlan turns what the basket failed to buy back into a list.
//
// Positions the buyer switched off themselves are left out: they said no to
// those, and carrying them into a new chat would be re-asking a settled
// question.
func (s *Service) missingAsPlan(
	ctx context.Context,
	cart *dto.Cart,
) ([]dto.SearchItem, string, error) {
	rows, err := s.store.ListCartItems(ctx, cart.ID)
	if err != nil {
		return nil, "", apperr.Internal("failed to read cart items", err)
	}

	byID := make(map[int64]sqlc.ListCartItemsRow, len(rows))
	for _, row := range rows {
		byID[row.ID] = row
	}

	items := make([]dto.SearchItem, 0, len(rows))
	goals := make([]string, 0, len(cart.Goals))

	for _, goal := range cart.Goals {
		wanted := 0

		for _, miss := range goal.Missing {
			if miss.Reason == dto.MissingExcluded {
				continue
			}

			row, ok := byID[miss.ItemID]
			if !ok {
				continue
			}

			qty, _ := row.RequestedQty.Float64()
			items = append(items, dto.SearchItem{
				Query: row.Query,
				Qty:   qty,
				Unit:  row.RequestedUnit,
				Role:  dto.ItemRole(row.Role),
			})
			wanted++
		}

		if wanted > 0 {
			goals = append(goals, goal.Goal)
		}
	}

	// One task keeps its own name, so the new chat still says what it is for.
	// Several would have to be merged under a single goal, and inventing a
	// name that covers both "Плов на 6" and "Лекарства от температуры" would
	// be a worse label than an honest generic one.
	name := "Чего не хватило"
	if len(goals) == 1 {
		name = goals[0]
	}

	return items, name, nil
}

// preferredSource picks the shop a fresh list starts from. It is only a
// starting point: resolveItems prices every position in every live shop
// regardless, so this decides ties and nothing else.
func (s *Service) preferredSource() dto.Source {
	live := s.sources.Live()
	if len(live) == 0 {
		return ""
	}
	return dto.Source(live[0].Code)
}

func (s *Service) setStage(ctx context.Context, sessionID int64, stage sqlc.SessionStage) error {
	err := s.store.SetSessionStage(ctx, sqlc.SetSessionStageParams{ID: sessionID, Stage: stage})
	if err != nil {
		return apperr.Internal("failed to set session stage", err)
	}
	return nil
}

// rememberBudget writes the question counter together with the task it belongs
// to. Writing either without the other would hand the next task the previous
// one's remainder.
//
// A failure here costs the buyer at most one repeated question, which is not
// worth failing the turn over — the list they were waiting for is already
// assembled by the time this runs.
func (s *Service) rememberBudget(ctx context.Context, sessionID int64, key string, asked int32) {
	err := s.store.SetSessionQuestions(ctx, sqlc.SetSessionQuestionsParams{
		ID:             sessionID,
		QuestionsAsked: asked,
		QuestionsGoal:  key,
	})
	if err != nil {
		s.log.Warn("failed to store the question budget",
			zap.Int64("session_id", sessionID), zap.Error(err))
	}
}

// disclaimerFor collects the warnings of the shops the list actually draws
// from. A list is priced across every live shop now, so a pharmacy warning has
// to follow the pharmacy positions into a basket that is mostly groceries —
// tying it to the shop the planner named would drop it exactly when it matters.
func disclaimerFor(sources *source.Registry, cart *dto.Cart) string {
	if cart == nil {
		return ""
	}

	seen := make(map[string]struct{}, len(cart.Shops))
	parts := make([]string, 0, len(cart.Shops))

	for _, shop := range cart.Shops {
		src, ok := sources.ByCode(string(shop.Source))
		if !ok {
			continue
		}

		text := strings.TrimSpace(src.Disclaimer)
		if text == "" {
			continue
		}
		if _, duplicate := seen[text]; duplicate {
			continue
		}
		seen[text] = struct{}{}
		parts = append(parts, text)
	}

	return strings.Join(parts, "\n\n")
}

func (s *Service) ownedSession(ctx context.Context, userID, sessionID int64) (sqlc.GetSessionRow, error) {
	session, err := s.store.GetSession(ctx, sqlc.GetSessionParams{ID: sessionID, UserID: userID})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return session, apperr.NotFound("чат не найден")
		}
		return session, apperr.Internal("failed to read session", err)
	}
	return session, nil
}

func makeTitle(content string) string {
	title := strings.Join(strings.Fields(content), " ")

	runes := []rune(title)
	if len(runes) <= maxTitleRunes {
		return title
	}

	cut := maxTitleRunes
	for i := maxTitleRunes; i > maxTitleRunes-12 && i > 0; i-- {
		if unicode.IsSpace(runes[i]) {
			cut = i
			break
		}
	}

	return strings.TrimSpace(string(runes[:cut])) + "…"
}
