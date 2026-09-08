package service

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"beauty-ai/internal/config"
	"beauty-ai/internal/db"
	"beauty-ai/internal/db/sqlc"
	"beauty-ai/internal/dto"
	"beauty-ai/internal/planner"
	"beauty-ai/internal/source"

	"go.uber.org/zap"
)

// Answering a question must not withdraw the list the question was about.
//
// The defect in one line: replyInWords set the stage to "clarifying" whenever
// the assistant said anything at all. So a proposal on screen, one «а кто
// производитель?», one answer — and «Да, собирай» came back «этот список уже не
// ждёт подтверждения», because ApprovePlan requires "proposed" and the answer
// had quietly spent it. The buyer's only mistake was asking.

func TestStageAfterWords(t *testing.T) {
	cases := []struct {
		name  string
		stage sqlc.SessionStage
		want  sqlc.SessionStage
	}{
		{
			// The defect itself. A list is on screen with a button under it;
			// answering a question about it leaves both exactly where they
			// were.
			name:  "a proposal survives being asked about",
			stage: sqlc.SessionStageProposed,
			want:  sqlc.SessionStageProposed,
		},
		{
			// The same thing one step later: a basket the buyer is editing is
			// not un-assembled by asking what is in it.
			name:  "a basket survives being asked about",
			stage: sqlc.SessionStageCart,
			want:  sqlc.SessionStageCart,
		},
		{
			// Nothing on screen: this is what "clarifying" was always for, and
			// SkipQuestions reads it to find the plan being held back.
			name:  "an empty chat is left mid-clarification",
			stage: sqlc.SessionStageClarifying,
			want:  sqlc.SessionStageClarifying,
		},
		{
			name:  "a fresh chat is left mid-clarification",
			stage: "",
			want:  sqlc.SessionStageClarifying,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := stageAfterWords(c.stage); got != c.want {
				t.Errorf("stageAfterWords(%q) = %q, want %q", c.stage, got, c.want)
			}
		})
	}
}

// dbURL is where a service-level test finds a database, and its absence is why
// one skips.
//
// Deliberately its own variable rather than the application's configuration:
// this writes rows, and a test that picked up whatever DSN happened to be in
// the environment would eventually write them into somebody's live shop.
const dbURLEnv = "BEAUTY_TEST_DB"

// TestApprovalSurvivesAConsultation is the defect end to end, at the level the
// stages actually live: propose, answer a question in words, approve.
//
// The unit test above pins the decision; this pins the thing the buyer sees,
// because the decision is only half of it — the stage also has to be written
// (or, now, not written) to the row that ApprovePlan reads back.
func TestApprovalSurvivesAConsultation(t *testing.T) {
	dsn := os.Getenv(dbURLEnv)
	if dsn == "" {
		t.Skipf("set %s to a postgres URL to run the service-level stage test", dbURLEnv)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	pool, err := db.NewPool(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	// Registered rather than deferred, and registered first: cleanups run last
	// in, first out, so the fixture below is deleted while the pool is still
	// open. A `defer pool.Close()` here runs before any cleanup at all, and the
	// delete then fails silently against a closed pool.
	t.Cleanup(pool.Close)

	// Everything the three calls under test touch, and nothing else. No model
	// client: the consultation's answer is an input here, not the subject —
	// what is under test is what happens to the session around it.
	svc := &Service{
		cfg: &config.Config{Search: config.Search{
			DefaultLimit: 20, MaxLimit: 50, MaxTerms: 20,
		}},
		store:    db.NewStore(pool),
		validate: newValidator(),
		sources:  source.NewRegistry(),
		log:      zap.NewNop(),
	}
	if err := svc.loadSources(ctx); err != nil {
		t.Fatalf("load sources: %v", err)
	}

	shops := svc.sources.Live()
	if len(shops) == 0 {
		t.Skip("no live shop in this database — nothing to price a list in")
	}

	user, err := svc.store.CreateUser(ctx, sqlc.CreateUserParams{
		Phone:        fmt.Sprintf("99290%d", time.Now().UnixNano()%100000000),
		PasswordHash: "x",
		Name:         "stage test",
	})
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	t.Cleanup(func() {
		// Sessions, messages and carts hang off the user by ON DELETE CASCADE,
		// so one delete takes the whole fixture with it.
		if _, err := pool.Exec(context.Background(),
			`DELETE FROM users WHERE id = $1`, user.ID); err != nil {
			t.Logf("cleanup: %v", err)
		}
	})

	session, err := svc.store.CreateSession(ctx, sqlc.CreateSessionParams{
		UserID: user.ID,
		Title:  "уход за губами",
	})
	if err != nil {
		t.Fatalf("create session: %v", err)
	}

	plan := &planner.Plan{
		Goal:   "Уход за губами",
		Source: dto.Source(shops[0].Code),
		Origin: planner.OriginModel,
		Items:  []dto.SearchItem{{Query: "бальзам для губ", Qty: 1, Unit: "шт"}},
	}

	proposed, err := svc.propose(ctx, session.ID, plan, assistantProposedReply)
	if err != nil {
		t.Fatalf("propose: %v", err)
	}
	if proposed.Stage != dto.StageProposed {
		t.Fatalf("proposed stage = %q, want %q", proposed.Stage, dto.StageProposed)
	}

	// The turn in between: «а кто производитель?», answered in words. The
	// stage comes out of the row rather than being asserted, because that is
	// how SendMessage supplies it.
	before, err := svc.ownedSession(ctx, user.ID, session.ID)
	if err != nil {
		t.Fatalf("read session: %v", err)
	}

	answered, err := svc.replyInWords(ctx, session.ID,
		Consultation{Text: "Этот бальзам делает Loya, 12 сомони."}, before.Stage,
		planner.OriginModel, plan.Source)
	if err != nil {
		t.Fatalf("reply in words: %v", err)
	}
	if answered.Stage != dto.StageProposed {
		t.Errorf("stage after a spoken answer = %q, want %q — "+
			"the client hides the approve button on anything else",
			answered.Stage, dto.StageProposed)
	}

	after, err := svc.ownedSession(ctx, user.ID, session.ID)
	if err != nil {
		t.Fatalf("re-read session: %v", err)
	}
	if after.Stage != sqlc.SessionStageProposed {
		t.Fatalf("stored stage after a spoken answer = %q, want %q",
			after.Stage, sqlc.SessionStageProposed)
	}

	// And the press of the button, which is the whole point.
	approved, err := svc.ApprovePlan(ctx, user.ID, session.ID,
		dto.ApproveRequest{MessageID: proposed.MessageID})
	if err != nil {
		t.Fatalf("approve after a consultation: %v", err)
	}
	if approved.Cart == nil {
		t.Fatal("approval produced no basket")
	}
}
