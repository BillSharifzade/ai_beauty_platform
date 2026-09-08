package planner

import (
	"beauty-ai/internal/dto"
	"context"
	"strings"
)

type Origin string

const (
	OriginKeywords Origin = "keywords"
	OriginModel    Origin = "model"
	OriginCache    Origin = "cache"
)

// Refinement is the follow-up offered next to a finished list instead of
// before it. The assistant assumes a sensible default and lets the buyer
// correct it with one tap, rather than interrogating them first.
type Refinement struct {
	Question string
	Options  []string

	// Rescales says the answer changes every amount on the list — how many
	// people, how many days. Only such a question is worth asking before the
	// list: anything else is asked next to a finished one, because a question
	// instead of a list is how "что взять с собой?" became the whole answer to
	// a request for a packing list.
	Rescales bool
}

type Plan struct {
	// Goal is the task in the buyer's own terms — "Плов на 6". It is what the
	// completeness check is measured against.
	Goal string

	// Note is what the assistant says next to the list, in its own words: what
	// it assumed, what it just changed, what is worth a second look.
	//
	// It exists because the alternative was one fixed sentence repeated over
	// every turn. A buyer who writes "а что насчёт цитрамона?" and gets back
	// the same paragraph they got last time has no way to tell whether they
	// were heard — the list changed, but nothing said so, and the assistant
	// reads as a form rather than a conversation.
	Note string

	// Budget is what the buyer said they would spend on the whole list, in
	// сомони. Zero means they never said.
	//
	// It is here for the reason SearchItem.Fragrance is: the checklist has
	// asked for a budget since the day it was written, and the answer had
	// nowhere to go. «Подарок девушке за 100 сомони» was answered with three
	// products totalling 121 — every question closed, the sum politely
	// collected, and the one field it should have decided never existed. A
	// number asked for and thrown away is worse than a question not asked: the
	// buyer has been told it matters.
	//
	// A property of the list rather than of a position, because that is how it
	// is said and how it is checked. Nobody budgets a hundred сомони per line.
	Budget float64

	Source     dto.Source
	Items      []dto.SearchItem
	Refinement *Refinement
	Origin     Origin
}

type Planner interface {
	Plan(ctx context.Context, messages []dto.Message, source dto.Source) (*Plan, error)
}

func lastUserMessage(messages []dto.Message) string {
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role == dto.RoleUser {
			return messages[i].Content
		}
	}
	return ""
}

// userSaid is everything the buyer has told us in this conversation, joined.
//
// It answers one question and only one: has this already been said? The last
// message alone cannot answer it. Asked "на сколько человек?", answered "на
// 6", and then asked to add garlic, the model offers the head count again —
// and the reply being checked is now "добавь чеснок", which of course says
// nothing about people. Two turns of memory is the difference between a
// question already answered and a question worth one of the five.
func userSaid(messages []dto.Message) string {
	parts := make([]string, 0, len(messages))
	for _, m := range messages {
		if m.Role == dto.RoleUser {
			parts = append(parts, m.Content)
		}
	}
	return strings.Join(parts, "\n")
}
