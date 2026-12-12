package push

// events.go : les textes des notifications, un par événement du jeu.

import (
	"fmt"
	"math"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/google/uuid"
)

// BuildingDone : fin de construction ou d'amélioration.
func BuildingDone(playerID uuid.UUID, name string, level int) {
	title := "🔨 Chantier terminé"
	body := fmt.Sprintf("%s : niveau %d atteint ! Lance le prochain chantier.", name, level)
	if level <= 1 {
		body = name + " : construction terminée ! Viens voir ton île."
	}
	Notify(Notification{PlayerID: playerID, Family: FamilyBuilds, Title: title, Body: body})
}

// ResearchDone : fin d'une recherche à l'Académie.
func ResearchDone(playerID uuid.UUID, techName string) {
	Notify(Notification{PlayerID: playerID, Family: FamilyBuilds,
		Title: "📜 Recherche terminée",
		Body:  techName + " : c'est fait ! L'Académie attend sa prochaine recherche."})
}

// ShipDone : un navire est sorti du chantier naval.
func ShipDone(playerID uuid.UUID, shipName string) {
	Notify(Notification{PlayerID: playerID, Family: FamilyBuilds,
		Title: "⚓ Navire prêt",
		Body:  "Ton navire " + shipName + " est sorti du chantier naval, prêt à prendre la mer."})
}

// FleetHome : une flotte est rentrée au port.
func FleetHome(playerID uuid.UUID, fleetName string) {
	if fleetName == "" {
		fleetName = "Ta flotte"
	}
	Notify(Notification{PlayerID: playerID, Family: FamilyFleets,
		Title: "🏝️ Retour au port",
		Body:  fleetName + " est rentrée sur ton île, cale déchargée. Prête à repartir !"})
}

// PvPIncoming : une flotte ennemie vient de partir vers l'île du joueur.
func PvPIncoming(defenderID uuid.UUID, attacker string, travel time.Duration) {
	mins := int(math.Ceil(travel.Minutes()))
	when := "dans moins d'une minute"
	if mins > 1 {
		when = fmt.Sprintf("dans environ %d min", mins)
	}
	Notify(Notification{PlayerID: defenderID, Family: FamilyPvP, TTL: travel + 10*time.Minute,
		Title: "⚔️ Flotte ennemie en approche !",
		Body:  attacker + " fait voile vers ton île et arrive " + when + ". Prépare tes défenses !"})
}

// FromMail : notification pour un message qui arrive dans la messagerie.
// Les messages qui n'en méritent pas (copie d'un message envoyé, rapports
// de ses propres combats, bienvenue...) sont ignorés.
func FromMail(m *domain.Mail) {
	if m == nil {
		return
	}
	n := Notification{PlayerID: m.PlayerID}
	switch {
	case m.Kind == "friend_invite" || m.Kind == "friend_accept":
		n.Family, n.Title, n.Body = FamilySocial, "Amis", m.Subject
	case m.Kind == "guild_invite" || m.Kind == "guild_request" || m.Kind == "guild_accept":
		n.Family, n.Title, n.Body = FamilySocial, "Guilde", m.Subject
	case m.Category == "prive" && m.Kind == "received":
		n.Family, n.Tag = FamilyMessages, "messages"
		n.Title = "Message de " + m.FromName
		n.Body = m.Subject
	case m.Category == "combat" && m.Kind == "pvp_defense":
		n.Family, n.Title, n.Body = FamilyPvP, "Ton île a été attaquée !", m.Subject
	case m.Category == "annonce" && (m.Kind == "gift" || m.Kind == "admin"):
		n.Family, n.Tag = FamilyMessages, "annonces"
		n.Title = "Nouveau message de " + m.FromName
		n.Body = m.Subject
	default:
		return
	}
	if n.Body == "" {
		n.Body = "Ouvre la messagerie pour le lire."
	}
	Notify(n)
}
