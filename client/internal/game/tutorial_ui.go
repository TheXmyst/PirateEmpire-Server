package game

import (
	"fmt"
	"image/color"
	"math"
	"strings"
	"time"

	"github.com/TheXmyst/Sea-Dogs/client/internal/client"
	"github.com/google/uuid"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
)

// tutorial_ui.go : le tutoriel d'introduction.
//
// Le serveur dit où en est le joueur (GET /tutorial, toutes les 3 s) ; ce
// fichier dessine par-dessus tout le reste :
//   - la bulle du Quartier-maître Barnaby (portrait, texte, « Passer ») ;
//   - l'élément à toucher, entouré d'un cadre doré qui pulse et montré par une
//     flèche qui rebondit ;
//   - en phase 1 (guidée), quand aucune fenêtre n'est ouverte, le reste de
//     l'écran est assombri et les clics sur l'île ou la barre du bas sont
//     bloqués, sauf sur la cible.
//
// Les cibles : chaque bouton utile appelle tutMark("nom", rect) pendant qu'il
// se dessine (dock.build, build.Scierie, timer.free…). L'étape donne une
// liste de noms, du plus précis au plus général : le premier présent à
// l'écran est montré. Si aucun n'est visible, rien n'est bloqué.

const tutorialPollEvery = 3 * time.Second

type tutorialUI struct {
	data      *client.TutorialResponse
	playerID  uuid.UUID
	busy      bool
	lastFetch time.Time

	shown     map[string]hudRect // cibles de la dernière image dessinée
	skipArmed time.Time          // « Passer » demande une confirmation
	nudgeTill time.Time          // clic bloqué : la cible clignote
	collapsed bool               // bulle repliée (juste le portrait)

	toast     string
	toastTill time.Time
}

// Cibles de l'image en cours (remplies pendant Draw).
var tutFrameTargets = map[string]hudRect{}

// tutMark : un bouton que le tuto peut montrer. À appeler en le dessinant.
func tutMark(name string, r hudRect) {
	if !inDraw || r.w <= 0 || r.h <= 0 {
		return
	}
	if _, ok := tutFrameTargets[name]; !ok { // le premier dessiné gagne
		tutFrameTargets[name] = r
	}
}

var guidePortrait *ebiten.Image
var guidePortraitTried bool

func (g *Game) guidePortrait() *ebiten.Image {
	if !guidePortraitTried && loadImage != nil {
		guidePortraitTried = true
		guidePortrait = loadImage("resources/images/guide_barnaby.png")
	}
	return guidePortrait
}

// ---------------------------------------------------------------------------
// Données

func (t *tutorialUI) step() *client.TutorialStep {
	if t.data == nil || t.data.Done {
		return nil
	}
	return t.data.Step
}

func (g *Game) tutorialActive() bool {
	return (g.state == StatePlaying || g.state == StateWorldMap) && g.player != nil && g.tut.step() != nil
}

func (g *Game) pollTutorial() {
	if g.player == nil || g.state == StateLogin {
		return
	}
	t := &g.tut
	if t.playerID != g.player.ID {
		*t = tutorialUI{playerID: g.player.ID}
	}
	if t.data != nil && t.data.Done {
		return // fini : plus besoin de demander
	}
	if !t.busy && time.Since(t.lastFetch) >= tutorialPollEvery {
		t.busy = true
		t.lastFetch = time.Now()
		go func() {
			defer func() { t.busy = false }()
			data, err := g.api.GetTutorial()
			if err != nil {
				return // vieux serveur ou coupure : on réessaie plus tard
			}
			g.applyTutorial(data)
		}()
	}
}

// applyTutorial : nouvelle réponse du serveur (appelé depuis une goroutine).
func (g *Game) applyTutorial(data *client.TutorialResponse) {
	t := &g.tut
	t.data = data
	if len(data.Completed) > 0 {
		msg := "Bien joué, capitaine !"
		if data.Granted != nil {
			if txt := tutorialRewardText(*data.Granted); txt != "" {
				msg += " " + txt
			}
			// Récompense donnée : les ressources et la flotte changent.
			go g.refreshStatusSoon()
			g.inv.lastFetch = time.Time{}
		}
		t.toast = msg
		t.toastTill = time.Now().Add(5 * time.Second)
		t.collapsed = false
	}
}

func tutorialRewardText(r client.TutorialReward) string {
	parts := []string{}
	if txt := rewardText(r.QuestReward); txt != "" {
		parts = append(parts, txt)
	}
	if r.Ship != "" {
		parts = append(parts, "un "+shipDisplayName(r.Ship)+" offert")
	}
	return strings.Join(parts, ", ")
}

func shipDisplayName(t string) string {
	switch t {
	case "sloop":
		return "Sloop"
	case "brigantine":
		return "Brigantin"
	case "frigate":
		return "Frégate"
	case "galleon":
		return "Galion"
	case "manowar":
		return "Vaisseau de guerre"
	}
	return t
}

func (g *Game) tutorialAction(skip bool) {
	t := &g.tut
	st := t.step()
	if t.busy || st == nil {
		return
	}
	t.busy = true
	go func() {
		defer func() { t.busy = false }()
		var data *client.TutorialResponse
		var err error
		if skip {
			data, err = g.api.SkipTutorial()
		} else {
			data, err = g.api.AdvanceTutorial(st.ID)
		}
		if err != nil {
			g.showError = true
			g.errorMessage = friendlyError(err)
			g.errorDebounce = 60
			return
		}
		t.lastFetch = time.Now()
		if skip && len(data.Completed) == 0 {
			data.Completed = []string{"skip"}
		}
		g.applyTutorial(data)
		if data.Done {
			t.toast = "Tutoriel terminé ! " + strings.TrimPrefix(t.toast, "Bien joué, capitaine ! ")
		}
	}()
}

// ---------------------------------------------------------------------------
// Mise en page

type tutLayout struct {
	bubble, portrait, skip, done hudRect
	lines                        []string
	hasDone                      bool
	// compact : une fenêtre est ouverte, la bulle se fait petite dans le
	// coin en bas (sans le lien « Passer », qui reste sur la grande bulle).
	compact bool
	face    text.Face
	lineH   float64
}

const tutPad = 14.0

func (g *Game) tutLayout(target *hudRect) tutLayout {
	st := g.tut.step()
	sw, sh := float64(g.screenWidth), float64(g.screenHeight)
	var L tutLayout
	if st == nil {
		return L
	}
	L.compact = g.IsModalOpen()
	port, w := 76.0, math.Min(640, sw-32)
	L.face, L.lineH = bodyFace(15, false), 21
	if L.compact {
		port, w = 52, math.Min(340, sw-32)
		L.face, L.lineH = bodyFace(13, false), 18
	}
	if g.tut.collapsed {
		w = port + 2*tutPad
	} else {
		L.lines = wrapText(frenchSpaces(st.Text), L.face, w-port-3*tutPad)
	}
	h := tutPad + 22 + float64(len(L.lines))*L.lineH + tutPad
	if !L.compact {
		h += 8 + 30
	}
	if g.tut.collapsed || h < port+2*tutPad {
		h = port + 2*tutPad
	}
	if L.compact && st.Manual && !g.tut.collapsed {
		h += 44 // le bouton Terminer sous le texte
	}

	var x, y float64
	if L.compact {
		// Fenêtre ouverte (centrée) : petite bulle dans le coin en bas.
		x, y = 10, sh-h-10
		if target != nil && overlaps(hudRect{x, y, w, h}, *target) {
			x = sw - 10 - w
		}
	} else {
		x = sw/2 - w/2
		y = g.dockRect().y - h - 64 // place pour la flèche qui montre la barre du bas
		if target != nil && overlaps(hudRect{x, y, w, h}, *target) {
			y = hudMargin + topBarH + 64
		}
	}
	L.bubble = hudRect{x, y, w, h}
	L.portrait = hudRect{x + tutPad, y + tutPad, port, port}
	if !g.tut.collapsed && !L.compact {
		by := y + h - tutPad - 28
		L.skip = hudRect{x + w - tutPad - 150, by, 150, 28}
	}
	if !g.tut.collapsed && st.Manual {
		L.hasDone = true
		L.done = hudRect{x + port + 2*tutPad, y + h - tutPad - 32, 150, 36}
	}
	return L
}

// frenchSpaces : espaces insécables autour des guillemets et avant ! ? : pour
// que « Construire » ne soit jamais coupé en fin de ligne.
var frenchSpaceReplacer = strings.NewReplacer("« ", "«\u00a0", " »", "\u00a0»", " !", "\u00a0!", " ?", "\u00a0?", " :", "\u00a0:")

func frenchSpaces(s string) string { return frenchSpaceReplacer.Replace(s) }

func overlaps(a, b hudRect) bool {
	return a.x < b.x+b.w && b.x < a.x+a.w && a.y < b.y+b.h && b.y < a.y+a.h
}

// tutTarget : la cible de l'étape visible à la dernière image.
func (g *Game) tutTarget() (hudRect, bool) {
	st := g.tut.step()
	if st == nil {
		return hudRect{}, false
	}
	for _, name := range st.Targets {
		if r, ok := g.tut.shown[name]; ok {
			return r, true
		}
	}
	return hudRect{}, false
}

// tutBlocking : phase 1, aucune fenêtre ouverte, une cible à l'écran.
func (g *Game) tutBlocking() bool {
	st := g.tut.step()
	if st == nil || st.Phase != 1 || g.state != StatePlaying || g.IsModalOpen() {
		return false
	}
	_, ok := g.tutTarget()
	return ok
}

// ---------------------------------------------------------------------------
// Clics (appelé au début de chaque Update, avant le reste du jeu)

// consumeClick : le clic de cette image ne va pas plus loin.
func consumeClick() {
	pointer.justPressed = false
	pointer.justDown = false
	pointer.mouseConsumed = true
	pointer.mouseDown = false
}

func (g *Game) updateTutorial() {
	g.pollTutorial()
	if !g.tutorialActive() || !isMouseJustPressed(ebiten.MouseButtonLeft) {
		return
	}
	mx, my := cursorPositionF()
	target, hasTarget := g.tutTarget()
	var tp *hudRect
	if hasTarget {
		tp = &target
	}
	L := g.tutLayout(tp)
	t := &g.tut
	switch {
	case L.portrait.has(mx, my):
		t.collapsed = !t.collapsed
		consumeClick()
		return
	case !t.collapsed && !L.compact && L.skip.has(mx, my):
		if time.Since(t.skipArmed) < 4*time.Second {
			t.skipArmed = time.Time{}
			g.tutorialAction(true)
		} else {
			t.skipArmed = time.Now()
		}
		consumeClick()
		return
	case L.hasDone && L.done.has(mx, my):
		g.tutorialAction(false)
		consumeClick()
		return
	case !t.collapsed && L.bubble.has(mx, my):
		consumeClick()
		return
	}
	if !g.tutBlocking() || target.has(mx, my) {
		return
	}
	// Phase guidée : on laisse les panneaux du haut (ressources, quêtes, En
	// cours, chat, boutons ronds), mais pas l'île ni les autres boutons du bas.
	if g.dockRect().has(mx, my) || !g.hudHit(mx, my) {
		t.nudgeTill = time.Now().Add(700 * time.Millisecond)
		consumeClick()
	}
}

// ---------------------------------------------------------------------------
// Dessin (par-dessus tout, à la fin de Draw)

func (g *Game) drawTutorial(screen *ebiten.Image) {
	t := &g.tut
	t.shown = tutFrameTargets
	tutFrameTargets = map[string]hudRect{}
	if g.state != StatePlaying && g.state != StateWorldMap {
		return
	}
	g.drawTutorialToast(screen)
	st := t.step()
	if st == nil {
		return
	}
	target, hasTarget := g.tutTarget()
	var tp *hudRect
	if hasTarget {
		tp = &target
	}
	now := float64(time.Now().UnixMilli()) / 1000

	if hasTarget {
		pad := 6.0
		r := hudRect{target.x - pad, target.y - pad, target.w + 2*pad, target.h + 2*pad}
		if g.tutBlocking() {
			// Assombrir tout sauf la cible.
			sw, sh := float32(g.screenWidth), float32(g.screenHeight)
			dim := color.RGBA{0, 0, 0, 120}
			x0, y0, x1, y1 := float32(r.x), float32(r.y), float32(r.x+r.w), float32(r.y+r.h)
			vector.DrawFilledRect(screen, 0, 0, sw, y0, dim, false)
			vector.DrawFilledRect(screen, 0, y1, sw, sh-y1, dim, false)
			vector.DrawFilledRect(screen, 0, y0, x0, y1-y0, dim, false)
			vector.DrawFilledRect(screen, x1, y0, sw-x1, y1-y0, dim, false)
		}
		pulse := 0.5 + 0.5*math.Sin(now*5)
		if time.Now().Before(t.nudgeTill) {
			pulse = 0.5 + 0.5*math.Sin(now*30)
		}
		glow := color.RGBA{243, 207, 122, uint8(120 + 135*pulse)}
		strokeRoundRect(screen, r.x-2*pulse, r.y-2*pulse, r.w+4*pulse, r.h+4*pulse, 12, 3, glow)
		g.drawTutorialArrow(screen, r, now)
	}

	L := g.tutLayout(tp)
	b := L.bubble
	drawThemePanel(screen, b.x, b.y, b.w, b.h, 18)
	strokeRoundRect(screen, b.x, b.y, b.w, b.h, 18, 2, themeGold)
	p := L.portrait
	if img := g.guidePortrait(); img != nil {
		drawImgScaled(screen, img, p.x, p.y, p.w, p.h)
	} else {
		vector.DrawFilledCircle(screen, float32(p.x+p.w/2), float32(p.y+p.h/2), float32(p.w/2), color.RGBA{40, 70, 98, 255}, vecAA)
	}
	vector.StrokeCircle(screen, float32(p.x+p.w/2), float32(p.y+p.h/2), float32(p.w/2), 2, themeGold, vecAA)
	if t.collapsed {
		drawBadge(screen, p.x+p.w-4, p.y+6, 1)
		return
	}
	guide := g.tut.data.Guide
	if guide == "" {
		guide = "Quartier-maître"
	}
	tx := p.x + p.w + tutPad
	titleSize := 18.0
	if L.compact {
		titleSize = 15
	}
	drawText(screen, guide, titleFace(titleSize), tx, b.y+tutPad-2, themeGold, alignLeft)
	if !L.compact {
		drawText(screen, fmt.Sprintf("Étape %d / %d", g.tut.data.Index, g.tut.data.Total), bodyFace(12, true), b.x+b.w-tutPad, b.y+tutPad+2, themeMuted, alignRight)
	}
	ty := b.y + tutPad + 24
	for _, l := range L.lines {
		drawText(screen, l, L.face, tx, ty, themeText, alignLeft)
		ty += L.lineH
	}
	if L.hasDone {
		kind := btnPrimary
		if t.busy {
			kind = btnDisabled
		}
		drawButton(screen, L.done.x, L.done.y, L.done.w, L.done.h, "Terminer", kind)
	}
	if L.compact {
		return
	}
	skipLabel, skipClr := "Passer le tutoriel", color.Color(themeMuted)
	if time.Since(t.skipArmed) < 4*time.Second {
		skipLabel, skipClr = "Sûr ? Touche encore", themeOrange
	}
	drawText(screen, skipLabel, bodyFace(13, true), L.skip.x+L.skip.w, L.skip.y+6, skipClr, alignRight)
}

// drawTutorialArrow : une flèche dorée qui rebondit vers la cible.
func (g *Game) drawTutorialArrow(screen *ebiten.Image, r hudRect, now float64) {
	bounce := 8 * math.Abs(math.Sin(now*4))
	cx := float32(r.x + r.w/2)
	down := r.y > 120 // cible assez bas : la flèche est au-dessus et pointe vers le bas
	var tip, base float32
	if down {
		tip = float32(r.y - 6 - bounce)
		base = tip - 26
	} else {
		tip = float32(r.y + r.h + 6 + bounce)
		base = tip + 26
	}
	var p vector.Path
	p.MoveTo(cx, tip)
	p.LineTo(cx-18, base)
	p.LineTo(cx-7, base)
	stem := base - 22
	if !down {
		stem = base + 22
	}
	p.LineTo(cx-7, stem)
	p.LineTo(cx+7, stem)
	p.LineTo(cx+7, base)
	p.LineTo(cx+18, base)
	p.Close()
	drawPath(screen, &p, themeGold, 0)
	drawPath(screen, &p, themeInk, 2)
}

func (g *Game) drawTutorialToast(screen *ebiten.Image) {
	t := &g.tut
	if t.toast == "" || time.Now().After(t.toastTill) {
		return
	}
	f := bodyFace(15, true)
	msg := ellipsize(t.toast, f, float64(g.screenWidth)-80)
	w := textWidth(msg, f) + 40
	x := float64(g.screenWidth)/2 - w/2
	y := hudMargin + topBarH + 60 // sous le bandeau des quêtes
	drawThemePanel(screen, x, y, w, 42, 21)
	strokeRoundRect(screen, x, y, w, 42, 21, 2, themeGold)
	drawText(screen, msg, f, x+20, y+11, themeGreen, alignLeft)
}
