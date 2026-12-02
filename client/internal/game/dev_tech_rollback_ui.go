package game

import (
	"fmt"
	"image/color"
	"strings"
	"unicode/utf8"

	"github.com/TheXmyst/Sea-Dogs/client/internal/client"
	"github.com/hajimehoshi/ebiten/v2"
)

// =============================================================================
//  MENU DEV : REMISE À NIVEAU DES TECHNOS  (dev_tech_rollback_ui.go)
// =============================================================================
//
// Retire les technos d'un joueur (ou de tous) qui dépassent le niveau de son
// Académie / Hôtel de Ville, et les rembourse en caisses dans le Sac. Le
// serveur fait tout (POST /admin/tech-rollback) :
//   - « Aperçu » montre ce qui changerait, sans rien modifier ;
//   - « Appliquer » n'est possible qu'après un aperçu du même pseudo.
// =============================================================================

var devTechScroll float64

type devTechLine struct {
	text string
	clr  color.Color
	bold bool
}

// devTechTarget : le pseudo tapé, sans espaces autour (vide = tous).
func (g *Game) devTechTarget() string { return strings.TrimSpace(g.ui.DevTechUser) }

// updateDevTechInput : saisie clavier du pseudo (PC). Sur téléphone, le
// clavier du navigateur remplit le champ directement (registerTextField).
func (g *Game) updateDevTechInput() {
	if !g.showDevMenu || !g.ui.DevTechView || !g.ui.DevTechFocus {
		return
	}
	for _, r := range ebiten.AppendInputChars(nil) {
		if utf8.RuneCountInString(g.ui.DevTechUser) < 20 {
			g.ui.DevTechUser += string(r)
		}
	}
	if isKeyJustPressed(ebiten.KeyBackspace) && len(g.ui.DevTechUser) > 0 {
		_, size := utf8.DecodeLastRuneInString(g.ui.DevTechUser)
		g.ui.DevTechUser = g.ui.DevTechUser[:len(g.ui.DevTechUser)-size]
	}
	if isKeyJustPressed(ebiten.KeyEnter) {
		g.ui.DevTechFocus = false
		g.devTechRun(false)
	}
}

func (g *Game) devTechCanApply() bool {
	r := g.ui.DevTechResult
	return r != nil && !r.Applied && g.ui.DevTechPreviewFor == g.devTechTarget() && devTechHasWork(r)
}

func devTechHasWork(r *client.TechRollbackResult) bool {
	for _, p := range r.Players {
		if len(p.Removed) > 0 || p.CancelledResearch != nil {
			return true
		}
	}
	return false
}

// drawDevTechRollback dessine la vue dans le panneau du menu dev.
func (g *Game) drawDevTechRollback(screen *ebiten.Image, panelX, panelY, panelW, panelH float64,
	btn func(x, y, bw, bh float64, label string, kind buttonKind) bool) {

	x0 := panelX + 20
	w := panelW - 40
	y := panelY + 80
	btnH, gap := 30.0, 10.0

	uiSubtitle(screen, "Remise à niveau des technos", int(x0), int(y))
	if btn(panelX+panelW-20-110, y-4, 110, 28, "Retour", btnSecondary) {
		g.ui.DevTechView = false
		g.ui.DevTechFocus = false
		return
	}
	y += 30
	drawText(screen, "Retire les technos au-dessus de l'Académie (et de l'HdV) et les", bodyFace(12, false), x0, y, themeMuted, alignLeft)
	y += 16
	drawText(screen, "rembourse en caisses dans le Sac. Pseudo vide = tous les joueurs.", bodyFace(12, false), x0, y, themeMuted, alignLeft)
	y += 26

	// Champ pseudo.
	fieldW := w
	registerTextField(textField{id: "dev-tech-user", x: x0, y: y, w: fieldW, h: 34,
		value: &g.ui.DevTechUser, focused: g.ui.DevTechFocus, label: "Pseudo du joueur (vide = tous)"})
	drawInputField(screen, x0, y, fieldW, 34, g.ui.DevTechUser, "Pseudo du joueur (vide = tous)", g.ui.DevTechFocus)
	if isMouseJustPressed(ebiten.MouseButtonLeft) {
		g.ui.DevTechFocus = isHovered(x0, y, fieldW, 34)
	}
	y += 34 + gap

	// Boutons.
	halfW := (w - gap) / 2
	target := g.devTechTarget()
	previewLabel := "Aperçu : tous les joueurs"
	if target != "" {
		previewLabel = "Aperçu : " + target
	}
	if btn(x0, y, halfW, btnH, ellipsize(previewLabel, bodyFace(13, true), halfW-20), btnPrimary) {
		g.ui.DevTechFocus = false
		g.devTechRun(false)
	}
	applyKind := btnDanger
	if !g.devTechCanApply() {
		applyKind = btnDisabled
	}
	if btn(x0+halfW+gap, y, halfW, btnH, "Appliquer", applyKind) && g.devTechCanApply() {
		g.ui.DevTechFocus = false
		g.devTechRun(true)
	}
	y += btnH + 8
	hint := "Fais d'abord un aperçu, puis Appliquer."
	switch {
	case g.ui.DevActionBusy:
		hint = "Envoi au serveur…"
	case g.devTechCanApply():
		hint = "Aperçu prêt : Appliquer fera exactement ces changements."
	case g.ui.DevTechResult != nil && g.ui.DevTechResult.Applied:
		hint = "Appliqué. Les joueurs trouvent leurs caisses dans le Sac."
	}
	drawText(screen, hint, bodyFace(12, true), x0, y, themeOrange, alignLeft)
	y += 22

	// Résultat (défilant).
	areaH := panelY + panelH - 16 - y
	drawInset(screen, x0, y, w, areaH)
	lines := g.devTechLines(w - 30)
	if g.ui.DevTechError != "" {
		lines = append([]devTechLine{{"Échec : " + g.ui.DevTechError, color.RGBA{235, 90, 70, 255}, true}}, lines...)
	}
	if len(lines) == 0 {
		drawText(screen, "Rien pour l'instant.", bodyFace(12, false), x0+12, y+10, themeMuted, alignLeft)
		return
	}
	lineH := 18.0
	contentH := float64(len(lines))*lineH + 16
	scrollRegion(screen, &devTechScroll, x0, y, w, areaH, contentH)
	view := clipTo(screen, x0, y, w, areaH)
	for i, l := range lines {
		ly := y + 8 + float64(i)*lineH - devTechScroll
		if ly+lineH < y || ly > y+areaH {
			continue
		}
		drawText(view, l.text, bodyFace(12, l.bold), x0+12, ly, l.clr, alignLeft)
	}
}

func devTechAmounts(m map[string]float64) string {
	var parts []string
	for _, r := range []struct{ id, name string }{{"wood", "bois"}, {"stone", "pierre"}, {"gold", "or"}, {"rum", "rhum"}} {
		if v := m[r.id]; v > 0 {
			parts = append(parts, formatThousands(v)+" "+r.name)
		}
	}
	return strings.Join(parts, " · ")
}

func devTechNames(ts []client.TechRollbackTech) string {
	names := make([]string, len(ts))
	for i, t := range ts {
		names[i] = t.Name
	}
	return strings.Join(names, ", ")
}

// devTechLines : le résultat en lignes de texte (coupées à maxW).
func (g *Game) devTechLines(maxW float64) []devTechLine {
	r := g.ui.DevTechResult
	if r == nil {
		return nil
	}
	var out []devTechLine
	add := func(s string, clr color.Color, bold bool, indent string) {
		for i, part := range wrapText(s, bodyFace(12, bold), maxW-20) {
			if i > 0 || indent != "" {
				part = indent + part
			}
			out = append(out, devTechLine{part, clr, bold})
		}
	}
	add(r.Message, themeGold, true, "")
	for _, p := range r.Players {
		out = append(out, devTechLine{"", themeText, false})
		add(fmt.Sprintf("%s · Académie %d · HdV %d", p.Username, p.Academy, p.TownHall), themeText, true, "")
		if len(p.Removed) > 0 {
			add(fmt.Sprintf("Retirées (%d) : %s", len(p.Removed), devTechNames(p.Removed)), themeText, false, "   ")
		}
		if p.CancelledResearch != nil {
			add("Recherche annulée : "+p.CancelledResearch.Name, themeText, false, "   ")
		}
		if len(p.KeptAtSea) > 0 {
			add("Gardée pour l'instant (flotte en mer) : "+devTechNames(p.KeptAtSea)+". Relance plus tard.", themeOrange, false, "   ")
		}
		if p.ShipsToPort > 0 {
			add(fmt.Sprintf("%d navire(s) renvoyé(s) au port", p.ShipsToPort), themeText, false, "   ")
		}
		if s := devTechAmounts(p.Refund); s != "" {
			add("Remboursement : "+s, themeText, false, "   ")
		}
		if s := devTechAmounts(p.StorageOverflow); s != "" {
			add("Excédent d'entrepôt mis en caisses : "+s, themeText, false, "   ")
		}
	}
	return out
}

func (g *Game) devTechRun(apply bool) {
	if g.ui.DevActionBusy {
		return
	}
	target := g.devTechTarget()
	g.ui.DevActionBusy = true
	g.ui.DevTechError = ""
	go func() {
		defer func() { g.ui.DevActionBusy = false }()
		res, err := g.api.AdminTechRollback(target, apply)
		if err != nil {
			g.ui.DevTechError = err.Error()
			if strings.Contains(err.Error(), "404") {
				g.ui.DevTechError += " (serveur pas encore à jour ?)"
			}
			return
		}
		devTechScroll = 0
		g.ui.DevTechResult = res
		g.ui.DevTechPreviewFor = target
		if apply {
			who := target
			if who == "" {
				who = "tous les joueurs"
			}
			g.addDevLog("Technos remises à niveau : " + who)
			g.refreshStatusAfterDevAction()
		}
	}()
}
