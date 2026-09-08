package service

import (
	"context"
	json "encoding/json/v2"
	"strings"
	"time"
)

/*
 * The photograph, one turn later.
 *
 * A buyer photographs a bottle, reads the card, and asks the chat «а этот
 * товар у вас есть?». The card knows; the chat, until now, did not: the
 * reading lived in the browser and the consultant was matching «этот товар»
 * against eleven thousand names. So the recognition is kept, per person, for
 * a few hours, and the consultant's fact sheet carries it under its own key.
 */

// photoReading is what the vision handler wrote down: the items it read off
// the picture and which catalogue rows it decided were the same thing.
type photoReading struct {
	Items []photoItem `json:"items"`
	// Catalogue ids of the exact matches, and of the analogues offered.
	ExactIDs    []int64 `json:"exact_ids"`
	AnalogueIDs []int64 `json:"analogue_ids"`
	// The card's own verdict, as shown to the buyer.
	Notice string `json:"notice,omitempty"`
}

type photoItem struct {
	RawLabel    string   `json:"raw_label,omitempty"`
	Brand       string   `json:"brand,omitempty"`
	ProductType string   `json:"product_type,omitempty"`
	VolumeML    float64  `json:"volume_ml,omitzero"`
	Actives     []string `json:"actives,omitempty"`
	Shade       string   `json:"shade,omitempty"`
	SPF         int      `json:"spf,omitzero"`
}

// consultPhoto is the reading as the model sees it.
type consultPhoto struct {
	// When it was taken, in words a reply can use («только что», «час назад»).
	When  string      `json:"when"`
	Items []photoItem `json:"items"`
	// Whether the very product on the picture is on our shelf. The rows
	// themselves are in on_our_shelf, flagged same_as_photo.
	OnShelf bool   `json:"same_product_on_our_shelf"`
	Notice  string `json:"card_said,omitempty"`
}

// photoTTL is how long a picture stays part of the conversation.
const photoTTL = 3 * time.Hour

// recentPhoto is the newest reading for the person behind a session, if it is
// young enough to still be what «этот товар» means.
//
// Matched by session first, then by person: the picture is often sent before
// the first message creates the session, so it is stored without one.
func (s *Service) recentPhoto(ctx context.Context, sessionID int64) (*photoReading, time.Time) {
	if sessionID == 0 {
		return nil, time.Time{}
	}
	var (
		raw  []byte
		when time.Time
	)
	err := s.store.Pool().QueryRow(ctx, `
		SELECT r.reading, r.created_at
		  FROM photo_readings r
		 WHERE (r.session_id = $1
		        OR (r.session_id IS NULL
		            AND r.user_id = (SELECT user_id FROM chat_sessions WHERE id = $1)))
		   AND r.created_at > now() - $2::interval
		 ORDER BY r.created_at DESC
		 LIMIT 1`, sessionID, photoTTL).Scan(&raw, &when)
	if err != nil {
		return nil, time.Time{}
	}
	var pr photoReading
	if err := json.Unmarshal(raw, &pr); err != nil || len(pr.Items) == 0 {
		return nil, time.Time{}
	}
	return &pr, when
}

// refersToPhoto reports whether a message is about the picture rather than a
// new request: «а этот товар у вас есть», «что на фото», «вместо него».
func refersToPhoto(text string) bool {
	t := strings.ToLower(text)
	for _, w := range []string{
		"фото", "снимк", "этот товар", "это средство", "этого средства", "этот продукт",
		"такой товар", "такое средство", "такого средства", "такой же", "такое же",
		"вместо него", "вместо неё", "вместо этого", "оно есть", "он есть", "она есть",
		"его нет", "её нет", "то, что я показал", "что я прислал", "на картинке",
	} {
		if strings.Contains(t, w) {
			return true
		}
	}
	return false
}

func photoWhen(at time.Time) string {
	d := time.Since(at)
	switch {
	case d < 5*time.Minute:
		return "только что"
	case d < time.Hour:
		return "несколько минут назад"
	default:
		return "в этом же разговоре, около часа назад или раньше"
	}
}
