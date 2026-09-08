package evals

import (
	"beauty-ai/internal/db/sqlc"
	"beauty-ai/internal/dto"
	"context"
	"strings"
	"testing"
)

// The structural layer, checked against whatever the worker — or the loader —
// has actually read.
//
// These evals are written so that an unread catalogue does not fail them, it
// skips them. That is not leniency — it is the property the layer was built to
// have. The domain gate is a filter that ignores products with no domain, so
// switching it on before the worker has been round has to change nothing, and
// an eval that could not tell "not read yet" from "read wrong" would report
// the wrong one every time a catalogue was rebuilt.

// enrichedEnough is the share of a shop that has to be read before a structural
// eval means anything. Below it the sample is too thin to distinguish a gap in
// the rules from a gap in the data.
const enrichedEnough = 0.5

func requireEnriched(t *testing.T, source int16) sqlc.EnrichmentCoverageRow {
	t.Helper()

	coverage, err := evalStore(t).EnrichmentCoverage(context.Background(), source)
	if err != nil {
		t.Fatalf("read enrichment coverage: %v", err)
	}
	if coverage.Live == 0 {
		t.Skip("shop is empty")
	}

	share := float64(coverage.Enriched) / float64(coverage.Live)
	if share < enrichedEnough {
		t.Skipf("only %d of %d products have been read (%.0f%%); "+
			"let the worker finish, or POST /admin/sources/%d/enrich",
			coverage.Enriched, coverage.Live, share*100, source)
	}
	return coverage
}

// TestStructureVocabulary checks the property the closed vocabulary exists for.
//
// The concept table it replaces held three names for a rug and four for rice,
// because nothing stopped a fresh tagging round from inventing a new word for a
// group that already had one. Here the model — or the shop — chooses from what
// exists, so the number of kinds must stay far below the number of products:
// if it does not, the constraint is not working and the vocabulary is
// fragmenting again.
func TestStructureVocabulary(t *testing.T) {
	coverage := requireEnriched(t, evalSource(t))

	if coverage.Types == 0 {
		t.Fatal("catalogue was read but produced no product types at all")
	}

	// One kind per twenty products is loose enough for a genuinely varied
	// catalogue and tight enough to catch a vocabulary splitting per product.
	perType := float64(coverage.Typed) / float64(coverage.Types)
	if perType < 20 {
		t.Errorf("%d kinds for %d typed products (%.1f per kind): "+
			"the vocabulary is fragmenting, which is what the closed list "+
			"was supposed to prevent",
			coverage.Types, coverage.Typed, perType)
	}

	rows, err := evalStore(t).ListProductTypes(context.Background())
	if err != nil {
		t.Fatalf("list product types: %v", err)
	}

	for _, row := range rows {
		if strings.TrimSpace(row.Name) == "" {
			t.Error("a product type has an empty name")
		}
		if dto.NormaliseDomain(row.Domain) == "" {
			t.Errorf("product type %q has an unrecognised domain %q", row.Name, row.Domain)
		}
		// A kind is a noun, not a description. Anything long enough to be a
		// phrase is a name that will never be chosen again.
		if len([]rune(row.Name)) > 40 {
			t.Errorf("product type %q reads as a phrase, not a kind", row.Name)
		}
	}
}

// TestStructureDomainBoundary is the case the whole layer was built for.
//
// Washing powder and mustard powder share their only noun. No comparison of the
// two strings separates them, because what separates them is not in either
// string. The domain read at ingest is.
//
// The subject is found rather than named: a word that appears in products of
// two different domains in this shop. A catalogue that lives in one domain has
// no boundary to test and says so.
func TestStructureDomainBoundary(t *testing.T) {
	requireEnriched(t, evalSource(t))
	ctx := context.Background()

	word, inside, outside, ok := sharedWordAcrossDomains(t)
	if !ok {
		t.Skip("every product in this shop shares one domain, so there is no boundary to cross")
	}
	t.Logf("«%s» appears in domain %q and in domain %q", word, inside, outside)

	found, err := evalStore(t).SearchProductsFTS(ctx, sqlc.SearchProductsFTSParams{
		Source:    evalSource(t),
		Terms:     []string{word},
		Domain:    inside,
		ExcludeRx: false,
		RowLimit:  1000,
	})
	if err != nil {
		t.Fatalf("search: %v", err)
	}

	domains := domainsOf(t)
	for _, row := range found {
		if d := domains[row.ExtID]; d != "" && d != inside {
			t.Errorf("a %s-domain search for «%s» returned %q, which is %s",
				inside, word, row.Name, d)
		}
	}

	// The counterpart: with no domain asked for, the same search must still
	// reach everything. An optional gate that filters when it was not asked to
	// is worse than no gate.
	all, err := evalStore(t).SearchProductsFTS(ctx, sqlc.SearchProductsFTSParams{
		Source:    evalSource(t),
		Terms:     []string{word},
		Domain:    "",
		ExcludeRx: false,
		RowLimit:  1000,
	})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(all) == 0 {
		t.Fatalf("an unfiltered search for «%s» found nothing at all", word)
	}
	reached := false
	for _, row := range all {
		if domains[row.ExtID] == outside {
			reached = true
			break
		}
	}
	if !reached {
		t.Errorf("an unfiltered search for «%s» reached no %s product, though the "+
			"shop stocks them: the gate filters when it was not asked to",
			word, outside)
	}
}

// sharedWordAcrossDomains finds a kind's head word that products of two
// domains both carry, in stock, in the shop under test.
func sharedWordAcrossDomains(t *testing.T) (word, inside, outside string, ok bool) {
	t.Helper()

	rows, err := evalStore(t).Pool().Query(context.Background(), `
		WITH heads AS (
		    SELECT split_part(product_type, ' ', 1) AS head, domain, count(*) AS n
		      FROM products
		     WHERE source = $1 AND deleted_at IS NULL AND stock > 0
		       AND COALESCE(product_type, '') <> '' AND COALESCE(domain, '') <> ''
		     GROUP BY 1, 2
		)
		SELECT a.head, a.domain, b.domain
		  FROM heads a JOIN heads b ON a.head = b.head AND a.domain < b.domain
		 WHERE length(a.head) >= 4
		 ORDER BY least(a.n, b.n) DESC
		 LIMIT 1`, evalSource(t))
	if err != nil {
		t.Fatalf("look for a word shared across domains: %v", err)
	}
	defer rows.Close()

	if !rows.Next() {
		return "", "", "", false
	}
	if err := rows.Scan(&word, &inside, &outside); err != nil {
		t.Fatalf("look for a word shared across domains: %v", err)
	}
	return word, inside, outside, true
}

// domainsOf is every in-stock product's domain in the shop, by ext_id.
func domainsOf(t *testing.T) map[string]string {
	t.Helper()

	rows, err := evalStore(t).Pool().Query(context.Background(), `
		SELECT ext_id, COALESCE(domain, '')
		  FROM products
		 WHERE source = $1 AND deleted_at IS NULL AND stock > 0`, evalSource(t))
	if err != nil {
		t.Fatalf("read domains: %v", err)
	}
	defer rows.Close()

	out := map[string]string{}
	for rows.Next() {
		var ext, d string
		if err := rows.Scan(&ext, &d); err != nil {
			t.Fatalf("read domains: %v", err)
		}
		out[ext] = d
	}
	return out
}

// TestStructureCanonicalIsNotTheName checks what actually gets embedded.
//
// A product name carries a brand and a pack size, and both are noise in a
// vector: «TOPFACE skin glow vegan collagen facial serum» is one word of signal
// and six of nothing, and the nothing pulls every serum towards every other
// Topface. The canonical form is the noun phrase a buyer would type, which is
// also the shape their request is embedded in.
//
// The brands are the shop's own, read off the shelf. The first version named
// six grocery brands that no cosmetics shop has ever stocked, and passed.
func TestStructureCanonicalIsNotTheName(t *testing.T) {
	requireEnriched(t, evalSource(t))

	rows, err := evalStore(t).SampleCanonical(context.Background(), sqlc.SampleCanonicalParams{
		SourceID: evalSource(t),
		RowLimit: 200,
	})
	if err != nil {
		t.Fatalf("sample canonical forms: %v", err)
	}
	if len(rows) == 0 {
		t.Skip("nothing has a canonical form yet")
	}

	brands := theShelf(t).brands
	if len(brands) > 40 {
		brands = brands[:40]
	}
	if len(brands) == 0 {
		t.Skip("this shop's products carry no brand, so a brand cannot leak")
	}

	leaked := 0
	for _, row := range rows {
		canonical := strings.ToLower(row.Canonical)
		for _, brand := range brands {
			b := strings.ToLower(brand)
			// Short brand names — «Ma:nyo», «7Days» — are matched whole so
			// that a three-letter brand does not fire inside an ordinary word.
			if len([]rune(b)) < 5 {
				if hasWord(canonical, b) {
					leaked++
					break
				}
				continue
			}
			if strings.Contains(canonical, b) {
				leaked++
				break
			}
		}
	}

	// A handful may legitimately carry a brand-like word — a product genuinely
	// named after one. A tenth of the catalogue means the stripping is broken.
	if share := float64(leaked) / float64(len(rows)); share > 0.1 {
		t.Errorf("%d of %d canonical forms (%.0f%%) still carry a shop brand; "+
			"brands are noise in a vector and were supposed to be dropped",
			leaked, len(rows), share*100)
	}
}

func hasWord(text, word string) bool {
	for _, w := range strings.Fields(text) {
		if strings.Trim(w, ",.;:()") == word {
			return true
		}
	}
	return false
}
