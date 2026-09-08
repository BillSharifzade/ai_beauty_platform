package hbshop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// BaseURL is where the shop's API lives.
const BaseURL = "https://hbshop.tj/api/"

// userAgent names this client honestly. The shop opened its data for the
// hackathon it is running; a scraper pretending to be a browser would be
// hiding from somebody who has already said yes.
const userAgent = "beauty-ai-catalogue/1.0 (Hayat Beauty hackathon; +https://hbshop.tj)"

// Client reads the public API.
//
// It retries and it waits, and both are tuned for a shop whose backend is one
// Django process behind nginx: a burst that would be nothing to a CDN is a
// denial of service to it. The item detail is the only endpoint fetched in
// volume — eleven thousand calls — and Workers × Delay is what keeps that to a
// rate the shop would not notice.
type Client struct {
	http  *http.Client
	base  *url.URL
	Delay time.Duration // pause after every request, per worker
}

func NewClient(delay time.Duration) (*Client, error) {
	base, err := url.Parse(BaseURL)
	if err != nil {
		return nil, err
	}
	return &Client{
		http:  &http.Client{Timeout: 45 * time.Second},
		base:  base,
		Delay: delay,
	}, nil
}

// get fetches one URL as bytes, retrying the failures that are worth retrying.
//
// A 429 or a 5xx is the shop asking for a moment, and the wait grows each time
// it asks. A 404 is an answer and is returned at once: an item deleted between
// the list and the detail is not a transient condition.
func (c *Client) get(ctx context.Context, u string) ([]byte, error) {
	var last error
	for attempt := 0; attempt < 5; attempt++ {
		if attempt > 0 {
			wait := time.Duration(1<<uint(attempt-1)) * time.Second
			select {
			case <-time.After(wait):
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", userAgent)
		req.Header.Set("Accept", "application/json")

		resp, err := c.http.Do(req)
		if err != nil {
			last = err
			continue
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		resp.Body.Close()
		if err != nil {
			last = err
			continue
		}

		if c.Delay > 0 {
			time.Sleep(c.Delay)
		}

		switch {
		case resp.StatusCode == http.StatusOK:
			return body, nil
		case resp.StatusCode == http.StatusNotFound:
			return nil, ErrNotFound
		case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500:
			last = fmt.Errorf("%s: HTTP %d", u, resp.StatusCode)
			continue
		default:
			return nil, fmt.Errorf("%s: HTTP %d", u, resp.StatusCode)
		}
	}
	return nil, fmt.Errorf("giving up: %w", last)
}

var ErrNotFound = errors.New("not found")

func (c *Client) url(path string, query url.Values) string {
	u := *c.base
	u.Path += path
	if query != nil {
		u.RawQuery = query.Encode()
	}
	return u.String()
}

// Shops is the list of physical stores.
func (c *Client) Shops(ctx context.Context) ([]Shop, error) {
	body, err := c.get(ctx, c.url("shops/", nil))
	if err != nil {
		return nil, err
	}
	var p page
	if err := json.Unmarshal(body, &p); err != nil {
		return nil, fmt.Errorf("shops: %w", err)
	}
	out := make([]Shop, 0, len(p.Results))
	for _, raw := range p.Results {
		var s Shop
		if err := json.Unmarshal(raw, &s); err != nil {
			return nil, fmt.Errorf("shop: %w", err)
		}
		out = append(out, s)
	}
	return out, nil
}

// Categories is the whole tree, as the shop nests it. Returned raw as well as
// parsed so the file on disk is exactly what the API said.
func (c *Client) Categories(ctx context.Context) ([]byte, []*Category, error) {
	body, err := c.get(ctx, c.url("categories", nil))
	if err != nil {
		return nil, nil, err
	}
	var out []*Category
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, nil, fmt.Errorf("categories: %w", err)
	}
	return body, out, nil
}

func (c *Client) Brands(ctx context.Context) ([]byte, []Brand, error) {
	body, err := c.get(ctx, c.url("brands", nil))
	if err != nil {
		return nil, nil, err
	}
	var out []Brand
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, nil, fmt.Errorf("brands: %w", err)
	}
	return body, out, nil
}

// pageSize is the largest page the list endpoint honours. It ignores
// page_size and reads limit, and a hundred is where it stops growing.
const pageSize = 100

// ItemIDs walks the list endpoint and returns every item id, with a count of
// what the shop said it had so a short walk can be noticed.
//
// Only ids are taken from the list. Its rows are a subset of the detail's, and
// reading the two shapes into one record is how a field ends up half-populated
// depending on which endpoint happened to write it.
func (c *Client) ItemIDs(ctx context.Context, progress func(have, total int)) ([]int64, error) {
	ids := make([]int64, 0, 12000)
	total := 0

	for pageNo := 1; ; pageNo++ {
		q := url.Values{}
		q.Set("limit", strconv.Itoa(pageSize))
		q.Set("page", strconv.Itoa(pageNo))
		q.Set("ordering", "id")

		body, err := c.get(ctx, c.url("items/", q))
		if err != nil {
			return ids, fmt.Errorf("items page %d: %w", pageNo, err)
		}

		var p page
		if err := json.Unmarshal(body, &p); err != nil {
			return ids, fmt.Errorf("items page %d: %w", pageNo, err)
		}
		total = p.Count

		for _, raw := range p.Results {
			var row struct {
				ID int64 `json:"id"`
			}
			if err := json.Unmarshal(raw, &row); err != nil {
				return ids, fmt.Errorf("items page %d: %w", pageNo, err)
			}
			ids = append(ids, row.ID)
		}

		if progress != nil {
			progress(len(ids), total)
		}
		if p.Next == nil || len(p.Results) == 0 {
			break
		}
	}
	return ids, nil
}

// Item fetches one detail record, raw. Raw rather than parsed, deliberately:
// the file this lands in is the archive, and an archive that has been through
// a struct has lost every field the struct did not know about.
func (c *Client) Item(ctx context.Context, id int64) ([]byte, error) {
	return c.get(ctx, c.url("items/"+strconv.FormatInt(id, 10)+"/", nil))
}
