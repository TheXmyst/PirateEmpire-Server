package economy

// Capitaines PNJ (07/12/2026) : les cibles PvE et le boss ont un capitaine
// avec une rareté (commun, rare ou légendaire, jamais UL : choix de Kevin,
// le PvE ne doit pas être un mur) et quelques pièces d'équipement. Ils
// passent par le même duel que les joueurs.

import (
	"fmt"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/google/uuid"
)

// NpcCaptainTemplate : modèle commun à tous les capitaines PNJ.
const NpcCaptainTemplate = "npc_captain"

// ValidateNpcCaptain : rareté permise aux PNJ, pièces connues et une seule
// par emplacement. Les pièces ne sont vérifiées que si items.json est chargé.
func ValidateNpcCaptain(rarity domain.CaptainRarity, gear []string) error {
	switch rarity {
	case domain.RarityCommon, domain.RarityRare, domain.RarityLegendary:
	default:
		return fmt.Errorf("captain_rarity %q invalide (common, rare ou legendary)", rarity)
	}
	if len(ItemDefs()) == 0 {
		return nil
	}
	seen := map[string]bool{}
	for _, id := range gear {
		d, ok := EquipmentOf(id)
		if !ok {
			return fmt.Errorf("captain_gear : %q n'est pas une pièce d'équipement", id)
		}
		if seen[d.Equipment.Slot] {
			return fmt.Errorf("captain_gear : deux pièces pour l'emplacement %q", d.Equipment.Slot)
		}
		seen[d.Equipment.Slot] = true
	}
	return nil
}

// NewNpcCaptain : un capitaine PNJ prêt pour le combat et le duel.
func NewNpcCaptain(id uuid.UUID, name string, rarity domain.CaptainRarity, level int, gear []string) domain.Captain {
	c := domain.Captain{ID: id, Name: name, Level: level, Rarity: rarity, TemplateID: NpcCaptainTemplate}
	for _, item := range gear {
		if d, ok := EquipmentOf(item); ok {
			if c.Equipment == nil {
				c.Equipment = map[string]string{}
			}
			c.Equipment[d.Equipment.Slot] = item
		}
	}
	return c
}

// PveTierCaptain : capitaine PNJ d'un palier, niveau tiré dans sa fourchette.
func PveTierCaptain(tier int, name string, level int) domain.Captain {
	tc := GetPveTier(tier)
	return NewNpcCaptain(uuid.New(), name, tc.CaptainRarity, level, tc.CaptainGear)
}
