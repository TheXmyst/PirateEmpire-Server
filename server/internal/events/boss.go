package events

import (
	"errors"
	"fmt"
	"math"
	"math/rand"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/TheXmyst/Sea-Dogs/server/internal/activity"
	"github.com/TheXmyst/Sea-Dogs/server/internal/api/dto"
	"github.com/TheXmyst/Sea-Dogs/server/internal/counters"
	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/economy"
	"github.com/TheXmyst/Sea-Dogs/server/internal/mail"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// EventWorldBoss : identifiant de l'événement dans event_instances.
const EventWorldBoss = "world_boss"

// Deliver livre des récompenses (objets du Sac et tickets) dans une
// transaction. Branché par main sur api.DeliverGrants (le paquet api dépend
// déjà de events : pas d'import dans ce sens).
var Deliver func(tx *gorm.DB, playerID uuid.UUID, grants []economy.Grant) error

var (
	mu           sync.RWMutex
	current      *domain.EventInstance // boss en cours (nil = aucun)
	scheduledDay string                // dernier créneau (« AAAA-MM-JJ HH:MM ») où le boss automatique est apparu
	announcedDay string                // dernier créneau annoncé dans le chat
	lastActivity time.Time             // dernière écriture de l'activité des joueurs
)

// ErrNoBoss : aucun boss en cours.
var ErrNoBoss = errors.New("Le boss n'est pas là en ce moment")

// Init : recharge le boss en cours après un redémarrage et branche la
// recherche du boss dans les cibles PvE.
func Init(db *gorm.DB) {
	mu.Lock()
	defer mu.Unlock()
	current = nil
	var act []domain.EventInstance
	db.Where("event_id = ? AND status = ?", EventWorldBoss, "active").Order("starts_at desc").Limit(1).Find(&act)
	if len(act) == 1 {
		current = &act[0]
	}
	var last []domain.EventInstance
	db.Where("event_id = ? AND manual = ?", EventWorldBoss, false).Order("starts_at desc").Limit(1).Find(&last)
	if len(last) == 1 {
		key := last[0].Day
		if s, ok := slotAt(last[0].StartsAt, BossConfig()); ok {
			key = s.key
		}
		scheduledDay = key
		announcedDay = key
	}
	economy.BossTargetLookup = bossTarget
}

// Current : copie du boss en cours (nil = aucun).
func Current() *domain.EventInstance {
	mu.RLock()
	defer mu.RUnlock()
	if current == nil {
		return nil
	}
	c := *current
	return &c
}

// IsBossID : id du boss en cours ?
func IsBossID(id uuid.UUID) bool {
	c := Current()
	return c != nil && c.ID == id
}

func bossSetup(inst *domain.EventInstance, b WorldBossConfig) economy.BossSetup {
	return economy.BossSetup{Ship: b.Ship, Crew: inst.Crew, Morale: b.Morale, DamageReduction: b.DamageReduction,
		Captain: bossCaptain(inst, b)}
}

// bossCaptain : capitaine du boss (nil si captain_level vaut 0 : pas de duel).
func bossCaptain(inst *domain.EventInstance, b WorldBossConfig) *domain.Captain {
	if b.CaptainLevel <= 0 {
		return nil
	}
	c := economy.NewNpcCaptain(uuid.NewSHA1(uuid.NameSpaceOID, []byte("boss-captain-"+inst.ID.String())),
		b.Name, b.CaptainRarity, b.CaptainLevel, b.CaptainGear)
	return &c
}

// bossTarget : le boss présenté comme une cible PvE (immobile).
func bossTarget(id uuid.UUID) *economy.PveTarget {
	c := Current()
	if c == nil || c.ID != id || c.HP <= 0 || !time.Now().Before(c.EndsAt) {
		return nil
	}
	return targetFor(c)
}

func targetFor(c *domain.EventInstance) *economy.PveTarget {
	b := BossConfig()
	return &economy.PveTarget{
		ID: c.ID, X: int(c.X), Y: int(c.Y), RealX: c.X, RealY: c.Y,
		TargetX: c.X, TargetY: c.Y, Tier: 4, Name: b.Name, Ships: []string{b.Ship},
		Boss:    true,
		Captain: bossTargetCaptain(c, b),
	}
}

// bossTargetCaptain : le capitaine du boss affiché sur la cible.
func bossTargetCaptain(c *domain.EventInstance, b WorldBossConfig) domain.Captain {
	if bc := bossCaptain(c, b); bc != nil {
		return *bc
	}
	return domain.Captain{ID: uuid.NewSHA1(uuid.NameSpaceOID, []byte("boss-captain-"+c.ID.String())),
		Name: b.Name, Level: 80, TemplateID: economy.NpcCaptainTemplate}
}

// Target : le boss en cours sous forme de cible PvE (nil = aucun).
func Target() *economy.PveTarget {
	c := Current()
	if c == nil {
		return nil
	}
	return bossTarget(c.ID)
}

// ---------------------------------------------------------------------------
// Planning (appelé par le moteur, verrou du monde pris)
// ---------------------------------------------------------------------------

// Action : ce que le moteur doit faire maintenant.
type Action int

const (
	ActNone Action = iota
	ActAnnounce
	ActSpawn
	ActEnd
	ActFlushActivity
)

// Due : vérification en mémoire, sans toucher à la base.
func Due(now time.Time) Action {
	b := BossConfig()
	mu.RLock()
	cur, sday, aday, lastAct := current, scheduledDay, announcedDay, lastActivity
	mu.RUnlock()
	if cur != nil {
		if cur.HP <= 0 || !now.Before(cur.EndsAt) {
			return ActEnd
		}
	} else if b.Enabled {
		for _, sl := range slotsOn(now, b) {
			if sday != sl.key && !now.Before(sl.start) && now.Before(sl.end) {
				return ActSpawn
			}
			if aday != sl.key && sday != sl.key && b.AnnounceMinutesBefore > 0 &&
				!now.Before(sl.start.Add(-time.Duration(b.AnnounceMinutesBefore)*time.Minute)) && now.Before(sl.start) {
				return ActAnnounce
			}
		}
	}
	if now.Sub(lastAct) >= 5*time.Minute {
		return ActFlushActivity
	}
	return ActNone
}

// Run exécute l'action (en base).
func Run(db *gorm.DB, act Action, now time.Time) error {
	switch act {
	case ActAnnounce:
		b := BossConfig()
		mu.Lock()
		for _, sl := range slotsOn(now, b) {
			if now.Before(sl.start) {
				announcedDay = sl.key
				break
			}
		}
		mu.Unlock()
		postChat(db, fmt.Sprintf("Le %s arrive dans %d minutes ! Préparez vos flottes.", b.Name, b.AnnounceMinutesBefore))
	case ActSpawn:
		start, end := slotFor(now, BossConfig())
		_ = start
		_, err := Spawn(db, now, end, false)
		return err
	case ActEnd:
		return End(db, now)
	case ActFlushActivity:
		mu.Lock()
		lastActivity = now
		mu.Unlock()
		return activity.Flush(db)
	}
	return nil
}

// Spawn fait apparaître le boss jusqu'à endsAt. manual = lancé par un admin
// (ne compte pas pour le boss automatique du jour ni pour l'auto-ajustement).
func Spawn(db *gorm.DB, now, endsAt time.Time, manual bool) (*domain.EventInstance, error) {
	if c := Current(); c != nil {
		return nil, fmt.Errorf("un boss est déjà en mer")
	}
	b := BossConfig()
	day := dayKey(now)
	if !manual {
		// Marqué tout de suite : une erreur plus bas ne relance pas l'apparition à chaque tick.
		key := day
		if sl, ok := slotAt(now, b); ok {
			key = sl.key
		}
		mu.Lock()
		scheduledDay = key
		announcedDay = key
		mu.Unlock()
	}
	inst := &domain.EventInstance{
		ID: uuid.New(), EventID: EventWorldBoss, Day: day, Manual: manual,
		StartsAt: now.UTC(), EndsAt: endsAt.UTC(), Status: "active",
		Crew: crewForDay(now, b), CreatedAt: now.UTC(),
	}
	rng := rand.New(rand.NewSource(now.UnixNano()))
	r := b.SpawnRadius
	if r <= 0 {
		r = 600
	}
	inst.X = math.Round((rng.Float64()*2 - 1) * r)
	inst.Y = math.Round((rng.Float64()*2 - 1) * r)
	inst.Factor = nextFactor(db, b)
	potential := serverPotential(db, now, inst, b)
	inst.HPMax = math.Max(b.HP.Floor, math.Round(potential*inst.Factor))
	inst.HP = inst.HPMax
	if err := db.Create(inst).Error; err != nil {
		return nil, err
	}
	mu.Lock()
	current = inst
	mu.Unlock()
	fmt.Printf("[EVENTS] boss apparu id=%s pv=%.0f facteur=%.2f potentiel=%.0f equipage=%s pos=(%.0f,%.0f) manuel=%v\n",
		inst.ID, inst.HPMax, inst.Factor, potential, inst.Crew, inst.X, inst.Y, manual)
	weak := economy.CrewNameFR(economy.CrewBeating(inst.Crew))
	msg := fmt.Sprintf("Le %s est apparu en mer ! %s PV à faire tomber avant %s.", b.Name, formatInt(inst.HPMax), inst.EndsAt.In(location()).Format("15h04"))
	if weak != "" {
		msg += " Point faible du jour : les " + weak + "."
	}
	postChat(db, msg)
	c := *inst
	return &c, nil
}

// nextFactor : facteur de PV du jour, ajusté selon le dernier boss automatique.
func nextFactor(db *gorm.DB, b WorldBossConfig) float64 {
	h := b.HP
	var rows []domain.EventInstance
	db.Where("event_id = ? AND manual = ? AND status = ?", EventWorldBoss, false, "ended").
		Order("starts_at desc").Limit(1).Find(&rows)
	if len(rows) == 0 || rows[0].Factor <= 0 {
		return clamp(h.FactorStart, h.FactorMin, h.FactorMax)
	}
	last := rows[0]
	f := last.Factor
	if last.Killed && last.EndedAt != nil && last.EndedAt.Sub(last.StartsAt) < time.Duration(h.FastKillMinutes)*time.Minute {
		f += h.Step
	} else if !last.Killed && last.HPMax > 0 && (1-last.HP/last.HPMax)*100 < h.FailBelowPct {
		f -= h.Step
	}
	return clamp(f, h.FactorMin, h.FactorMax)
}

func clamp(v, lo, hi float64) float64 {
	if hi > 0 && v > hi {
		v = hi
	}
	if v < lo {
		v = lo
	}
	return v
}

// serverPotential : somme des dégâts attendus de la meilleure flotte de chaque
// joueur actif, multipliée par le nombre d'attaques par joueur.
func serverPotential(db *gorm.DB, now time.Time, inst *domain.EventInstance, b WorldBossConfig) float64 {
	days := b.HP.ActiveDays
	if days <= 0 {
		days = 3
	}
	ids := activity.ActiveSince(db, now.Add(-time.Duration(days)*24*time.Hour))
	var islands []domain.Island
	q := db.Preload("Fleets.Ships").Preload("Player.Captains")
	if len(ids) > 0 {
		q = q.Where("player_id IN ?", ids)
	}
	if err := q.Find(&islands).Error; err != nil {
		return 0
	}
	setup := bossSetup(inst, b)
	total := 0.0
	for i := range islands {
		total += bestFleetDamage(&islands[i], setup)
	}
	return total * float64(b.AttemptsPerPlayer)
}

func bestFleetDamage(island *domain.Island, setup economy.BossSetup) float64 {
	best := 0.0
	for j := range island.Fleets {
		f := &island.Fleets[j]
		if len(f.Ships) == 0 {
			continue
		}
		capt := economy.FleetCaptain(f, island.Player.Captains)
		if d := economy.EstimateBossDamage(f, capt, setup); d > best {
			best = d
		}
	}
	return best
}

// ---------------------------------------------------------------------------
// Attaques
// ---------------------------------------------------------------------------

// attemptsUsed : attaques déjà portées par le joueur contre ce boss.
func attemptsUsed(db *gorm.DB, instID, playerID uuid.UUID) int {
	var n int64
	db.Model(&domain.EventAttempt{}).Where("instance_id = ? AND player_id = ?", instID, playerID).Count(&n)
	return int(n)
}

// inFlight : flottes du joueur en route vers ce boss.
func inFlight(db *gorm.DB, instID, islandID uuid.UUID) int {
	var n int64
	db.Model(&domain.Fleet{}).Where("island_id = ? AND state = ? AND target_pve_id = ?",
		islandID, domain.FleetStateChasingPvE, instID).Count(&n)
	return int(n)
}

// CanLaunch : le joueur peut-il envoyer une flotte de plus vers le boss ?
func CanLaunch(db *gorm.DB, playerID, islandID uuid.UUID) error {
	c := Current()
	if c == nil || c.HP <= 0 || !time.Now().Before(c.EndsAt) {
		return ErrNoBoss
	}
	b := BossConfig()
	used := attemptsUsed(db, c.ID, playerID)
	fly := inFlight(db, c.ID, islandID)
	if used >= b.AttemptsPerPlayer {
		return fmt.Errorf("Tu as déjà utilisé tes %d attaques contre ce %s", b.AttemptsPerPlayer, b.Name)
	}
	if used+fly >= b.AttemptsPerPlayer {
		return fmt.Errorf("Tes flottes déjà en route vont utiliser tes dernières attaques")
	}
	return nil
}

// myStats : mes dégâts du jour, ma place et le nombre de participants.
func myStats(db *gorm.DB, instID, playerID uuid.UUID) (float64, int, int) {
	board := leaderboard(db, instID)
	for i, e := range board {
		if e.PlayerID == playerID {
			return e.Damage, i + 1, len(board)
		}
	}
	return 0, 0, len(board)
}

// InfoFor : l'état du boss vu par un joueur (nil = pas de boss).
func InfoFor(db *gorm.DB, playerID, islandID uuid.UUID) *dto.BossInfoDTO {
	c := Current()
	if c == nil || c.HP <= 0 || !time.Now().Before(c.EndsAt) {
		return nil
	}
	b := BossConfig()
	info := &dto.BossInfoDTO{
		HP: c.HP, HPMax: c.HPMax, EndsAt: c.EndsAt,
		AttemptsUsed: attemptsUsed(db, c.ID, playerID),
		InFlight:     inFlight(db, c.ID, islandID),
		AttemptsMax:  b.AttemptsPerPlayer,
		Crew:         c.Crew, WeakTo: economy.CrewBeating(c.Crew),
	}
	for _, t := range b.Tiers {
		info.Tiers = append(info.Tiers, t.Pct)
	}
	info.MyDamage, info.Rank, info.Players = myStats(db, c.ID, playerID)
	return info
}

// EstimateFor : dégâts attendus d'une flotte contre le boss en cours.
func EstimateFor(fleet *domain.Fleet, captain *domain.Captain) (float64, error) {
	c := Current()
	if c == nil {
		return 0, ErrNoBoss
	}
	return economy.EstimateBossDamage(fleet, captain, bossSetup(c, BossConfig())), nil
}

// Attack : la flotte vient d'arriver au contact du boss. Renvoie le rapport
// (nil si l'attaque n'a pas pu avoir lieu : boss parti, attaques épuisées).
func Attack(db *gorm.DB, playerID uuid.UUID, playerName string, fleet *domain.Fleet, captain *domain.Captain, now time.Time) (*dto.BossReportDTO, *economy.CombatResult, error) {
	c := Current()
	if c == nil || c.HP <= 0 || !now.Before(c.EndsAt) {
		return nil, nil, ErrNoBoss
	}
	b := BossConfig()
	used := attemptsUsed(db, c.ID, playerID)
	if used >= b.AttemptsPerPlayer {
		return nil, nil, fmt.Errorf("attaques épuisées")
	}
	res, dmg := economy.SimulateBossAttack(fleet, captain, bossSetup(c, b), c.HP, rand.New(rand.NewSource(now.UnixNano())))
	dmg = math.Round(dmg)
	if dmg > c.HP {
		dmg = c.HP
	}
	att := domain.EventAttempt{
		ID: uuid.New(), InstanceID: c.ID, PlayerID: playerID, PlayerName: playerName,
		FleetID: fleet.ID, Damage: dmg, CreatedAt: now.UTC(),
	}
	hp := math.Max(0, c.HP-dmg)
	killed := hp <= 0
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&att).Error; err != nil {
			return err
		}
		return tx.Model(&domain.EventInstance{}).Where("id = ?", c.ID).Updates(map[string]interface{}{"hp": hp, "killed": killed}).Error
	})
	if err != nil {
		return nil, nil, err
	}
	counters.Add(db, playerID, economy.DailyCounterBossAttacks, 1)
	mu.Lock()
	if current != nil && current.ID == c.ID {
		current.HP = hp
		current.Killed = killed
	}
	mu.Unlock()
	fmt.Printf("[EVENTS] attaque joueur=%s flotte=%s degats=%.0f pv=%.0f/%.0f\n", playerName, fleet.Name, dmg, hp, c.HPMax)

	mine, _, _ := myStats(db, c.ID, playerID)
	rep := &dto.BossReportDTO{
		Damage: dmg, HP: hp, HPMax: c.HPMax, MyDamage: mine,
		AttemptsUsed: used + 1, AttemptsMax: b.AttemptsPerPlayer, Killed: killed,
		Crew: c.Crew, WeakTo: economy.CrewBeating(c.Crew),
	}
	if killed {
		if err := End(db, now); err != nil {
			fmt.Printf("[EVENTS] fin du boss échouée : %v\n", err)
		}
	}
	return rep, &res, nil
}

// SetHP : commande admin, change les PV restants (et max si plus haut).
func SetHP(db *gorm.DB, hp float64) error {
	c := Current()
	if c == nil {
		return ErrNoBoss
	}
	hp = math.Max(1, math.Round(hp))
	max := math.Max(c.HPMax, hp)
	if err := db.Model(&domain.EventInstance{}).Where("id = ?", c.ID).Updates(map[string]interface{}{"hp": hp, "hp_max": max}).Error; err != nil {
		return err
	}
	mu.Lock()
	if current != nil && current.ID == c.ID {
		current.HP, current.HPMax = hp, max
	}
	mu.Unlock()
	return nil
}

// ---------------------------------------------------------------------------
// Fin : récompenses et classement
// ---------------------------------------------------------------------------

// BoardEntry : une ligne du classement.
type BoardEntry struct {
	PlayerID uuid.UUID
	Name     string
	Damage   float64
	Attacks  int
}

func leaderboard(db *gorm.DB, instID uuid.UUID) []BoardEntry {
	var atts []domain.EventAttempt
	db.Where("instance_id = ?", instID).Order("created_at asc").Find(&atts)
	by := map[uuid.UUID]*BoardEntry{}
	var order []uuid.UUID
	for _, a := range atts {
		e, ok := by[a.PlayerID]
		if !ok {
			e = &BoardEntry{PlayerID: a.PlayerID, Name: a.PlayerName}
			by[a.PlayerID] = e
			order = append(order, a.PlayerID)
		}
		e.Damage += a.Damage
		e.Attacks++
	}
	out := make([]BoardEntry, 0, len(order))
	for _, id := range order {
		out = append(out, *by[id])
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Damage > out[j].Damage })
	return out
}

// End termine le boss en cours : récompenses du palier atteint et classement
// envoyés dans la messagerie de chaque participant.
func End(db *gorm.DB, now time.Time) error {
	c := Current()
	if c == nil {
		return nil
	}
	b := BossConfig()
	ended := now.UTC()
	pct := 0.0
	if c.HPMax > 0 {
		pct = math.Min(100, (1-c.HP/c.HPMax)*100)
	}
	if c.HP <= 0 {
		pct = 100
	}
	tier := tierReached(pct, b)
	board := leaderboard(db, c.ID)

	if err := db.Model(&domain.EventInstance{}).Where("id = ?", c.ID).Updates(map[string]interface{}{
		"status": "ended", "ended_at": ended, "killed": c.HP <= 0,
	}).Error; err != nil {
		return err
	}
	mu.Lock()
	current = nil
	mu.Unlock()

	if !c.Rewarded {
		for i, e := range board {
			if tier != nil && Deliver != nil {
				pid := e.PlayerID
				if err := db.Transaction(func(tx *gorm.DB) error { return Deliver(tx, pid, tier.Grants) }); err != nil {
					fmt.Printf("[EVENTS] récompense de %s échouée : %v\n", e.Name, err)
				}
			}
			body := resultBody(b, c, pct, tier, board, i)
			if err := mail.Send(db, &domain.Mail{
				PlayerID: e.PlayerID, Category: mail.CatAnnonce, Kind: "event_boss",
				FromName: b.Name, Subject: subjectFor(b, c, pct, tier), Body: body, CreatedAt: ended,
			}); err != nil {
				fmt.Printf("[EVENTS] message de fin pour %s échoué : %v\n", e.Name, err)
			}
		}
		db.Model(&domain.EventInstance{}).Where("id = ?", c.ID).Update("rewarded", true)
	}

	msg := fmt.Sprintf("Le %s a pris la fuite : %.0f %% de ses PV retirés.", b.Name, math.Floor(pct))
	if c.HP <= 0 {
		msg = fmt.Sprintf("Le %s est tombé ! Bravo à tous les équipages.", b.Name)
	}
	if tier != nil {
		msg += fmt.Sprintf(" Palier %d %% atteint : récompenses dans le Sac.", tier.Pct)
	}
	if len(board) > 0 {
		msg += fmt.Sprintf(" Meilleurs dégâts : %s (%s).", board[0].Name, formatInt(board[0].Damage))
	}
	postChat(db, msg)
	fmt.Printf("[EVENTS] boss terminé id=%s pct=%.1f participants=%d\n", c.ID, pct, len(board))
	return nil
}

func subjectFor(b WorldBossConfig, c *domain.EventInstance, pct float64, tier *TierConfig) string {
	if c.HP <= 0 {
		return b.Name + " : vaincu !"
	}
	if tier != nil {
		return fmt.Sprintf("%s : palier %d %%", b.Name, tier.Pct)
	}
	return b.Name + " : il s'est échappé"
}

func resultBody(b WorldBossConfig, c *domain.EventInstance, pct float64, tier *TierConfig, board []BoardEntry, me int) string {
	var sb strings.Builder
	if c.HP <= 0 {
		sb.WriteString(fmt.Sprintf("Le %s est tombé ! Tous ses PV (%s) ont été retirés.\n\n", b.Name, formatInt(c.HPMax)))
	} else {
		sb.WriteString(fmt.Sprintf("Le %s s'est échappé dans la brume avec %s PV sur %s : %.0f %% de ses PV retirés.\n\n",
			b.Name, formatInt(c.HP), formatInt(c.HPMax), math.Floor(pct)))
	}
	if tier != nil {
		sb.WriteString(fmt.Sprintf("Palier %d %% atteint. Ta récompense est déjà dans ton Sac :\n", tier.Pct))
		for _, g := range tier.Grants {
			sb.WriteString("- " + grantText(g) + "\n")
		}
	} else {
		sb.WriteString("Aucun palier atteint cette fois (premier palier : " + firstTierText(b) + "). On remet ça demain !\n")
	}
	sb.WriteString("\nClassement des dégâts :\n")
	n := b.LeaderboardSize
	for i, e := range board {
		if i >= n {
			break
		}
		mark := ""
		if i == me {
			mark = "  ← toi"
		}
		sb.WriteString(fmt.Sprintf("%d. %s : %s (%d attaque%s)%s\n", i+1, e.Name, formatInt(e.Damage), e.Attacks, plural(e.Attacks), mark))
	}
	if me >= n && me < len(board) {
		e := board[me]
		sb.WriteString(fmt.Sprintf("…\n%d. %s : %s (%d attaque%s)  ← toi\n", me+1, e.Name, formatInt(e.Damage), e.Attacks, plural(e.Attacks)))
	}
	sb.WriteString(fmt.Sprintf("\n%d équipage%s ont participé.", len(board), plural(len(board))))
	return sb.String()
}

func firstTierText(b WorldBossConfig) string {
	if len(b.Tiers) == 0 {
		return "—"
	}
	return fmt.Sprintf("%d %%", b.Tiers[0].Pct)
}

func plural(n int) string {
	if n > 1 {
		return "s"
	}
	return ""
}

func grantText(g economy.Grant) string {
	if g.Resource == "tickets" {
		return fmt.Sprintf("%d x Ticket de recrutement", int(g.Qty))
	}
	name := g.Item
	if d, ok := economy.GetItemDef(g.Item); ok {
		name = d.Name
	}
	return fmt.Sprintf("%d x %s", int(g.Qty), name)
}

// formatInt : 123456 -> « 123 456 ».
func formatInt(v float64) string {
	s := fmt.Sprintf("%d", int64(math.Round(v)))
	neg := strings.HasPrefix(s, "-")
	if neg {
		s = s[1:]
	}
	var out []byte
	for i := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			out = append(out, ' ')
		}
		out = append(out, s[i])
	}
	if neg {
		return "-" + string(out)
	}
	return string(out)
}

// postChat : un message « Annonce » dans le chat de chaque mer.
func postChat(db *gorm.DB, text string) {
	var seas []uuid.UUID
	if err := db.Model(&domain.Island{}).Distinct().Pluck("sea_id", &seas).Error; err != nil {
		return
	}
	now := time.Now().UTC()
	for _, id := range seas {
		if id == uuid.Nil {
			continue
		}
		db.Create(&domain.ChatMessage{ID: uuid.New(), SeaID: id, Author: "Annonce", Text: text, CreatedAt: now})
	}
}
