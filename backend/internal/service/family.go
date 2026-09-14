package service

import (
	"context"
	"fmt"
	"strings"

	"beauty-ai/internal/apperr"
	"beauty-ai/internal/profile"
)

// FamilyMember is a person the buyer buys for, as a card: enough for the
// chat to plan «для мужа» and for the lists to know whose jar is whose.
type FamilyMember struct {
	ID        int64    `json:"id"`
	Name      string   `json:"name"`
	Relation  string   `json:"relation"`
	AgeGroup  string   `json:"age_group"`
	SkinType  string   `json:"skin_type"`
	Concerns  []string `json:"concerns"`
	AvoidINCI []string `json:"avoid_inci"`
	Note      string   `json:"note"`
}

func (s *Service) Family(ctx context.Context, userID int64) ([]FamilyMember, error) {
	rows, err := s.store.Pool().Query(ctx, `
		SELECT id, name, relation, age_group, skin_type, concerns, avoid_inci, note
		  FROM family_members WHERE user_id = $1 ORDER BY id`, userID)
	if err != nil {
		return nil, apperr.Internal("failed to read family", err)
	}
	defer rows.Close()
	out := []FamilyMember{}
	for rows.Next() {
		var m FamilyMember
		if err := rows.Scan(&m.ID, &m.Name, &m.Relation, &m.AgeGroup, &m.SkinType, &m.Concerns, &m.AvoidINCI, &m.Note); err != nil {
			return nil, apperr.Internal("failed to read family", err)
		}
		out = append(out, m)
	}
	return out, nil
}

func (s *Service) SaveFamilyMember(ctx context.Context, userID int64, m FamilyMember) (*FamilyMember, error) {
	m.Name = strings.TrimSpace(m.Name)
	if m.Name == "" {
		return nil, apperr.BadRequest("нужно имя")
	}
	if len(m.Name) > 60 || len(m.Note) > 300 {
		return nil, apperr.BadRequest("слишком длинно")
	}
	if m.Concerns == nil {
		m.Concerns = []string{}
	}
	if m.AvoidINCI == nil {
		m.AvoidINCI = []string{}
	}
	var err error
	if m.ID == 0 {
		err = s.store.Pool().QueryRow(ctx, `
			INSERT INTO family_members (user_id, name, relation, age_group, skin_type, concerns, avoid_inci, note)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING id`,
			userID, m.Name, m.Relation, m.AgeGroup, m.SkinType, m.Concerns, m.AvoidINCI, m.Note).Scan(&m.ID)
	} else {
		var tag int64
		err = s.store.Pool().QueryRow(ctx, `
			UPDATE family_members SET name = $3, relation = $4, age_group = $5, skin_type = $6, concerns = $7, avoid_inci = $8, note = $9, updated_at = now()
			 WHERE id = $1 AND user_id = $2 RETURNING id`,
			m.ID, userID, m.Name, m.Relation, m.AgeGroup, m.SkinType, m.Concerns, m.AvoidINCI, m.Note).Scan(&tag)
	}
	if err != nil {
		return nil, apperr.Internal("failed to save family member", err)
	}
	return &m, nil
}

func (s *Service) DeleteFamilyMember(ctx context.Context, userID, id int64) error {
	if _, err := s.store.Pool().Exec(ctx, `DELETE FROM family_members WHERE id = $1 AND user_id = $2`, id, userID); err != nil {
		return apperr.Internal("failed to delete family member", err)
	}
	return nil
}

// familyLines are the cards as the prompt reads them.
func (s *Service) familyLines(ctx context.Context, userID int64) []string {
	list, err := s.Family(ctx, userID)
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(list))
	for _, m := range list {
		var bits []string
		if m.Relation != "" {
			bits = append(bits, m.Relation)
		}
		if m.AgeGroup != "" {
			bits = append(bits, m.AgeGroup)
		}
		if ru := profile.SkinTypeRU[m.SkinType]; ru != "" {
			bits = append(bits, "кожа "+ru)
		}
		if len(m.Concerns) > 0 {
			names := make([]string, 0, len(m.Concerns))
			for _, c := range m.Concerns {
				if ru := profile.ConcernRU[c]; ru != "" {
					names = append(names, ru)
				} else {
					names = append(names, c)
				}
			}
			bits = append(bits, "беспокоит: "+strings.Join(names, ", "))
		}
		if len(m.AvoidINCI) > 0 {
			bits = append(bits, "избегать: "+strings.Join(m.AvoidINCI, ", "))
		}
		if m.Note != "" {
			bits = append(bits, m.Note)
		}
		out = append(out, fmt.Sprintf("%s (%s)", m.Name, strings.Join(bits, "; ")))
	}
	return out
}
