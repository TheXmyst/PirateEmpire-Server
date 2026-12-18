package economy

import (
	"fmt"
	"math"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/api/dto"
	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
)

// =====================================================================
// Réglages d'équilibrage (rééquilibrage de novembre 2026)
// Toutes les valeurs « de game design » ajoutées par ce rééquilibrage
// sont regroupées ici pour pouvoir les retoucher facilement.
// =====================================================================

const (
	// --- Protection débutant ---

	// BeginnerProtectionDuration : durée de la protection après l'inscription.
	BeginnerProtectionDuration = 72 * time.Hour
	// BeginnerProtectionMaxTownHall : la protection tombe dès que l'Hôtel de
	// Ville atteint ce niveau (même si les 72 h ne sont pas écoulées).
	BeginnerProtectionMaxTownHall = 8

	// --- Pillage PvP ---

	// PvpLootRate : part des ressources pillables qui est volée.
	PvpLootRate = 0.25
	// PvpSafePerTownHall : réserve protégée par niveau d'Hôtel de Ville.
	PvpSafePerTownHall = 2000.0

	// --- Tickets de gacha ---

	// StartingCaptainTickets : tickets donnés à l'inscription.
	StartingCaptainTickets = 3
	// DailyLoginTickets : tickets donnés une fois par jour à la connexion.
	DailyLoginTickets = 1
	// TicketsPerTownHallLevel : tickets donnés pour chaque niveau d'Hôtel de
	// Ville atteint à partir du niveau 2.
	TicketsPerTownHallLevel = 2

	// --- Nœuds de ressources (récolte par une flotte stationnée) ---

	// NodeRateWoodStone, NodeRateRum, NodeRateGold : débit de base (par seconde).
	NodeRateWoodStone = 0.3
	NodeRateRum       = 0.2
	NodeRateGold      = 0.2 // x2 le 06/12/2026 (l'or reste la ressource qui bloque)
	// NodeDurationBonusPerMinute : bonus de débit par minute passée sur le nœud,
	// plafonné à NodeMaxDurationBonus (x2 après 100 min).
	NodeDurationBonusPerMinute = 0.01
	NodeMaxDurationBonus       = 2.0
)

// NodeHarvestRatePerSec renvoie le débit de récolte d'un nœud de ressources :
// débit de base de la ressource x richesse du nœud x bonus de durée.
func NodeHarvestRatePerSec(res domain.ResourceType, richness, minutesStationed float64) float64 {
	return nodeBaseRate(res) * normRichness(richness) * NodeDurationMultiplier(minutesStationed)
}

// nodeBaseRate : débit de base (par seconde) d'une ressource sur un nœud.
func nodeBaseRate(res domain.ResourceType) float64 {
	base := NodeRateWoodStone
	switch res {
	case domain.Rum:
		base = NodeRateRum
	case domain.Gold:
		base = NodeRateGold
	}
	return base
}

func normRichness(richness float64) float64 {
	if richness <= 0 {
		return 1.0
	}
	return richness
}

// NodeDurationMultiplier : bonus de durée (x1 à l'arrivée, +1 %/min, plafonné à x2).
func NodeDurationMultiplier(minutesStationed float64) float64 {
	bonus := 1.0 + minutesStationed*NodeDurationBonusPerMinute
	if bonus > NodeMaxDurationBonus {
		bonus = NodeMaxDurationBonus
	}
	if bonus < 1.0 {
		bonus = 1.0
	}
	return bonus
}

// FillHarvestInfo complète le DTO d'une flotte stationnée sur un spot avec le
// débit de récolte actuel et le temps estimé avant que la cale soit pleine,
// pour que le client puisse l'afficher (même calcul que la boucle de jeu).
func FillHarvestInfo(f *domain.Fleet, d *dto.FleetDTO) {
	if f == nil || d == nil || f.State != domain.FleetStateStationed || f.StationedAt == nil {
		return
	}
	res := domain.ResourceType(f.StoredResource)
	if res == "" {
		res = domain.Wood
	}
	minutes := time.Since(*f.StationedAt).Minutes()
	d.NodeRichness = normRichness(f.NodeRichness)
	d.HarvestDurationMult = NodeDurationMultiplier(minutes)
	ratePerSec := NodeHarvestRatePerSec(res, f.NodeRichness, minutes)
	d.HarvestRatePerHour = ratePerSec * 3600

	// Temps avant cale pleine : on simule la montée du bonus de durée minute par minute.
	free := FleetCargoCapacity(f)
	for _, v := range f.Cargo {
		free -= v
	}
	if free <= 0 || ratePerSec <= 0 {
		return
	}
	secs := 0.0
	for free > 0 && secs < 48*3600 {
		r := NodeHarvestRatePerSec(res, f.NodeRichness, minutes+secs/60)
		step := 60.0
		if r*step >= free {
			step = free / r
		}
		free -= r * step
		secs += step
	}
	d.HarvestFullInSec = secs
}

// FleetHarvestPower renvoie la force de récolte d'une flotte : somme des
// harvest_power de ses navires (configs/ships.json). Elle multiplie le débit
// des spots : plus de navires (ou de plus gros) = récolte plus rapide.
func FleetHarvestPower(f *domain.Fleet) float64 {
	power := 0.0
	for _, s := range f.Ships {
		if cfg, err := GetShipStats(s.Type); err == nil && cfg.HarvestPower > 0 {
			power += cfg.HarvestPower
		} else {
			power += 0.6 // valeur de secours (force du Sloop)
		}
	}
	return power
}

// FleetCargoCapacity renvoie la capacité totale de cale d'une flotte.
func FleetCargoCapacity(f *domain.Fleet) float64 {
	capacity := 0.0
	for _, s := range f.Ships {
		capacity += ShipCargoCapacity(s.Type)
	}
	return capacity
}

// lootableResources : ressources qu'un pillage peut voler (jamais les tickets).
var lootableResources = []domain.ResourceType{domain.Wood, domain.Stone, domain.Gold, domain.Rum}

// TownHallLevel renvoie le niveau atteint de l'Hôtel de Ville.
// Contrairement à GetBuildingLevel, un Hôtel de Ville en cours d'amélioration
// compte pour son niveau actuel (et non 0).
func TownHallLevel(island *domain.Island) int {
	for _, b := range island.Buildings {
		if b.Type == "Hôtel de Ville" {
			return b.Level
		}
	}
	return 0
}

// IsBeginnerProtected indique si un joueur bénéficie encore de la protection
// débutant : compte de moins de 72 h, Hôtel de Ville sous le niveau 8, et pas
// d'attaque lancée contre un autre joueur.
func IsBeginnerProtected(player *domain.Player, townHallLevel int, now time.Time) bool {
	if player == nil || player.BeginnerProtectionForfeited {
		return false
	}
	if townHallLevel >= BeginnerProtectionMaxTownHall {
		return false
	}
	if player.CreatedAt.IsZero() {
		return false
	}
	return now.Sub(player.CreatedAt) < BeginnerProtectionDuration
}

// PvpTargetBlockReason renvoie pourquoi une île ne peut pas être attaquée
// (bouclier de paix ou protection débutant), ou "" si l'attaque est permise.
// targetIsland doit avoir Player et Buildings préchargés. Les admins passent.
func PvpTargetBlockReason(attacker *domain.Player, targetIsland *domain.Island, now time.Time) string {
	// On n'attaque pas un membre de sa propre guilde (même en admin).
	if attacker != nil && attacker.GuildID != nil && targetIsland.Player.GuildID != nil &&
		*attacker.GuildID == *targetIsland.Player.GuildID {
		return "Ce joueur est dans ta guilde : on n'attaque pas son équipage !"
	}
	if attacker != nil && attacker.IsAdmin {
		return ""
	}
	if targetIsland.ProtectedUntil != nil && now.Before(*targetIsland.ProtectedUntil) {
		return "Ce joueur est sous protection de paix"
	}
	if IsBeginnerProtected(&targetIsland.Player, TownHallLevel(targetIsland), now) {
		return fmt.Sprintf("Ce joueur bénéficie de la protection débutant (jusqu'au %s ou Hôtel de Ville niveau %d)",
			BeginnerProtectionEndsAt(&targetIsland.Player).Format("02/01 15:04"), BeginnerProtectionMaxTownHall)
	}
	return ""
}

// BeginnerProtectionEndsAt renvoie la fin théorique de la protection (72 h
// après l'inscription). Utile pour l'affichage.
func BeginnerProtectionEndsAt(player *domain.Player) time.Time {
	return player.CreatedAt.Add(BeginnerProtectionDuration)
}

// ComputePvpLoot calcule le butin d'un pillage réussi : PvpLootRate des
// ressources au-dessus de la réserve protégée, le tout plafonné par la place
// libre dans la cale de l'attaquant (répartie au prorata entre ressources).
func ComputePvpLoot(defender map[domain.ResourceType]float64, defenderTownHall int, freeCargo float64) map[domain.ResourceType]float64 {
	return ComputePvpLootWithBonus(defender, defenderTownHall, freeCargo, 0)
}

// ComputePvpLootWithBonus : comme ComputePvpLoot, avec un bonus de butin du
// capitaine (0.20 = 25 % × 1,2 des ressources pillables, jamais plus que tout).
func ComputePvpLootWithBonus(defender map[domain.ResourceType]float64, defenderTownHall int, freeCargo, lootBonus float64) map[domain.ResourceType]float64 {
	return ComputeFairPvpLoot(PvpLootInput{Defender: defender, DefenderTH: defenderTownHall, AttackerTH: defenderTownHall, FreeCargo: freeCargo, LootBonus: lootBonus})
}

// Pillage juste (audit du 11/12/2026) : on prend moins à un joueur bien plus
// petit, et la réserve protégée suit la production de l'île.
const (
	// PvpGapFree : écart d'HdV sans pénalité (attaquer jusqu'à 2 niveaux plus bas).
	PvpGapFree = 2
	// PvpGapPenaltyPerLevel : -20 % du taux par niveau d'écart au-delà.
	PvpGapPenaltyPerLevel = 0.20
	// PvpGapFloor : le taux ne descend pas sous 20 % du taux normal.
	PvpGapFloor = 0.20
	// PvpSafeProductionHours : la réserve protégée vaut au moins 8 h de
	// production de l'île pour chaque ressource.
	PvpSafeProductionHours = 8.0
)

// PvpLootInput : données d'un pillage.
type PvpLootInput struct {
	Defender   map[domain.ResourceType]float64 // stocks du défenseur
	DefenderTH int
	AttackerTH int
	// Production par heure de l'île attaquée (nil : seulement 2 000 x HdV).
	DefenderProduction map[domain.ResourceType]float64
	FreeCargo          float64
	LootBonus          float64 // capitaine + technos (0.10 = +10 %)
}

// PvpGapFactor : part du taux de pillage gardée selon l'écart d'HdV.
func PvpGapFactor(attackerTH, defenderTH int) float64 {
	gap := attackerTH - defenderTH - PvpGapFree
	if gap <= 0 {
		return 1
	}
	return math.Max(PvpGapFloor, 1-PvpGapPenaltyPerLevel*float64(gap))
}

// PvpLootRateFor : taux de pillage (0-1) d'un attaquant contre un défenseur.
func PvpLootRateFor(attackerTH, defenderTH int, lootBonus float64) float64 {
	return math.Min(1, PvpLootRate*(1+lootBonus)*PvpGapFactor(attackerTH, defenderTH))
}

// PvpSafeAmount : stock protégé pour une ressource.
func PvpSafeAmount(defenderTH int, productionPerHour float64) float64 {
	return math.Max(float64(defenderTH)*PvpSafePerTownHall, PvpSafeProductionHours*productionPerHour)
}

// IslandProductionPerHour : production de base par heure de l'île (sans bonus).
func IslandProductionPerHour(buildings []domain.Building) map[domain.ResourceType]float64 {
	out := map[domain.ResourceType]float64{}
	for _, b := range buildings {
		res, ok := ProductionBuildings[b.Type]
		if !ok || b.Level <= 0 {
			continue
		}
		if st, err := GetBuildingStats(b.Type, b.Level); err == nil {
			out[domain.ResourceType(res)] += st.Production
		}
	}
	return out
}

// ComputeFairPvpLoot : butin d'un pillage réussi, plafonné par la cale libre.
func ComputeFairPvpLoot(in PvpLootInput) map[domain.ResourceType]float64 {
	rate := PvpLootRateFor(in.AttackerTH, in.DefenderTH, in.LootBonus)
	loot := make(map[domain.ResourceType]float64)
	total := 0.0
	for _, res := range lootableResources {
		safe := PvpSafeAmount(in.DefenderTH, in.DefenderProduction[res])
		available := in.Defender[res] - safe
		if available > 0 {
			stolen := available * rate
			loot[res] = stolen
			total += stolen
		}
	}
	freeCargo := math.Max(0, in.FreeCargo)
	if total > freeCargo && total > 0 {
		ratio := freeCargo / total
		for res, amount := range loot {
			loot[res] = amount * ratio
		}
	}
	for res, amount := range loot {
		amount = math.Floor(amount)
		if amount <= 0 {
			delete(loot, res)
			continue
		}
		loot[res] = amount
	}
	return loot
}

// ShipCargoCapacity renvoie la capacité de cale d'un type de navire, lue dans
// configs/ships.json (source unique de vérité).
func ShipCargoCapacity(shipType string) float64 {
	if cfg, err := GetShipStats(shipType); err == nil && cfg.CargoCapacity > 0 {
		return cfg.CargoCapacity
	}
	return 1000 // Valeur de secours (capacité du Sloop)
}

// TicketRewards décrit les tickets gagnés lors d'une réclamation.
type TicketRewards struct {
	Daily        int    // Tickets de connexion quotidienne
	TownHall     int    // Tickets de montée de niveau d'Hôtel de Ville
	NewDailyDay  string // Nouvelle valeur de Player.LastDailyTicketDay
	NewTownHallL int    // Nouvelle valeur de Player.TownHallTicketsLevel
}

// Total renvoie le nombre total de tickets gagnés.
func (r TicketRewards) Total() int { return r.Daily + r.TownHall }

// ComputeTicketRewards calcule les tickets à donner (fonction pure, testable).
// - today : jour courant au format AAAA-MM-JJ.
// - townHall : niveau actuel de l'Hôtel de Ville.
func ComputeTicketRewards(lastDailyDay, today string, grantedTownHall, townHall int) TicketRewards {
	r := TicketRewards{NewDailyDay: lastDailyDay, NewTownHallL: grantedTownHall}
	if lastDailyDay != today {
		r.Daily = DailyLoginTickets
		r.NewDailyDay = today
	}
	// Les tickets d'HdV commencent au niveau 2 : on considère le niveau 1
	// comme déjà « payé ».
	from := grantedTownHall
	if from < 1 {
		from = 1
	}
	if townHall > from {
		r.TownHall = (townHall - from) * TicketsPerTownHallLevel
		r.NewTownHallL = townHall
	} else if grantedTownHall < 1 {
		r.NewTownHallL = 1
	}
	return r
}

// =====================================================================
// Départ d'un nouveau joueur (plan de progression, novembre 2026)
// =====================================================================

// StartingResources : ressources d'une île toute neuve.
func StartingResources() map[domain.ResourceType]float64 {
	return map[domain.ResourceType]float64{
		domain.Wood:          5000,
		domain.Stone:         5000,
		domain.Gold:          5000,
		domain.Rum:           1000,
		domain.CaptainTicket: float64(StartingCaptainTickets),
	}
}

// StartingItems : objets donnés à l'inscription (le coffre de bienvenue sera
// remis par le tutoriel quand il existera).
func StartingItems() []Grant {
	return []Grant{{Item: "chest_welcome", Qty: 1}}
}

// MaxBuildQueues : nombre de chantiers simultanés selon le niveau d'HdV.
func MaxBuildQueues(townHallLevel int) int {
	if townHallLevel >= SecondQueueTownHall {
		return 2
	}
	return 1
}

// SecondQueueTownHall : niveau d'HdV qui ouvre la 2e file de construction.
const SecondQueueTownHall = 3
