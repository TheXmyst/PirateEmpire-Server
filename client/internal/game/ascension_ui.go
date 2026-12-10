package game

// =============================================================================
//  MONTÉE DE RARETÉ DES CAPITAINES  (ascension_ui.go, 10/12/2026)
// =============================================================================
//
// Capitaines > Améliorer : un bandeau « Capitaine de la semaine » en haut, et
// sur chaque ligne soit les étoiles à remplir, soit le bouton « Élever ».
//
// Étoiles : 5 étoiles jaunes dans la rareté d'origine. Après une montée,
// chaque amélioration ajoute une demi-étoile de la couleur de la nouvelle
// rareté, qui remplace peu à peu les étoiles d'avant (choix de Kevin).
// Règles et prix : serveur, economy/captain_ascension.go.
// =============================================================================

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"
	"time"

	"github.com/TheXmyst/Sea-Dogs/client/internal/client"
	"github.com/hajimehoshi/ebiten/v2"
)

// rarityLadder : les 7 raretés, de la plus courante à la plus rare.
var rarityLadder = []string{"common", "uncommon", "rare", "epic", "legendary", "ultra", "lr"}

func rarityIndex(r string) int {
	r = strings.ToLower(r)
	if r == "" {
		return 0
	}
	for i, x := range rarityLadder {
		if x == r {
			return i
		}
	}
	return -1
}

// ascensionState : capitaine de la semaine et bouton « Élever » en attente
// de confirmation.
type ascensionState struct {
	info        *client.AscensionInfo
	confirmID   string
	confirmTill time.Time
}

// captainAscended : le capitaine est monté au-dessus de sa rareté d'origine.
func captainAscended(c client.Captain) bool {
	if c.NativeRarity == "" {
		return false
	}
	return rarityIndex(c.Rarity) > rarityIndex(c.NativeRarity)
}

// captainStarsFull : toutes les étoiles (jaunes ou de couleur) sont pleines.
func captainStarsFull(c client.Captain) bool {
	if captainAscended(c) {
		return c.AscStars >= 10
	}
	return c.Stars >= captainMaxStars(c.Rarity)
}

// starColorFor : couleur des étoiles gagnées dans une rareté atteinte par
// montée (vert, bleu, violet, orange doré, rose, rouge).
func starColorFor(r string) color.Color {
	switch strings.ToLower(r) {
	case "uncommon":
		return color.RGBA{100, 205, 110, 255}
	case "rare":
		return color.RGBA{80, 160, 245, 255}
	case "epic":
		return color.RGBA{170, 100, 235, 255}
	case "legendary":
		return color.RGBA{245, 150, 40, 255}
	case "ultra":
		return color.RGBA{240, 105, 200, 255}
	case "lr":
		return color.RGBA{230, 45, 45, 255}
	}
	return themeGold
}

// drawCaptainStars : les 5 étoiles d'un capitaine, avec les demi-étoiles de
// couleur après une montée de rareté.
func drawCaptainStars(screen *ebiten.Image, x, cy float64, c client.Captain, r float64, alignRightEdge bool) {
	if !captainAscended(c) {
		drawStars(screen, x, cy, c.Stars, captainMaxStars(c.Rarity), r, alignRightEdge)
		return
	}
	const n = 5
	gap := r*2 + 4
	if alignRightEdge {
		x -= float64(n)*gap - 4
	}
	// Étoiles d'avant : jaunes si la rareté précédente est celle d'origine.
	prev := color.Color(themeGold)
	if i := rarityIndex(c.Rarity) - 1; i > rarityIndex(c.NativeRarity) && i >= 0 {
		prev = starColorFor(rarityLadder[i])
	}
	cur := starColorFor(c.Rarity)
	full, half := c.AscStars/2, c.AscStars%2 == 1
	for i := 0; i < n; i++ {
		cx := x + r + float64(i)*gap
		p := starPath(float32(cx), float32(cy), float32(r))
		switch {
		case i < full:
			drawPath(screen, p, cur, 0)
		case i == full && half:
			drawPath(screen, p, prev, 0)
			// Moitié gauche dans la nouvelle couleur.
			left := screen.SubImage(image.Rect(int(math.Floor(cx-r-1)), int(math.Floor(cy-r-1)), int(math.Round(cx)), int(math.Ceil(cy+r+1)))).(*ebiten.Image)
			drawPath(left, starPath(float32(cx), float32(cy), float32(r)), cur, 0)
		default:
			drawPath(screen, p, prev, 0)
		}
	}
}

// fetchAscension : capitaine de la semaine (en arrière-plan, sans erreur à
// l'écran : un vieux serveur n'a pas la route).
func (g *Game) fetchAscension() {
	go func() {
		if info, err := g.api.GetAscension(); err == nil {
			g.asc.info = info
		}
	}()
}

// formatLeft : durée restante lisible (« 3 j 4 h », « 5 h 12 min »).
func formatLeft(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	h := int(d.Hours())
	if h >= 24 {
		return fmt.Sprintf("%d j %d h", h/24, h%24)
	}
	return fmt.Sprintf("%d h %02d min", h, int(d.Minutes())%60)
}

// ascensionBannerH : hauteur du bandeau du capitaine de la semaine.
const ascensionBannerH = 70.0

// drawAscensionBanner : bandeau « Capitaine de la semaine » (onglet Améliorer).
func (g *Game) drawAscensionBanner(screen *ebiten.Image, x, y, w float64) {
	drawCard(screen, x, y, w, ascensionBannerH-8, true)
	info := g.asc.info
	if info == nil {
		drawText(screen, "Capitaine de la semaine : chargement…", bodyFace(14, true), x+16, y+20, themeMuted, alignLeft)
		return
	}
	tx := x + 16
	ps := ascensionBannerH - 20
	if drawPortrait(screen, info.Week.TemplateID, x+8, y+6, ps, rarityColor(info.Week.Rarity), 1) {
		tx = x + 8 + ps + 14
	}
	title := "Capitaine de la semaine : " + info.Week.Name
	if info.Forced {
		title += " (triche dev)"
	}
	drawText(screen, title, bodyFace(16, true), tx, y+8, themeGold, alignLeft)
	// Stock à droite, mesuré : le sous-titre s'arrête avant (il le
	// chevauchait sur téléphone).
	haveFace := bodyFace(13, true)
	have := fmt.Sprintf("Larmes : %d  ·  Cœurs : %d", info.Tears, info.Hearts)
	haveW := textWidth(have, haveFace)
	drawText(screen, have, haveFace, x+w-16, y+34, themeText, alignRight)
	sub := fmt.Sprintf("En vedette · encore %s · ensuite : %s", formatLeft(time.Until(info.EndsAt)), info.Next.Name)
	subW := (x + w - 16 - haveW - 24) - tx
	if subW > 40 {
		drawText(screen, ellipsize(sub, bodyFace(13, false), subW), bodyFace(13, false), tx, y+34, themeMuted, alignLeft)
	}
}

// ascendCostText : « 80 fragments · 30 Larmes · 20 000 or ».
func ascendCostText(c *client.AscensionCost) string {
	if c == nil {
		return ""
	}
	parts := []string{fmt.Sprintf("%d fragments", c.Shards)}
	if c.Tears > 0 {
		parts = append(parts, fmt.Sprintf("%d Larmes", c.Tears))
	}
	if c.Hearts > 0 {
		parts = append(parts, fmt.Sprintf("%d Cœur%s", c.Hearts, map[bool]string{true: "s"}[c.Hearts > 1]))
	}
	if c.Gold > 0 {
		parts = append(parts, formatThousands(c.Gold)+" or")
	}
	return strings.Join(parts, " · ")
}

// drawAscendRow : partie droite d'une ligne de l'onglet Améliorer pour un
// capitaine dont les étoiles sont pleines. tx = début du texte, btn = bouton.
func (g *Game) drawAscendRow(screen *ebiten.Image, c client.Captain, tx, y, textW float64, btn hudRect) {
	if c.AscendTo == "" {
		drawLabel(screen, "Rareté maximale atteinte", tx, y+30, 13, true, starColorFor("lr"))
		return
	}
	head := "Élever en " + rarityLabel(c.AscendTo)
	drawText(screen, head, bodyFace(13, true), tx, y+12, rarityColor(c.AscendTo), alignLeft)
	drawText(screen, ellipsize(ascendCostText(c.AscendCost), bodyFace(12, false), textW), bodyFace(12, false), tx, y+32, themeText, alignLeft)
	reason, clr := "Prêt à monter !", color.Color(themeGreen)
	if !c.CanAscend {
		reason, clr = c.AscendReason, themeOrange
	}
	drawText(screen, ellipsize(reason, bodyFace(12, true), textW), bodyFace(12, true), tx, y+50, clr, alignLeft)

	kind, label := btnDisabled, "Élever"
	if c.CanAscend {
		kind = btnPrimary
		if g.asc.confirmID == c.ID.String() && time.Now().Before(g.asc.confirmTill) {
			kind, label = btnDanger, "Confirmer ?"
		}
	}
	drawButton(screen, btn.x, btn.y, btn.w, btn.h, label, kind)
}

// clickAscend : clic sur « Élever » (1er clic = confirmer, 2e = monter).
func (g *Game) clickAscend(c client.Captain) {
	if !c.CanAscend {
		if c.AscendReason != "" {
			g.showToast(c.AscendReason)
		}
		return
	}
	id := c.ID.String()
	if g.asc.confirmID != id || time.Now().After(g.asc.confirmTill) {
		g.asc.confirmID, g.asc.confirmTill = id, time.Now().Add(4*time.Second)
		return
	}
	g.asc.confirmID = ""
	g.ui.CaptainUIBusy = true
	go func() {
		msg, info, err := g.api.AscendCaptain(id)
		g.ui.CaptainUIBusy = false
		if err != nil {
			g.showToast(friendlyError(err))
			return
		}
		if info != nil {
			g.asc.info = info
		}
		g.showToast(msg)
		g.loadCaptainsForUI()
		g.refreshStatusSoon()
	}()
}
