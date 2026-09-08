package planner

import (
	"beauty-ai/internal/dto"
	"beauty-ai/internal/llm"
	"beauty-ai/internal/source"
	"context"
	"strconv"
	"strings"
	"testing"

	"go.uber.org/zap"
)

// The case this file exists for.
//
// A buyer with a finished list wrote «добавь пожалуйста туда шампунь» and got a
// second list containing one shampoo, while the first stayed exactly as it was
// and the assistant reported that it had added to it. The model had never been
// shown the list: the planner receives the words of each turn and nothing else,
// so «туда» pointed at something it could not see.
//
// The list now travels alongside the conversation as service context. These are
// the checks that it arrives, that it is not mistaken for something the buyer
// said, and — the part that would fail silently — that it is still there once
// the chat is long enough for the tail truncation to bite.

type stubVocabulary struct{}

func (stubVocabulary) KnownTerms(context.Context, int16, []string) ([]string, error) {
	return nil, nil
}

func (stubVocabulary) KnownAliases(context.Context, []string) ([]string, error) {
	return nil, nil
}

func (stubVocabulary) ProductTypes(context.Context) ([]string, error) {
	return []string{"крем для лица", "сыворотка", "шампунь"}, nil
}

func (stubVocabulary) TypePrices(context.Context) ([]dto.TypePrice, error) {
	return []dto.TypePrice{
		{Type: "крем для лица", Low: 48, Median: 116, High: 391},
		{Type: "сыворотка", Low: 52, Median: 141, High: 484},
		{Type: "шампунь", Low: 35, Median: 74, High: 263},
	}, nil
}

func testPlanner() *OpenAI {
	return &OpenAI{vocab: stubVocabulary{}, log: zap.NewNop()}
}

var testShops = []source.Source{{Code: "loya", Name: "Loya", Description: "косметика"}}

const testContext = "# СПИСОК, КОТОРЫЙ УЖЕ СОБРАН\n\n" +
	"Список «Подарок маме — уход за кожей до 3000 сомон»:\n  · крем для лица — 1 шт\n"

func TestSplitContextSeparatesServiceNotes(t *testing.T) {
	conversation, notes := splitContext([]dto.Message{
		{Role: dto.RoleUser, Content: "подарок маме"},
		{Role: dto.RoleAssistant, Content: "вот что получилось"},
		{Role: dto.RoleContext, Content: testContext},
		{Role: dto.RoleContext, Content: "   "},
	})

	if len(conversation) != 2 {
		t.Fatalf("the conversation kept %d messages, want 2: %v", len(conversation), conversation)
	}
	for _, m := range conversation {
		if m.Role == dto.RoleContext {
			t.Error("service context was left in the conversation")
		}
	}

	// A blank note would reach the model as an empty system message, which
	// reads as an instruction that was cut off.
	if len(notes) != 1 || notes[0] != strings.TrimSpace(testContext) {
		t.Errorf("service notes came back as %v", notes)
	}
}

func TestBuildMessagesCarriesTheActiveList(t *testing.T) {
	built := testPlanner().buildMessages(context.Background(), []dto.Message{
		{Role: dto.RoleUser, Content: "подарок маме"},
		{Role: dto.RoleAssistant, Content: "вот что получилось"},
		{Role: dto.RoleUser, Content: "добавь пожалуйста туда шампунь"},
		{Role: dto.RoleContext, Content: testContext},
	}, testShops)

	last := built[len(built)-1]
	if last.Role != llm.RoleSystem {
		t.Errorf("the active list arrived as %q, not as system context", last.Role)
	}
	if !strings.Contains(last.Content, "Подарок маме — уход за кожей до 3000 сомон") {
		t.Errorf("the active list did not reach the model: %q", last.Content)
	}

	// The buyer's own words must not have been rewritten into anything else,
	// and the note must not have displaced one of them.
	if !containsMessage(built, llm.RoleUser, "добавь пожалуйста туда шампунь") {
		t.Error("the buyer's request is missing from what the model is sent")
	}
	for _, m := range built {
		if m.Role == llm.RoleUser && strings.Contains(m.Content, "УЖЕ СОБРАН") {
			t.Error("the active list was sent as if the buyer had typed it")
		}
	}
}

// The failure this one guards is invisible from the outside: everything works
// for a short chat and quietly stops working for a long one, which is exactly
// the chat where a buyer is amending a list built many turns ago.
func TestActiveListSurvivesTruncation(t *testing.T) {
	messages := make([]dto.Message, 0, contextMessages*3+1)
	for i := 0; i < contextMessages*3; i++ {
		messages = append(messages, dto.Message{
			Role:    dto.RoleUser,
			Content: "сообщение " + strconv.Itoa(i),
		})
	}
	messages = append(messages, dto.Message{Role: dto.RoleContext, Content: testContext})

	built := testPlanner().buildMessages(context.Background(), messages, testShops)

	// One system prompt, the last six turns, and the note.
	if len(built) != contextMessages+2 {
		t.Fatalf("built %d messages, want %d", len(built), contextMessages+2)
	}
	if !strings.Contains(built[len(built)-1].Content, "Подарок маме") {
		t.Fatal("the active list was truncated away with the older turns")
	}
	if !containsMessage(built, llm.RoleUser, "сообщение "+strconv.Itoa(contextMessages*3-1)) {
		t.Error("the newest turn was dropped to make room for the note")
	}
	if containsMessage(built, llm.RoleUser, "сообщение 0") {
		t.Error("the tail truncation stopped working")
	}
}

func TestBuildMessagesWithoutAnActiveList(t *testing.T) {
	built := testPlanner().buildMessages(context.Background(), []dto.Message{
		{Role: dto.RoleUser, Content: "нужен крем для лица"},
	}, testShops)

	if len(built) != 2 {
		t.Fatalf("built %d messages, want the prompt and the request: %v", len(built), built)
	}
	if built[1].Role != llm.RoleUser {
		t.Errorf("the request arrived as %q", built[1].Role)
	}
}

// The prompt is what turns the context into behaviour, and it is hashed into
// planFingerprint — so this also checks that editing it invalidates the cache.
func TestPromptCarriesTheAmendRules(t *testing.T) {
	for _, phrase := range []string{
		// The heading renderActiveList writes. The prompt points at it by
		// name, so the two have to agree.
		"СПИСОК, КОТОРЫЙ УЖЕ СОБРАН",
		// Repeat the name rather than inventing a better one.
		"ДОСЛОВНО повторяет имя списка",
		// The whole updated list, not the delta.
		"ВЕСЬ обновлённый список",
	} {
		if !strings.Contains(systemPrompt, phrase) {
			t.Errorf("the prompt no longer says %q", phrase)
		}
	}

	if fingerprintOf(systemPrompt) == fingerprintOf(systemPrompt+" ") {
		t.Error("fingerprintOf does not distinguish two different prompts")
	}
}

func containsMessage(messages []llm.Message, role llm.Role, content string) bool {
	for _, m := range messages {
		if m.Role == role && m.Content == content {
			return true
		}
	}
	return false
}
