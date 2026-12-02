package game

// Chances avant d'attaquer une cible PvE (étape 2 du rééquilibrage,
// 02/12/2026). Le serveur rejoue le combat avec la vraie flotte (route
// /pve/odds) ; le client garde la réponse une minute par couple
// cible + flotte et l'affiche :
//   - dans « Confirmer l'attaque » : pastille, butin, pertes possibles ;
//   - au survol d'une cible en mer : composition + pastille.

import (
	"fmt"
	"image/color"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/TheXmyst/Sea-Dogs/client/internal/client"
	"github.com/TheXmyst/Sea-Dogs/client/internal/domain"
	"github.com/hajimehoshi/ebiten/v2"
)

const pveOddsTTL = time.Minute

type pveOddsEntry struct {
	odds    *client.PveOdds
	err     string
	at      time.Time
	loading bool
}

var (
	pveOddsMu    sync.Mutex
	pveOddsCache = map[string]*pveOddsEntry{}
)

// pveOdds : chances en cache pour cette cible et cette flotte ; lance la
// demande au serveur si besoin (fresh : toujours redemander). Renvoie nil
// tant que la réponse n'est pas arrivée.
func (g *Game) pveOdds(targetID, fleetID string, fresh bool) *pveOddsEntry {
	if targetID == "" || fleetID == "" || g.api == nil {
		return nil
	}
	key := targetID + "|" + fleetID
	pveOddsMu.Lock()
	defer pveOddsMu.Unlock()
	e := pveOddsCache[key]
	if e != nil && (e.loading || (!fresh && time.Since(e.at) < pveOddsTTL)) {
		return e
	}
	if e == nil {
		e = &pveOddsEntry{}
		pveOddsCache[key] = e
	}
	e.loading = true
	go func() {
		o, err := g.api.GetPveOdds(fleetID, targetID)
		pveOddsMu.Lock()
		defer pveOddsMu.Unlock()
		e.loading, e.at, e.odds, e.err = false, time.Now(), o, ""
		if err != nil {
			e.odds, e.err = nil, friendlyError(err)
		}
	}()
	return e
}

// pveOddsLook : couleur et texte de la pastille.
func pveOddsLook(o *client.PveOdds) (color.NRGBA, string) {
	switch o.Rating {
	case "safe":
		return color.NRGBA{76, 160, 88, 255}, "Sûr"
	case "close":
		return color.NRGBA{214, 140, 46, 255}, "Serré"
	default:
		return color.NRGBA{190, 58, 48, 255}, "Suicide"
	}
}

// pveCompositionText : « 1 Galion + 2 Frégates ».
func pveCompositionText(ships []string) string {
	count := map[string]int{}
	var order []string
	for _, s := range ships {
		if count[s] == 0 {
			order = append(order, s)
		}
		count[s]++
	}
	var parts []string
	for _, s := range order {
		name := shipDisplayName(s)
		if count[s] > 1 {
			if s == "manowar" {
				name = "Vaisseaux de guerre"
			} else {
				name += "s"
			}
		}
		parts = append(parts, fmt.Sprintf("%d %s", count[s], name))
	}
	return strings.Join(parts, " + ")
}

// pveLootText : « Butin : +1 500 or, +1 200 bois… ».
func pveLootText(o *client.PveOdds) string {
	order := map[string]int{"gold": 0, "wood": 1, "stone": 2, "rum": 3}
	keys := make([]string, 0, len(o.Loot))
	for k := range o.Loot {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return order[keys[i]] < order[keys[j]] })
	var parts []string
	for _, k := range keys {
		if o.Loot[k] > 0 {
			parts = append(parts, "+"+formatThousands(o.Loot[k])+" "+resourceNameFR[k])
		}
	}
	return "Butin : " + strings.Join(parts, ", ")
}

// pveDailyText : victoires payées en entier aujourd'hui (anti-farm).
func pveDailyText(o *client.PveOdds) string {
	if o.DailyFull <= 0 {
		return ""
	}
	if o.RewardPct < 100 {
		return fmt.Sprintf("Plafond du jour atteint (%d/%d) : butin à %d %% jusqu'à minuit", o.WinsToday, o.DailyFull, o.RewardPct)
	}
	return fmt.Sprintf("Victoires payées aujourd'hui : %d/%d", o.WinsToday, o.DailyFull)
}

func pveDailyColor(o *client.PveOdds) color.Color {
	if o.RewardPct < 100 {
		return color.NRGBA{232, 150, 60, 255}
	}
	return themeText
}

// pveRiskText : ce qu'on perd en cas de défaite.
func pveRiskText(o *client.PveOdds) string {
	crew := "ta milice est perdue"
	if o.MilitiaAtRisk > 0 {
		crew = fmt.Sprintf("tes %s matelots sont perdus", formatThousands(float64(o.MilitiaAtRisk)))
	}
	return fmt.Sprintf("En cas de défaite : %s, chaque navire peut couler (%d à %d %%) et le capitaine est blessé. Une victoire ne coule aucun navire.", crew, o.SinkMinPct, o.SinkMaxPct)
}

// drawPveOddsPill : la pastille de « Confirmer l'attaque ». Renvoie le y sous
// le bloc (pastille, butin, pertes).
func (g *Game) drawPveOddsBlock(screen *ebiten.Image, x, y, w float64) float64 {
	e := g.pveOdds(g.ui.PveConfirmTargetID, g.ui.PveConfirmFleetID, false)
	h := 34.0
	switch {
	case e == nil || (e.odds == nil && e.err == ""):
		fillRoundRect(screen, x, y, w, h, 8, color.NRGBA{90, 70, 48, 255})
		drawText(screen, "Estimation de tes chances…", bodyFace(14, true), x+w/2, y+8, themeText, alignCenter)
		return y + h + 10
	case e.odds == nil:
		fillRoundRect(screen, x, y, w, h, 8, color.NRGBA{90, 70, 48, 255})
		drawText(screen, "Chances inconnues : "+e.err, bodyFace(13, false), x+w/2, y+9, themeText, alignCenter)
		return y + h + 10
	}
	o := e.odds
	clr, word := pveOddsLook(o)
	fillRoundRect(screen, x, y, w, h, 8, clr)
	drawText(screen, fmt.Sprintf("%s · %d %% de victoires sur 20 combats simulés", word, o.WinPct), bodyFace(14, true), x+w/2, y+8, color.NRGBA{255, 250, 235, 255}, alignCenter)
	y += h + 10
	y = seaWrap(screen, pveDailyText(o), x, y, w, 13, pveDailyColor(o))
	y = seaWrap(screen, pveLootText(o), x, y, w, 13, themeGold)
	if o.TicketPct > 0 {
		y = seaWrap(screen, fmt.Sprintf("Ticket de capitaine : %d %% de chance", o.TicketPct), x, y, w, 13, themeGold)
	}
	y = seaWrap(screen, pveRiskText(o), x, y+2, w, 12, themeMuted)
	return y
}

// activeFleetID : la flotte active du joueur (celle qui part attaquer).
func (g *Game) activeFleetID() string {
	if g.player == nil || len(g.player.Islands) == 0 || g.player.Islands[0].ActiveFleetID == nil {
		return ""
	}
	return g.player.Islands[0].ActiveFleetID.String()
}

// seaDangerRating : composition et pastille sous l'étiquette d'une flotte
// PvE survolée.
func (g *Game) seaDangerRating(screen *ebiten.Image, target domain.PveTarget, cx, y float64) {
	comp := pveCompositionText(target.Ships)
	var line string
	dot := color.NRGBA{150, 130, 100, 255}
	fleetID := g.activeFleetID()
	switch e := g.pveOdds(target.ID, fleetID, false); {
	case fleetID == "":
		line = "Aucune flotte active"
	case e == nil || (e.odds == nil && e.err == ""):
		line = "Estimation…"
	case e.odds == nil:
		line = "Chances inconnues"
	default:
		c, word := pveOddsLook(e.odds)
		dot = c
		line = fmt.Sprintf("%s · %d %%", word, e.odds.WinPct)
		if comp == "" {
			comp = pveCompositionText(e.odds.Ships)
		}
	}
	if comp != "" {
		line = comp + " · " + line
	}
	f := bodyFace(12, true)
	tw := textWidth(line, f)
	bw := tw + 30
	bx := cx - bw/2
	fillRoundRect(screen, bx, y-3, bw, 20, 6, color.NRGBA{30, 20, 12, 220})
	fillRoundRect(screen, bx+8, y+3, 9, 9, 4, dot)
	drawText(screen, line, f, bx+22, y, color.NRGBA{243, 220, 160, 255}, alignLeft)
}
