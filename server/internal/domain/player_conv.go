package domain

import (
	"encoding/json"

	"github.com/TheXmyst/Sea-Dogs/server/internal/api/dto"
)

// ToDTO converts a domain Player to a PlayerDTO
func (p *Player) ToDTO() *dto.PlayerDTO {
	if p == nil {
		return nil
	}

	// Ensure UnlockedTechs are populated; fallback to JSON if hook didn't hydrate.
	unlockedTechs := p.UnlockedTechs
	if len(unlockedTechs) == 0 && len(p.UnlockedTechsJSON) > 0 {
		var techs []string
		if err := json.Unmarshal(p.UnlockedTechsJSON, &techs); err == nil {
			unlockedTechs = techs
		}
	}
	if unlockedTechs == nil {
		unlockedTechs = []string{}
	}

	return &dto.PlayerDTO{
		ID:                           p.ID.String(),
		Username:                     p.Username,
		Email:                        p.Email,
		CreatedAt:                    p.CreatedAt,
		UpdatedAt:                    p.UpdatedAt,
		Role:                         p.Role,
		IsAdmin:                      p.IsAdmin,
		IsDev:                        p.IsDev,
		UnlockedTechs:                unlockedTechs,
		ResearchingTechID:            p.ResearchingTechID,
		ResearchFinishTime:           p.ResearchFinishTime,
		CurrentResearchTotalDuration: p.ResearchTotalDurationSeconds,
		PityLegendaryCount:           p.PityLegendaryCount,
		PityUltraCount:               p.PityUltraCount,
		PityRareCount:                p.PityRareCount,
		LastResetAt:                  p.LastResetAt,
		DailyShardExchangeCount:      p.DailyShardExchangeCount,
		DailyShardExchangeDay:        p.DailyShardExchangeDay,
		VipUntil:                     p.VipUntil,
		PassPremiumUntil:             p.PassPremiumUntil,
		UsernameChanged:              p.UsernameChanged,
		Avatar:                       p.ResolvedAvatar(),
		IslandRenamedAt:              p.IslandRenamedAt,
	}
}

// ResolvedAvatar : l'avatar affiché du joueur (template_id d'un capitaine).
// S'il n'en a pas choisi, c'est son premier capitaine obtenu ; vide s'il n'a
// aucun capitaine (le client dessine alors l'initiale du pseudo).
// p.Captains doit être chargé pour le repli.
func (p *Player) ResolvedAvatar() string {
	if p.Avatar != "" {
		return p.Avatar
	}
	best := -1
	for i := range p.Captains {
		c := &p.Captains[i]
		if c.TemplateID == "" {
			continue
		}
		if best < 0 || c.CreatedAt.Before(p.Captains[best].CreatedAt) {
			best = i
		}
	}
	if best < 0 {
		return ""
	}
	return p.Captains[best].TemplateID
}
