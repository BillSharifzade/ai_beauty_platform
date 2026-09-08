package vision

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// The photo card said two contradictory things at once.
//
// Under each candidate, written from the fields: «то же назначение; состав на
// вашем фото не читается, так что по составу сравнить не могу». Above them,
// as the group notice: «именно этого средства у нас нет, но есть с тем же
// действующим составом». The same card claimed it could not read a composition
// and that ours matched it. Whichever half the customer believed, we had told
// them the other, and the half they were likelier to believe was the confident
// one.

// dbURLEnv is where this finds a catalogue, and its absence is why it skips.
// The matcher is SQL almost end to end — the notice is chosen from what the
// queries returned — so a test without a database would be testing a mock's
// opinion of the queries.
const dbURLEnv = "BEAUTY_TEST_DB"

func TestNoticeMatchesWhatWeActuallyKnow(t *testing.T) {
	dsn := os.Getenv(dbURLEnv)
	if dsn == "" {
		t.Skipf("set %s to a postgres URL to run the vision notice test", dbURLEnv)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer pool.Close()

	var sourceID int16
	if err := pool.QueryRow(ctx,
		`SELECT id FROM sources WHERE status = 'live' ORDER BY id LIMIT 1`).Scan(&sourceID); err != nil {
		t.Skipf("no live shop in this database: %v", err)
	}

	m := NewMatcher(pool, nil)

	// A photograph whose label was read but whose composition was not: a brand
	// we do not carry, a kind we do, and no active. This is the everyday case —
	// a bottle photographed at an angle, or one that simply prints its INCI in
	// six-point grey.
	unread := Item{
		RawLabel:    "Head & Shoulders Classic Clean",
		Brand:       "Head & Shoulders",
		ProductType: "шампунь",
		VolumeML:    400,
	}

	got, err := m.match(ctx, sourceID, unread)
	if err != nil {
		t.Fatalf("match: %v", err)
	}
	if len(got.Analogues) == 0 {
		t.Skip("this catalogue has no shampoo to offer — nothing to word a notice about")
	}

	if got.NoticeCode != NoticeSamePurpose {
		t.Errorf("notice code = %q, want %q", got.NoticeCode, NoticeSamePurpose)
	}
	if strings.Contains(got.Notice, "тем же действующим составом") {
		t.Errorf("notice claims a composition we never read: %q", got.Notice)
	}
	if !strings.Contains(got.Notice, "по назначению") {
		t.Errorf("notice does not say what the match was actually made on: %q", got.Notice)
	}

	// And the claim is still available when it is true. The same photograph
	// with a readable active on it, matched against products that carry it.
	var active string
	if err := pool.QueryRow(ctx, `
		SELECT el->>'ru'
		  FROM products p, jsonb_array_elements(p.actives) el
		 WHERE p.source = $1 AND p.deleted_at IS NULL
		   AND p.product_type = 'шампунь' AND p.is_decorative = false
		 LIMIT 1`, sourceID).Scan(&active); err != nil {
		t.Skipf("no shampoo with a declared active here: %v", err)
	}

	read := unread
	read.Actives = []ItemActive{{Name: active}}

	got, err = m.match(ctx, sourceID, read)
	if err != nil {
		t.Fatalf("match with an active: %v", err)
	}
	if len(got.Analogues) == 0 {
		t.Skipf("nothing shares %q — nothing to claim", active)
	}
	if got.NoticeCode != NoticeOnlyAnalogue {
		t.Errorf("a shared active gave notice code %q, want %q — the honest claim "+
			"must stay available when it is true", got.NoticeCode, NoticeOnlyAnalogue)
	}
}
