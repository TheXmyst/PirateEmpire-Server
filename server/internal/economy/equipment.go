package economy

// =============================================================================
//  ÉQUIPEMENT DES CAPITAINES  (equipment.go)
// =============================================================================
//
// Une pièce d'équipement est un objet du Sac (configs/items.json, catégorie
// "equipment"). Équipée, elle quitte le Sac et va dans un des 5 emplacements
// du capitaine (colonne captains.equipment : emplacement -> id de l'objet).
//
// Chaque pièce donne :
//   - des stats de capitaine (PV, Attaque, Défense, Vitesse, Critique), qui
//     serviront au duel des capitaines pendant les combats (voir captain_stats.go) ;
//   - un petit bonus de flotte, ajouté aux effets du capitaine
//     (rawCaptainEffects). Un capitaine second n'en donne donc que 50 %,
//     comme pour son talent.
// =============================================================================

import (
	"fmt"
	"math"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
)

// ItemCategoryEquipment : pièce d'équipement de capitaine.
const ItemCategoryEquipment = "equipment"

// Emplacements d'équipement, dans l'ordre d'affichage.
const (
	SlotWeapon   = "weapon"   // Arme
	SlotArms     = "arms"     // Brassard (protection de bras)
	SlotLegs     = "legs"     // Jambières (protection de jambes)
	SlotNecklace = "necklace" // Collier
	SlotEarrings = "earrings" // Boucles d'oreilles
)

// EquipmentSlots : les 5 emplacements, dans l'ordre d'affichage.
var EquipmentSlots = []string{SlotWeapon, SlotArms, SlotLegs, SlotNecklace, SlotEarrings}

// EquipmentSlotNames : nom français de chaque emplacement.
var EquipmentSlotNames = map[string]string{
	SlotWeapon:   "Arme",
	SlotArms:     "Brassard",
	SlotLegs:     "Jambières",
	SlotNecklace: "Collier",
	SlotEarrings: "Boucles d'oreilles",
}

// IsEquipmentSlot : l'emplacement existe.
func IsEquipmentSlot(s string) bool {
	_, ok := EquipmentSlotNames[s]
	return ok
}

// StatBlock : stats de capitaine (duel). Crit en points de pourcentage.
type StatBlock struct {
	HP   int     `json:"hp,omitempty"`
	Atk  int     `json:"atk,omitempty"`
	Def  int     `json:"def,omitempty"`
	Spd  int     `json:"spd,omitempty"`
	Crit float64 `json:"crit,omitempty"`
}

// Add : somme de deux blocs.
func (s StatBlock) Add(o StatBlock) StatBlock {
	return StatBlock{s.HP + o.HP, s.Atk + o.Atk, s.Def + o.Def, s.Spd + o.Spd, s.Crit + o.Crit}
}

// EquipmentFleetBonus : bonus de flotte d'une pièce (fractions, 0.02 = 2 %).
type EquipmentFleetBonus struct {
	DamagePct      float64 `json:"damage_pct,omitempty"`       // dégâts de la flotte
	DamageTakenPct float64 `json:"damage_taken_pct,omitempty"` // dégâts subis en moins
	SpeedPct       float64 `json:"speed_pct,omitempty"`        // vitesse
	HPPct          float64 `json:"hp_pct,omitempty"`           // PV des navires
	LootPct        float64 `json:"loot_pct,omitempty"`         // butin
	HarvestPct     float64 `json:"harvest_pct,omitempty"`      // récolte
}

// EquipmentDef : partie « équipement » d'un objet du catalogue.
type EquipmentDef struct {
	Slot   string              `json:"slot"`
	Rarity string              `json:"rarity"` // common, uncommon, rare, epic, legendary
	Stats  StatBlock           `json:"stats"`
	Fleet  EquipmentFleetBonus `json:"fleet"`
}

func validateEquipment(id string, e *EquipmentDef) error {
	if e == nil {
		return fmt.Errorf("item %q: equipment without slot", id)
	}
	if !IsEquipmentSlot(e.Slot) {
		return fmt.Errorf("item %q: unknown equipment slot %q", id, e.Slot)
	}
	if EquipmentRarityRank(e.Rarity) < 0 {
		return fmt.Errorf("item %q: unknown equipment rarity %q", id, e.Rarity)
	}
	return nil
}

// Raretés d'équipement (07/12/2026), de la plus faible à la plus forte :
// gris, vert, bleu, violet, or. Ce ne sont pas les raretés des capitaines
// (pas de peu commun ni d'épique chez eux, pas d'UL en équipement).
const (
	EquipCommon    = "common"
	EquipUncommon  = "uncommon"
	EquipRare      = "rare"
	EquipEpic      = "epic"
	EquipLegendary = "legendary"
)

// EquipmentRarities : ordre des raretés d'équipement.
var EquipmentRarities = []string{EquipCommon, EquipUncommon, EquipRare, EquipEpic, EquipLegendary}

// EquipmentRarityRank : rang de la rareté (0 = commun), -1 si inconnue.
func EquipmentRarityRank(r string) int {
	for i, x := range EquipmentRarities {
		if x == r {
			return i
		}
	}
	return -1
}

// NextEquipmentRarity : la rareté au-dessus ("" pour légendaire ou inconnue).
func NextEquipmentRarity(r string) string {
	i := EquipmentRarityRank(r)
	if i < 0 || i+1 >= len(EquipmentRarities) {
		return ""
	}
	return EquipmentRarities[i+1]
}

// EquipmentOf : définition de la pièce id (false si ce n'est pas un équipement).
func EquipmentOf(id string) (ItemDef, bool) {
	d, ok := GetItemDef(id)
	if !ok || d.Category != ItemCategoryEquipment || d.Equipment == nil {
		return ItemDef{}, false
	}
	return d, true
}

// EquipmentStats : total des stats des pièces portées par c.
func EquipmentStats(c *domain.Captain) StatBlock {
	var s StatBlock
	if c == nil {
		return s
	}
	for _, id := range c.Equipment {
		if d, ok := EquipmentOf(id); ok {
			s = s.Add(d.Equipment.Stats)
		}
	}
	return s
}

// addEquipmentEffects ajoute à e les bonus de flotte des pièces portées par c.
func addEquipmentEffects(e *CaptainEffects, c *domain.Captain) {
	if c == nil {
		return
	}
	for slot, id := range c.Equipment {
		d, ok := EquipmentOf(id)
		if !ok || d.Equipment.Slot != slot {
			continue
		}
		f := d.Equipment.Fleet
		e.FleetDamagePct += f.DamagePct
		e.DamageTakenReduction += f.DamageTakenPct
		e.SpeedPct += f.SpeedPct
		e.HPPct += f.HPPct
		e.LootPct += f.LootPct
		e.HarvestPct += f.HarvestPct
	}
}

func pctText(v float64) string {
	p := v * 100
	if math.Abs(p-math.Round(p)) < 1e-9 {
		return fmt.Sprintf("%d", int(math.Round(p)))
	}
	return fmt.Sprintf("%.1f", p)
}

// EquipmentLines : ce que donne la pièce, en français (une ligne par bonus).
func EquipmentLines(e *EquipmentDef) []string {
	if e == nil {
		return nil
	}
	var out []string
	s := e.Stats
	if s.Atk > 0 {
		out = append(out, fmt.Sprintf("Attaque +%d", s.Atk))
	}
	if s.Def > 0 {
		out = append(out, fmt.Sprintf("Défense +%d", s.Def))
	}
	if s.Spd > 0 {
		out = append(out, fmt.Sprintf("Vitesse +%d", s.Spd))
	}
	if s.HP > 0 {
		out = append(out, fmt.Sprintf("PV +%d", s.HP))
	}
	if s.Crit > 0 {
		out = append(out, fmt.Sprintf("Critique +%s %%", pctText(s.Crit/100)))
	}
	f := e.Fleet
	if f.DamagePct > 0 {
		out = append(out, fmt.Sprintf("Flotte : dégâts +%s %%", pctText(f.DamagePct)))
	}
	if f.DamageTakenPct > 0 {
		out = append(out, fmt.Sprintf("Flotte : dégâts subis −%s %%", pctText(f.DamageTakenPct)))
	}
	if f.SpeedPct > 0 {
		out = append(out, fmt.Sprintf("Flotte : vitesse +%s %%", pctText(f.SpeedPct)))
	}
	if f.HPPct > 0 {
		out = append(out, fmt.Sprintf("Flotte : PV des navires +%s %%", pctText(f.HPPct)))
	}
	switch {
	case f.LootPct > 0 && f.LootPct == f.HarvestPct:
		out = append(out, fmt.Sprintf("Flotte : butin et récolte +%s %%", pctText(f.LootPct)))
	default:
		if f.LootPct > 0 {
			out = append(out, fmt.Sprintf("Flotte : butin +%s %%", pctText(f.LootPct)))
		}
		if f.HarvestPct > 0 {
			out = append(out, fmt.Sprintf("Flotte : récolte +%s %%", pctText(f.HarvestPct)))
		}
	}
	return out
}

// EquippedSlots : emplacements remplis de c, dans l'ordre d'affichage.
func EquippedSlots(c *domain.Captain) []string {
	var out []string
	for _, s := range EquipmentSlots {
		if c != nil && c.Equipment[s] != "" {
			out = append(out, s)
		}
	}
	return out
}
