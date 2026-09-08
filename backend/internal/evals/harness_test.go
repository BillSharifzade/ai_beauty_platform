// Package evals is the executable form of the matching contract.
//
// These are not unit tests. A unit test asks whether a function does what its
// author meant it to; an eval asks whether the buyer got the right answer.
// The difference matters here because every defect this harness covers was
// produced by code that worked exactly as written: the search cascade did
// return rows, the OR-join did build a valid tsquery, and the buyer was still
// shown washing powder for mustard powder.
//
// Tier 1 never calls a model. It posts a fixed plan to /search and reads the
// product names back, so it is deterministic, costs nothing and finishes in
// milliseconds — which is the only reason it will actually be run on every
// change. Tier 2 exercises the planner and the judge, is necessarily slow and
// priced, and lives behind its own build tag.
//
// Every case is derived from the catalogue in the database rather than
// written down; see catalogue_test.go for why, and for what "derived" means.
//
// Run:
//
//	docker compose --profile tools run --rm evals
package evals

import (
	"beauty-ai/internal/dto"
	"bytes"
	json "encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

const defaultAPI = "http://localhost:8520"

// startupWait covers the gap between the eval container starting and the api
// container answering. Compose orders them but does not wait for readiness on
// a `run`, and a harness that fails on a cold stack teaches people to ignore
// it.
const startupWait = 30 * time.Second

func apiBase() string {
	if base := strings.TrimSpace(os.Getenv("EVAL_API")); base != "" {
		return strings.TrimRight(base, "/")
	}
	return defaultAPI
}

// TestMain refuses to run rather than skipping when the stack is down.
//
// A skipped eval reports success, and an eval suite that quietly reports
// success when it checked nothing is worse than no suite at all: the whole
// point of Tier 1 is that a red screen is trustworthy.
func TestMain(m *testing.M) {
	if err := waitForAPI(); err != nil {
		fmt.Fprintf(os.Stderr, `
eval harness cannot reach the api at %s: %v

start the stack first:
    docker compose up -d
then run the evals in a container:
    docker compose --profile tools run --rm evals

`, apiBase(), err)
		os.Exit(1)
	}
	os.Exit(m.Run())
}

func waitForAPI() error {
	client := &http.Client{Timeout: 3 * time.Second}
	deadline := time.Now().Add(startupWait)

	var lastErr error
	for time.Now().Before(deadline) {
		resp, err := client.Get(apiBase() + "/health")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
			lastErr = fmt.Errorf("health returned %s", resp.Status)
		} else {
			lastErr = err
		}
		time.Sleep(time.Second)
	}
	return lastErr
}

// searchOne posts a single-item plan to the shop under test and returns the
// one group back.
//
// Every eval asks about one position at a time on purpose. /search runs the
// items concurrently and writes them into a slice by index, so a bug there
// would silently swap two groups — and a table-driven eval that trusted the
// order would report the wrong case as broken.
func searchOne(t *testing.T, item dto.SearchItem) dto.SearchGroup {
	t.Helper()
	return searchOneIn(t, evalSourceCode(t), item)
}

func searchOneIn(t *testing.T, source string, item dto.SearchItem) dto.SearchGroup {
	t.Helper()

	req := dto.SearchRequest{
		Source: dto.Source(source),
		Limit:  searchLimit,
		Items:  []dto.SearchItem{item},
	}

	body, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("encode request: %v", err)
	}

	resp, err := http.Post(
		apiBase()+"/search",
		"application/json",
		bytes.NewReader(body),
	)
	if err != nil {
		t.Fatalf("POST /search: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	payload, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /search returned %s: %s", resp.Status, payload)
	}

	var out dto.SearchResponse
	if err := json.Unmarshal(payload, &out); err != nil {
		t.Fatalf("decode response: %v\nbody: %s", err, payload)
	}
	if len(out.Results) != 1 {
		t.Fatalf("expected 1 result group, got %d", len(out.Results))
	}
	return out.Results[0]
}

// searchLimit is deliberately larger than the default of 5. A false positive
// that only appears at position 12 is still a false positive, and capping the
// eval at 5 would hide it.
const searchLimit = 20

func namesOf(group dto.SearchGroup) []string {
	names := make([]string, 0, len(group.Matches))
	for _, m := range group.Matches {
		names = append(names, m.Name)
	}
	return names
}
