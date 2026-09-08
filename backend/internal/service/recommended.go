package service

import (
	"beauty-ai/internal/dto"
	"context"
	"fmt"
	"strings"

	"go.uber.org/zap"
)

// The assistant recommends one product and the basket gets another.
//
// The consultation answers "какой крем для тела взять" by name — Sanoro, with a
// volume and a price — and the buyer replies "добавьте его". That reply is
// planned like any other: it becomes the position "крем для тела", the assembly
// asks the catalogue which body cream answers it, and the catalogue answers
// with its own best pick. Zenkai went into the basket under a sentence
// recommending Sanoro, and nothing anywhere said the two were different things.
//
// Neither half of that flow was wrong on its own. The planner writes shelf
// language because that is what a list is made of, and the catalogue picks the
// best match because nobody told it a choice had already been made. What was
// missing is the link: the planner never saw which products the assistant had
// just named, so it had no way to pin the position to one.
//
// This is that link, and it is deliberately built out of what is already
// written down rather than out of new state. The assistant's own last reply is
// in chat_messages, the products are in the catalogue, and matching one against
// the other costs a single query on the turns where it matters. A remembered
// list of ids would be a second copy of the same fact, kept in step with the
// conversation by hand.

// recommendedHeading names the note the prompt points at. The prompt quotes it;
// changing one without the other leaves the model reading a heading it was
// never told about.
const recommendedHeading = "ЧТО АССИСТЕНТ СОВЕТОВАЛ В ПРОШЛОМ ОТВЕТЕ"

// maxRecommended bounds the note. A consultation that named more products than
// this was a tour of the shelf rather than a recommendation, and "добавьте его"
// after one of those does not have an antecedent worth guessing at.
const maxRecommended = 4

// rowsPerName is how many rows are read for each name the note can hold.
//
// The same product is a separate row in every shop that stocks it, and the
// dedupe below is in Go rather than in the query — DISTINCT ON would have to
// order by the name first and would then hand back the most expensive
// out-of-stock copy as readily as the cheapest available one. Reading a few
// rows too many is the cheaper half of that trade.
const rowsPerName = 6

// minRecommendedName is how short a product name may be and still count as
// having been named. The test is a substring of a free-form sentence, and a
// three-letter name matches half the alphabet by accident.
const minRecommendedName = 8

// recommendedProduct is one thing the assistant named, and its id.
type recommendedProduct struct {
	ID   int64
	Name string
}

// withRecommended hands the planner the products its own last answer named.
//
// Appended as service context, like the active list and for the same reasons:
// it is the service speaking, not the buyer, and it has to survive the planner
// keeping only the tail of a long conversation.
func (s *Service) withRecommended(
	ctx context.Context,
	sessionID int64,
	conversation []dto.Message,
) []dto.Message {
	note := renderRecommended(s.recommendedProducts(ctx, sessionID))
	if note == "" {
		return conversation
	}

	// Copied rather than appended in place: the caller's slice goes on to the
	// consultation, which reads every non-assistant message as the buyer's own
	// words.
	out := make([]dto.Message, 0, len(conversation)+1)
	out = append(out, conversation...)
	return append(out, dto.Message{Role: dto.RoleContext, Content: note})
}

// recommendedProducts matches the assistant's last spoken reply against the
// catalogue.
//
// Only the immediately preceding turn is read, and only when it was words. Two
// separate reasons, and both matter. A message with a list on it is a proposal
// the buyer can already see and approve position by position — nothing there
// needs pinning. And a consultation five turns back is not what "добавьте его"
// refers to: "его" reaches back exactly one turn, and pinning it to something
// older would be a different way of putting the wrong product in the basket.
//
// Every failure returns nothing: the turn is better with this and must never
// fail because of it.
func (s *Service) recommendedProducts(ctx context.Context, sessionID int64) []recommendedProduct {
	if sessionID == 0 {
		return nil
	}

	var (
		answer  string
		inWords bool
	)
	err := s.store.Pool().QueryRow(ctx, `
		SELECT content, plan IS NULL AND cart_id IS NULL
		  FROM chat_messages
		 WHERE session_id = $1 AND role = 'assistant'
		 ORDER BY id DESC
		 LIMIT 1`, sessionID).Scan(&answer, &inWords)
	if err != nil || !inWords || strings.TrimSpace(answer) == "" {
		return nil
	}

	live := s.sources.Live()
	if len(live) == 0 {
		return nil
	}
	ids := make([]int16, 0, len(live))
	for _, src := range live {
		ids = append(ids, src.ID)
	}

	// Two ways of having been named, and the stricter one wins the order.
	//
	// The whole catalogue name inside the sentence is the certain case, and it
	// is also the rarer one: an assistant writing to a person says "Sanoro,
	// крем для тела" and not "Sanoro крем для тела масло ши, 200 мл". So a
	// brand and the kind of product it makes, both present in the same
	// sentence, count as well — that is how a recommendation is actually
	// phrased, and it is still two independent words of the shop's own data
	// rather than a guess.
	//
	// In stock first, read off products.stock rather than off
	// product_availability. The view is the honest number for "can this be
	// sold right now", and computing it means aggregating every batch and
	// reservation in the shop — two hundred milliseconds on every turn of every
	// chat, to break ties between at most a handful of rows. What is on the
	// shelf is the right precision for an ordering hint, and the assembly
	// checks the real thing when the position is priced.
	rows, err := s.store.Pool().Query(ctx, `
		SELECT p.id, p.name,
		       (position(lower(p.name) in $2) > 0) AS by_name
		  FROM products p
		 WHERE p.source = ANY($1::smallint[])
		   AND p.deleted_at IS NULL
		   AND (
		        (char_length(p.name) >= $3::int AND position(lower(p.name) in $2) > 0)
		     OR (COALESCE(p.brand, '') <> ''
		         AND char_length(p.brand) >= 3
		         AND position(lower(p.brand) in $2) > 0
		         AND COALESCE(p.product_type, '') <> ''
		         AND position(left(lower(split_part(p.product_type, ' ', 1)), 4) in $2) > 0)
		   )
		 ORDER BY by_name DESC, p.stock > 0 DESC, p.price
		 LIMIT $4::int`,
		ids, strings.ToLower(answer), minRecommendedName, rowsPerName*maxRecommended)
	if err != nil {
		s.log.Warn("failed to read what the assistant recommended",
			zap.Int64("session_id", sessionID), zap.Error(err))
		return nil
	}
	defer rows.Close()

	// One line per product, not per shop.
	//
	// Every shop carries its own row for the same thing, so a catalogue of five
	// live shops answers "Dermavia масло для лица" with five identical names
	// under five different ids. Printed as five lines that is a note asking the
	// model to choose between things it cannot tell apart; the first of them is
	// the cheapest one that is actually on a shelf, which is the same pick the
	// assembly would make.
	out := make([]recommendedProduct, 0, maxRecommended)
	seen := make(map[string]struct{}, maxRecommended)

	for rows.Next() {
		var (
			p      recommendedProduct
			byName bool
		)
		if err := rows.Scan(&p.ID, &p.Name, &byName); err != nil {
			return nil
		}
		if _, dup := seen[p.Name]; dup {
			continue
		}
		seen[p.Name] = struct{}{}

		out = append(out, p)
		if len(out) == maxRecommended {
			break
		}
	}
	if rows.Err() != nil {
		return nil
	}
	return out
}

// renderRecommended writes the note the planner reads.
//
// It says twice over that this is the service talking, because the model
// receives it as prose beside the buyer's own sentences, and it says what the
// numbers are for: an id in a note with no instruction attached is a number the
// model will either ignore or print at the buyer.
func renderRecommended(products []recommendedProduct) string {
	if len(products) == 0 {
		return ""
	}

	var b strings.Builder
	b.WriteString("# " + recommendedHeading + "\n\n")
	b.WriteString("Это служебная справка от системы, а не слова покупателя. " +
		"В прошлом ответе ассистент назвал эти товары:\n")

	for _, p := range products {
		fmt.Fprintf(&b, "  · %s — product_ref %d\n", p.Name, p.ID)
	}

	b.WriteString("\nЕсли человек просит взять именно их — «добавьте его», " +
		"«давайте ваш вариант», «тот, что вы советовали», «беру этот», — " +
		"поставь у нужной позиции product_ref с этим номером, а query оставь " +
		"обычным видом товара. Просит что-то другое — product_ref не ставь.\n")

	return b.String()
}
