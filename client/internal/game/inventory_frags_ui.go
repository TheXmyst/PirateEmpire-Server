package game

import (
	"fmt"
	"image/color"
	"math"
	"sort"
	"strings"

	"github.com/hajimehoshi/ebiten/v2"

	"github.com/TheXmyst/Sea-Dogs/client/internal/client"
)

// Onglet « Fragments » du Sac (10/12/2026, demande de Kevin) : tous les
// fragments de capitaine possédés, une carte par capitaine, avec ce qu'ils
// permettent (prochaine étoile, demi-étoile ou montée de rareté). Les
// fragments viennent des doublons ; ils sont rangés par capitaine côté
// serveur et arrivent avec la liste des capitaines (champ Shards).
// Toucher une carte ouvre Capitaines › Améliorer.

const (
	fragCardH   = 104.0
	fragCardGap = 10.0
)

type fragCard struct {
	c client.Captain
	r hudRect
}

// bagFragCaptains : capitaines qui ont des fragments, ceux prêts à
// s'améliorer d'abord, puis par nombre de fragments.
func (g *Game) bagFragCaptains() []client.Captain {
	var out []client.Captain
	for _, c := range g.captains {
		if c.Shards > 0 {
			out = append(out, c)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		ra, rb := a.CanUpgrade || a.CanAscend, b.CanUpgrade || b.CanAscend
		if ra != rb {
			return ra
		}
		if a.Shards != b.Shards {
			return a.Shards > b.Shards
		}
		return a.Name < b.Name
	})
	return out
}

// fragGoal : ce que les fragments visent, l'objectif et la couleur.
func fragGoal(c client.Captain) (label string, need int, clr color.Color) {
	if captainStarsFull(c) {
		if c.AscendTo == "" {
			return "Rareté maximale atteinte", 0, starColorFor("lr")
		}
		need := 0
		if c.AscendCost != nil {
			need = c.AscendCost.Shards
		}
		// « UL · Ultra rare » -> « UL » : la ligne doit tenir sur téléphone.
		name := rarityLabel(c.AscendTo)
		if i := strings.Index(name, " · "); i > 0 {
			name = name[:i]
		}
		return "Élever en " + name, need, rarityColor(c.AscendTo)
	}
	if captainAscended(c) {
		return "Prochaine demi-étoile", c.NextStarCost, themeGold
	}
	return "Prochaine étoile", c.NextStarCost, themeGold
}

// layoutFragCards : cartes sur 2 colonnes (1 si la fenêtre est étroite).
func (g *Game) layoutFragCards(L *invLayout, scroll float64) {
	caps := g.bagFragCaptains()
	cols := 2
	if L.list.w < 700 {
		cols = 1
	}
	cw := (L.list.w - 20 - float64(cols-1)*fragCardGap) / float64(cols)
	cy := L.list.y + 10 - scroll
	for i, c := range caps {
		col := i % cols
		if col == 0 && i > 0 {
			cy += fragCardH + fragCardGap
		}
		L.frags = append(L.frags, fragCard{c: c, r: hudRect{L.list.x + 10 + float64(col)*(cw+fragCardGap), cy, cw, fragCardH}})
	}
	if len(caps) > 0 {
		cy += fragCardH
	}
	L.contentH = cy + 10 + scroll - L.list.y
}

func (g *Game) drawFragCard(screen *ebiten.Image, f fragCard) {
	c, r := f.c, f.r
	drawCard(screen, r.x, r.y, r.w, r.h, false)
	ps := r.h - 20
	tx := r.x + 12
	if drawPortrait(screen, c.TemplateID, r.x+10, r.y+10, ps, rarityColor(c.Rarity), 1) {
		tx = r.x + 10 + ps + 14
	}
	right := r.x + r.w - 14
	// Nombre de fragments, en grand à droite.
	nFace := titleFace(24)
	nTxt := fmt.Sprintf("%d", c.Shards)
	drawText(screen, nTxt, nFace, right, r.y+8, themeGold, alignRight)
	drawText(screen, "fragments", bodyFace(12, false), right, r.y+40, themeMuted, alignRight)
	nameW := right - math.Max(textWidth(nTxt, nFace), 70) - 16 - tx

	drawText(screen, ellipsize(c.Name, bodyFace(16, true), nameW), bodyFace(16, true), tx, r.y+10, themeText, alignLeft)
	drawText(screen, ellipsize(rarityLabel(c.Rarity), bodyFace(13, true), nameW), bodyFace(13, true), tx, r.y+34, rarityColor(c.Rarity), alignLeft)
	drawCaptainStars(screen, tx, r.y+r.h-38, c, 7, false)

	label, need, clr := fragGoal(c)
	barX, barW := tx+100, right-tx-100
	if need <= 0 {
		drawText(screen, ellipsize(label, bodyFace(12, true), barW), bodyFace(12, true), barX, r.y+r.h-46, clr, alignLeft)
		return
	}
	ready := c.Shards >= need
	head := fmt.Sprintf("%s : %d / %d", label, c.Shards, need)
	hc := color.Color(themeMuted)
	if ready {
		hc = themeGreen
	}
	drawText(screen, ellipsize(head, bodyFace(12, true), barW), bodyFace(12, true), barX, r.y+r.h-46, hc, alignLeft)
	drawProgressBar(screen, barX, r.y+r.h-24, barW, 8, float64(c.Shards)/float64(need), clr)
}

// openCaptainUpgradeFromBag : carte de fragments -> Capitaines › Améliorer.
func (g *Game) openCaptainUpgradeFromBag() {
	g.closeMainPanels()
	if g.state == StateWorldMap {
		g.enterIslandView()
	}
	g.ui.ShowCaptainUI = true
	g.loadCaptainsForUI()
	g.ui.CaptainUITab = "upgrade"
	g.ui.CaptainUIScroll = 0
}
