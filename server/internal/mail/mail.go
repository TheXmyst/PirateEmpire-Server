// Package mail : la messagerie en jeu (bouton « Messages » de la barre du bas).
//
// Trois onglets côté joueur, donc trois catégories :
//   - combat  : un rapport par combat (PvE, raid, interception), en attaque
//     comme en défense, avec le rapport complet pour la fenêtre
//     « Résultat du combat » ;
//   - prive   : les messages entre joueurs ;
//   - annonce : les messages du jeu (bienvenue, fin de protection) et ceux
//     des admins.
//
// Les messages sont gardés 30 jours, et au plus MaxPerPlayer par joueur : les
// plus vieux partent tout seuls à chaque nouvel envoi.
package mail

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/api/dto"
	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/push"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	CatCombat  = "combat"
	CatPrive   = "prive"
	CatAnnonce = "annonce"

	// Retention : un message plus vieux est supprimé.
	Retention = 30 * 24 * time.Hour
	// MaxPerPlayer : au-delà, les plus vieux messages du joueur sont supprimés.
	MaxPerPlayer = 300
	// MaxBodyRunes : longueur maximale d'un message écrit par un joueur.
	MaxBodyRunes = 500
	// MaxSubjectRunes : longueur maximale d'un objet.
	MaxSubjectRunes = 60
)

// ValidCategory : la catégorie existe-t-elle ?
func ValidCategory(c string) bool {
	return c == CatCombat || c == CatPrive || c == CatAnnonce
}

// Send enregistre un message pour m.PlayerID, puis fait le ménage dans sa boîte.
func Send(db *gorm.DB, m *domain.Mail) error {
	if m.ID == uuid.Nil {
		m.ID = uuid.New()
	}
	if m.CreatedAt.IsZero() {
		m.CreatedAt = time.Now().UTC()
	}
	if err := db.Create(m).Error; err != nil {
		return err
	}
	prune(db, m.PlayerID)
	push.FromMail(m) // notification sur le téléphone (si le joueur n'est pas en jeu)
	return nil
}

// prune : supprime les messages trop vieux, puis ceux au-delà de MaxPerPlayer.
func prune(db *gorm.DB, playerID uuid.UUID) {
	db.Where("player_id = ? AND created_at < ?", playerID, time.Now().UTC().Add(-Retention)).Delete(&domain.Mail{})
	var keep []domain.Mail
	db.Select("id", "created_at").Where("player_id = ?", playerID).
		Order("created_at desc").Offset(MaxPerPlayer - 1).Limit(1).Find(&keep)
	if len(keep) == 1 {
		db.Where("player_id = ? AND created_at < ?", playerID, keep[0].CreatedAt).Delete(&domain.Mail{})
	}
}

// ---------------------------------------------------------------------------
// Rapports de combat

// resourceFR : noms des ressources dans les messages.
var resourceFR = map[string]string{
	"wood": "bois", "stone": "pierre", "gold": "or", "rum": "rhum", "captain_ticket": "ticket",
}

// LootText : « 120 bois, 45 or » (ordre stable).
func LootText(loot map[string]float64) string {
	keys := make([]string, 0, len(loot))
	for k, v := range loot {
		if v >= 1 {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		name := resourceFR[k]
		if name == "" {
			name = k
		}
		parts = append(parts, fmt.Sprintf("%.0f %s", loot[k], name))
	}
	return strings.Join(parts, ", ")
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// CombatSubjectBody : l'objet et le résumé d'un rapport (vu de notre côté).
func CombatSubjectBody(rep *dto.FleetCombatReportDTO) (subject, body string) {
	enemy := rep.Enemy
	if enemy == "" {
		enemy = "l'ennemi"
	}
	winner := ""
	lostA, lostB := 0, 0
	if rep.Result != nil {
		winner = rep.Result.Winner
		lostA, lostB = len(rep.Result.ShipsDestroyedA), len(rep.Result.ShipsDestroyedB)
	}
	var lines []string

	if rep.Side == "defense" {
		switch winner {
		case "fleet_a":
			subject = "Défense réussie contre " + enemy
			lines = append(lines, enemy+" a attaqué ton île et a été repoussé.")
			if lostB > 0 {
				lines = append(lines, plural(lostB, "navire ennemi coulé", "navires ennemis coulés")+".")
			}
		case "fleet_b":
			subject = "Ton île a été pillée par " + enemy
			if loot := LootText(rep.Loot); loot != "" {
				lines = append(lines, "Ressources volées : "+loot+".")
			} else {
				lines = append(lines, "Ta réserve protégée a tout gardé : rien n'a été volé.")
			}
			lines = append(lines, "Un bouclier de paix de 4 h protège maintenant ton île.")
		default:
			subject = "Attaque de " + enemy + " : match nul"
			lines = append(lines, "Personne ne l'a emporté, rien n'a été volé.")
		}
		lines = append(lines, "Aucun de tes navires n'a coulé.")
		if d := duelLine(rep); d != "" {
			lines = append(lines, d)
		}
		return subject, strings.Join(lines, " ")
	}

	switch winner {
	case "fleet_a":
		subject = "Victoire contre " + enemy
		if loot := LootText(rep.Loot); loot != "" {
			lines = append(lines, "Butin : "+loot+".")
		}
		if rep.LootLeft >= 1 {
			lines = append(lines, fmt.Sprintf("Cale pleine : %.0f laissés sur l'épave.", rep.LootLeft))
		}
		if lostA > 0 {
			lines = append(lines, plural(lostA, "navire perdu", "navires perdus")+".")
		} else {
			lines = append(lines, "Aucune perte.")
		}
	case "fleet_b":
		subject = "Défaite contre " + enemy
		if lostA > 0 {
			lines = append(lines, plural(lostA, "navire coulé", "navires coulés")+".")
		} else {
			lines = append(lines, "Ta flotte a pu s'échapper, aucun navire coulé.")
		}
	default:
		subject = "Combat nul contre " + enemy
		lines = append(lines, "Personne ne l'emporte.")
	}
	if rep.MilitiaLost > 0 {
		lines = append(lines, plural(rep.MilitiaLost, "matelot perdu", "matelots perdus")+".")
	}
	if rep.CaptainInjuredUntil != nil {
		name := rep.CaptainName
		if name == "" {
			name = "Ton capitaine"
		}
		lines = append(lines, name+" est blessé (Infirmerie).")
	}
	if d := duelLine(rep); d != "" {
		lines = append(lines, d)
	}
	return subject, strings.Join(lines, " ")
}

// duelLine : une phrase sur le duel des capitaines (vu de notre côté).
func duelLine(rep *dto.FleetCombatReportDTO) string {
	if rep.Result == nil || rep.Result.Duel == nil {
		return ""
	}
	d := rep.Result.Duel
	switch {
	case d.DamageBonusA > 0:
		return fmt.Sprintf("Duel des capitaines gagné (%.0f %%) : +%.0f %% de dégâts pour ta flotte.", d.Score*100, d.DamageBonusA*100)
	case d.DamageBonusB > 0:
		return fmt.Sprintf("Duel des capitaines perdu (%.0f %%) : +%.0f %% de dégâts pour l'ennemi.", d.Score*100, d.DamageBonusB*100)
	}
	return ""
}

// CombatReport range un rapport de combat dans la boîte du joueur.
func CombatReport(db *gorm.DB, playerID uuid.UUID, rep *dto.FleetCombatReportDTO) error {
	if playerID == uuid.Nil || rep == nil {
		return nil
	}
	data, err := json.Marshal(rep)
	if err != nil {
		return err
	}
	kind := rep.Kind
	if rep.Kind == "pvp" {
		kind = "pvp_attack"
		if rep.Side == "defense" {
			kind = "pvp_defense"
		}
	}
	subject, body := CombatSubjectBody(rep)
	return Send(db, &domain.Mail{
		PlayerID:  playerID,
		Category:  CatCombat,
		Kind:      kind,
		FromName:  rep.Enemy,
		Subject:   subject,
		Body:      body,
		Report:    data,
		CreatedAt: rep.At,
	})
}

// ---------------------------------------------------------------------------
// Annonces du jeu

// System envoie une annonce du jeu (expéditeur « SeaDogs »).
func System(db *gorm.DB, playerID uuid.UUID, kind, subject, body string) error {
	return Send(db, &domain.Mail{
		PlayerID: playerID,
		Category: CatAnnonce,
		Kind:     kind,
		FromName: "SeaDogs",
		Subject:  subject,
		Body:     body,
	})
}

// Welcome : le premier message d'un nouveau joueur.
func Welcome(db *gorm.DB, playerID uuid.UUID, username string) error {
	return System(db, playerID, "welcome", "Bienvenue à bord, capitaine "+username+" !",
		"Ici arrivent tes rapports de combat, les messages des autres joueurs et les annonces du jeu. "+
			"Pendant 72 h (ou jusqu'à l'Hôtel de Ville niveau 8), ton île est protégée des autres joueurs : "+
			"profites-en pour construire. Bon vent !")
}

// HasKind : le joueur a-t-il déjà reçu un message de ce type ?
func HasKind(db *gorm.DB, playerID uuid.UUID, kind string) bool {
	var n int64
	db.Model(&domain.Mail{}).Where("player_id = ? AND kind = ?", playerID, kind).Count(&n)
	return n > 0
}
