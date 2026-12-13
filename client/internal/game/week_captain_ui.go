package game

// =============================================================================
//  CAPITAINE DE LA SEMAINE  (week_captain_ui.go, 13/12/2026)
// =============================================================================
//
// Une bannière qui s'ouvre toute seule à la première connexion du jour
// (le serveur s'en souvient : GET /ascension show_popup, POST
// /ascension/popup-seen), et un bouton rond avec son portrait à côté de la
// Boutique pour la rouvrir.
//
// Le capitaine est dessiné en pied s'il a son image
// (resources/assets/captains/full/<template_id>.png, PNG détouré, il dépasse
// du cadre par le haut), sinon son portrait carré. Nom, rareté, talent,
// fragments et dates viennent du serveur : la bannière est juste chaque
// semaine sans rien redessiner.
// =============================================================================

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
)

// weekCaptainUI : état de la bannière.
type weekCaptainUI struct {
	playerID  string
	open      bool
	nextFetch time.Time
	fetching  bool
}

// weekCaptainRefresh : on relit le capitaine de la semaine de temps en
// temps (minuit : nouvelle bannière ; lundi : nouveau capitaine).
const weekCaptainRefresh = 10 * time.Minute

// updateWeekCaptain : chargement et ouverture automatique (une fois par
// jour, quand l'île est affichée sans autre fenêtre ni tutoriel).
func (g *Game) updateWeekCaptain() {
	w := &g.weekCpt
	if g.player == nil || g.state == StateLogin {
		if w.playerID != "" {
			*w = weekCaptainUI{}
		}
		return
	}
	if id := g.player.ID.String(); w.playerID != id {
		*w = weekCaptainUI{playerID: id}
		g.asc.info = nil
	}
	info := g.asc.info
	due := info == nil || time.Now().After(w.nextFetch) || time.Now().After(info.EndsAt)
	if due && !w.fetching {
		w.fetching = true
		w.nextFetch = time.Now().Add(weekCaptainRefresh)
		go func() {
			defer func() { w.fetching = false }()
			if inf, err := g.api.GetAscension(); err == nil {
				g.asc.info = inf
			}
		}()
	}
	if info != nil && info.ShowPopup && info.Week.TemplateID != "" && !w.open &&
		g.state == StatePlaying && !g.IsModalOpen() && !g.tutorialActive() {
		info.ShowPopup = false
		w.open = true
		go func() { _ = g.api.SeenWeekPopup() }()
	}
}

// ---------------------------------------------------------------------------
// Images : capitaine en pied, portrait rond du bouton

var weekFullCache struct {
	sync.Mutex
	imgs    map[string]*ebiten.Image
	loading map[string]bool
}

// captainFullBody : l'image en pied d'un capitaine, ou nil (pas encore
// chargée, ou pas d'image : on dessine alors son portrait).
func captainFullBody(templateID string) *ebiten.Image {
	if templateID == "" {
		return nil
	}
	c := &weekFullCache
	c.Lock()
	defer c.Unlock()
	if c.imgs == nil {
		c.imgs, c.loading = map[string]*ebiten.Image{}, map[string]bool{}
	}
	if img, ok := c.imgs[templateID]; ok {
		return img
	}
	if !c.loading[templateID] {
		c.loading[templateID] = true
		go func() {
			var img *ebiten.Image
			if data, err := readAsset("resources/assets/captains/full/" + templateID + ".png"); err == nil {
				if dec, _, err := image.Decode(bytes.NewReader(data)); err == nil {
					img = ebiten.NewImageFromImage(dec)
				}
			}
			c.Lock()
			c.imgs[templateID] = img
			c.Unlock()
		}()
	}
	return nil
}

var roundPortraits = map[string]*ebiten.Image{}

// roundPortrait : le portrait découpé en rond (128 px), gardé en cache.
func roundPortrait(templateID string) *ebiten.Image {
	if img, ok := roundPortraits[templateID]; ok {
		return img
	}
	src := captainPortrait(templateID)
	if src == nil {
		return nil
	}
	const s = 128
	dst := ebiten.NewImage(s, s)
	vector.DrawFilledCircle(dst, s/2, s/2, s/2, color.White, true)
	op := &ebiten.DrawImageOptions{Blend: ebiten.BlendSourceIn}
	op.Filter = ebiten.FilterLinear
	b := src.Bounds()
	op.GeoM.Scale(s/float64(b.Dx()), s/float64(b.Dy()))
	dst.DrawImage(src, op)
	roundPortraits[templateID] = dst
	return dst
}

func drawRoundPortrait(screen *ebiten.Image, templateID string, cx, cy, r float64) bool {
	img := roundPortrait(templateID)
	if img == nil {
		return false
	}
	op := &ebiten.DrawImageOptions{}
	op.Filter = ebiten.FilterLinear
	op.GeoM.Scale(2*r/128, 2*r/128)
	op.GeoM.Translate(cx-r, cy-r)
	screen.DrawImage(img, op)
	return true
}

// Ciel du couchant (dégradé vertical) et voile sombre derrière le texte
// (dégradé horizontal), dessinés une fois.
var weekSky, weekShade *ebiten.Image

func weekGradients() (sky, shade *ebiten.Image) {
	if weekSky != nil {
		return weekSky, weekShade
	}
	type stop struct {
		t       float64
		r, g, b float64
	}
	stops := []stop{{0, 58, 33, 64}, {0.38, 138, 74, 58}, {0.58, 227, 154, 85}, {0.615, 242, 194, 122},
		{0.625, 39, 80, 106}, {0.8, 22, 50, 74}, {1, 14, 34, 51}}
	const n = 256
	px := make([]byte, 4*n)
	for i := 0; i < n; i++ {
		t := float64(i) / (n - 1)
		k := 0
		for k < len(stops)-2 && t > stops[k+1].t {
			k++
		}
		a, b := stops[k], stops[k+1]
		f := math.Max(0, math.Min(1, (t-a.t)/(b.t-a.t)))
		px[4*i] = byte(a.r + (b.r-a.r)*f)
		px[4*i+1] = byte(a.g + (b.g-a.g)*f)
		px[4*i+2] = byte(a.b + (b.b-a.b)*f)
		px[4*i+3] = 255
	}
	weekSky = ebiten.NewImage(1, n)
	weekSky.WritePixels(px)
	sh := make([]byte, 4*n)
	for i := 0; i < n; i++ {
		t := float64(i) / (n - 1)
		a := 0.0
		switch {
		case t > 0.55:
			a = 0.88
		case t > 0.3:
			a = 0.88 * (t - 0.3) / 0.25
		}
		// Prémultiplié : brun très sombre.
		sh[4*i] = byte(20 * a)
		sh[4*i+1] = byte(12 * a)
		sh[4*i+2] = byte(6 * a)
		sh[4*i+3] = byte(255 * a)
	}
	weekShade = ebiten.NewImage(n, 1)
	weekShade.WritePixels(sh)
	return weekSky, weekShade
}

func drawStretched(screen, img *ebiten.Image, x, y, w, h float64) {
	b := img.Bounds()
	op := &ebiten.DrawImageOptions{}
	op.Filter = ebiten.FilterLinear
	op.GeoM.Scale(w/float64(b.Dx()), h/float64(b.Dy()))
	op.GeoM.Translate(x, y)
	screen.DrawImage(img, op)
}

// ---------------------------------------------------------------------------
// Géométrie (partagée par le dessin et les clics)

type weekCaptainLayout struct {
	win          hudRect
	close        hudRect
	later, view  hudRect
	textX, textW float64
	full         *ebiten.Image
	figX, figY   float64 // image en pied : coin haut gauche
	figW, figH   float64
	portrait     hudRect // sans image en pied
}

func (g *Game) weekCaptainLayout() weekCaptainLayout {
	var L weekCaptainLayout
	sw, sh := float64(g.screenWidth), float64(g.screenHeight)
	w := math.Min(1060, sw-60)
	h := math.Min(430, sh-130)
	// Le capitaine dépasse du cadre par le haut : le cadre descend un peu.
	y := (sh-h)/2 + math.Min(70, (sh-h)/2-14)
	L.win = hudRect{(sw - w) / 2, y, w, h}
	L.close = hudRect{L.win.x + w - 46, L.win.y + 12, 32, 32}
	info := g.asc.info
	if info != nil {
		L.full = captainFullBody(info.Week.TemplateID)
	}
	if L.full != nil {
		b := L.full.Bounds()
		L.figH = math.Min(h*1.34, y+h-8)
		L.figW = L.figH * float64(b.Dx()) / float64(b.Dy())
		L.figX = L.win.x + math.Max(10, w*0.2-L.figW/2)
		L.figY = y + h - L.figH - 2
		L.textX = L.figX + L.figW*0.92 + 20
	} else {
		ps := math.Min(h-80, w*0.3)
		L.portrait = hudRect{L.win.x + 40, y + (h-ps)/2, ps, ps}
		L.textX = L.portrait.x + ps + 44
	}
	L.textX = math.Min(L.textX, L.win.x+w*0.44)
	L.textW = L.win.x + w - 40 - L.textX
	bw, bh := 200.0, 46.0
	L.view = hudRect{L.win.x + w - 36 - bw, y + h - bh - 24, bw, bh}
	L.later = hudRect{L.view.x - 14 - 150, L.view.y, 150, bh}
	return L
}

// ---------------------------------------------------------------------------
// Clics

func (g *Game) updateWeekCaptainUI() {
	w := &g.weekCpt
	if !w.open {
		return
	}
	if g.state != StatePlaying && g.state != StateWorldMap {
		w.open = false
		return
	}
	if g.settingsUI.open {
		return
	}
	defer capturePointer()
	if consumeEscape() {
		w.open = false
		return
	}
	if !isMouseJustPressed(ebiten.MouseButtonLeft) {
		return
	}
	mx, my := cursorPositionF()
	L := g.weekCaptainLayout()
	switch {
	case L.view.has(mx, my):
		w.open = false
		g.openCaptainUpgradeFromBag()
	case L.close.has(mx, my), L.later.has(mx, my):
		w.open = false
	}
}

// ---------------------------------------------------------------------------
// Dessin

func (g *Game) drawWeekCaptainUI(screen *ebiten.Image) {
	if !g.weekCpt.open || g.asc.info == nil {
		return
	}
	info := g.asc.info
	L := g.weekCaptainLayout()
	x, y, w, h := L.win.x, L.win.y, L.win.w, L.win.h
	drawDimBackground(screen, 150)
	scrollBlocker(0, 0, float64(g.screenWidth), float64(g.screenHeight))

	// Cadre : bois sombre, un seul filet doré.
	fillRoundRect(screen, x-5, y-5, w+10, h+10, 20, color.RGBA{28, 18, 10, 245})
	sky, shade := weekGradients()
	in := 3.0
	drawStretched(screen, sky, x+in, y+in, w-2*in, h-2*in)
	// Soleil couchant sur l'horizon, derrière le capitaine.
	sunX, sunY := x+w*0.24, y+h*0.6
	for i := 6; i >= 1; i-- {
		r := float32(h * 0.05 * float64(i))
		vector.DrawFilledCircle(screen, float32(sunX), float32(sunY), r, color.NRGBA{255, 200, 120, uint8(14 + 6*(6-i))}, vecAA)
	}
	vector.DrawFilledCircle(screen, float32(sunX), float32(sunY), float32(h*0.07), color.NRGBA{255, 240, 200, 230}, vecAA)
	drawStretched(screen, sky.SubImage(image.Rect(0, 160, 1, 256)).(*ebiten.Image), x+in, y+h*0.625, w-2*in, h*0.375-in)
	drawStretched(screen, shade, x+in, y+in, w-2*in, h-2*in)
	strokeRoundRect(screen, x, y, w, h, 16, 2, themeGold)

	// Le capitaine.
	if L.full != nil {
		op := &ebiten.DrawImageOptions{}
		op.Filter = ebiten.FilterLinear
		b := L.full.Bounds()
		op.GeoM.Scale(L.figW/float64(b.Dx()), L.figH/float64(b.Dy()))
		op.GeoM.Translate(L.figX+4, L.figY+8)
		op.ColorScale.Scale(0, 0, 0, 0.45) // ombre
		screen.DrawImage(L.full, op)
		op = &ebiten.DrawImageOptions{}
		op.Filter = ebiten.FilterLinear
		op.GeoM.Scale(L.figW/float64(b.Dx()), L.figH/float64(b.Dy()))
		op.GeoM.Translate(L.figX, L.figY)
		screen.DrawImage(L.full, op)
	} else if !drawPortrait(screen, info.Week.TemplateID, L.portrait.x, L.portrait.y, L.portrait.w, rarityColor(info.Week.Rarity), 1) {
		fillRoundRect(screen, L.portrait.x, L.portrait.y, L.portrait.w, L.portrait.h, 10, themePanel)
	}

	tx, tw := L.textX, L.textW
	cy := y + 26
	// « Capitaine de la semaine » entre deux filets.
	kf := titleFace(26)
	kick := "Capitaine de la semaine"
	kw := textWidth(kick, kf)
	mid := tx + tw/2
	drawText(screen, kick, kf, mid, cy, themeGold, alignCenter)
	lineY := float32(cy + 18)
	vector.StrokeLine(screen, float32(tx), lineY, float32(mid-kw/2-14), lineY, 1, themeGoldDim, false)
	vector.StrokeLine(screen, float32(mid+kw/2+14), lineY, float32(tx+tw), lineY, 1, themeGoldDim, false)
	cy += 44

	// Le nom, le plus grand possible.
	size := 58.0
	for size > 28 && textWidth(info.Week.Name, titleFace(size)) > tw {
		size -= 2
	}
	nf := titleFace(size)
	drawText(screen, info.Week.Name, nf, tx+2, cy+3, color.RGBA{90, 55, 15, 220}, alignLeft)
	drawText(screen, info.Week.Name, nf, tx, cy, color.RGBA{255, 241, 207, 255}, alignLeft)
	cy += size*1.05 + 10

	// Rareté + talent.
	cf := bodyFace(13, true)
	chip := strings.ToUpper(rarityLabel(info.Week.Rarity))
	cw := textWidth(chip, cf) + 22
	fillRoundRect(screen, tx, cy, cw, 26, 13, rarityColor(info.Week.Rarity))
	drawText(screen, chip, cf, tx+cw/2, cy+5, themeInk, alignCenter)
	if len(info.Week.EffectLines) > 0 {
		tf := bodyFace(14, false)
		drawText(screen, ellipsize("Talent : "+info.Week.EffectLines[0], tf, tw-cw-14), tf, tx+cw+12, cy+4, themeMuted, alignLeft)
	}
	cy += 42

	// Accroche LR.
	box := hudRect{tx, cy, tw, 60}
	fillRoundRect(screen, box.x, box.y, box.w, box.h, 12, color.NRGBA{224, 176, 74, 26})
	strokeRoundRect(screen, box.x, box.y, box.w, box.h, 12, 1, themeGoldDim)
	gx, gy, gr := box.x+34, box.y+box.h/2, 19.0
	gem := &vector.Path{}
	gem.MoveTo(float32(gx), float32(gy-gr))
	gem.LineTo(float32(gx+gr), float32(gy))
	gem.LineTo(float32(gx), float32(gy+gr))
	gem.LineTo(float32(gx-gr), float32(gy))
	gem.Close()
	drawPath(screen, gem, rarityColor("lr"), 0)
	drawPath(screen, gem, color.RGBA{243, 207, 114, 255}, 2)
	drawText(screen, "LR", titleFace(18), gx, gy-12, color.RGBA{255, 245, 214, 255}, alignCenter)
	drawText(screen, "Monte-le jusqu'en LR !", titleFace(24), gx+gr+16, box.y+7, themeGold, alignLeft)
	sf := bodyFace(12, false)
	drawText(screen, ellipsize("Ses fragments tombent sur les élites et dans les quêtes de la semaine", sf, tw-gr*2-60),
		sf, gx+gr+16, box.y+36, themeMuted, alignLeft)
	cy += box.h + 14

	// Fragments.
	pf := bodyFace(14, true)
	switch {
	case !info.Owned:
		drawText(screen, fmt.Sprintf("Fragments : %d", info.Shards), pf, tx, cy, themeText, alignLeft)
		drawText(screen, "Tu ne l'as pas encore : ses fragments sont gardés pour lui.", bodyFace(13, false), tx, cy+24, themeMuted, alignLeft)
	case info.NextRarity == "":
		drawText(screen, "Rareté maximale atteinte : bravo, capitaine !", pf, tx, cy, themeGreen, alignLeft)
	default:
		need := 0
		if c, ok := info.Steps[info.NextRarity]; ok {
			need = c.Shards
		}
		head := fmt.Sprintf("Fragments : %d / %d pour %s", info.Shards, need, rarityLabel(info.NextRarity))
		clr := color.Color(themeText)
		if need > 0 && info.Shards >= need {
			clr = themeGreen
		}
		drawText(screen, ellipsize(head, pf, tw), pf, tx, cy, clr, alignLeft)
		p := 1.0
		if need > 0 {
			p = math.Min(1, float64(info.Shards)/float64(need))
		}
		drawProgressBar(screen, tx, cy+24, math.Min(tw, 360), 9, p, rarityColor(info.NextRarity))
	}
	cy += 48

	// Fin de la semaine et capitaine suivant.
	left := "Se termine dans " + formatLeft(time.Until(info.EndsAt))
	drawText(screen, left, bodyFace(14, false), tx, L.view.y+12, themeMuted, alignLeft)
	if info.Next.Name != "" && L.later.x-tx-textWidth(left, bodyFace(14, false)) > 260 {
		nx := tx + textWidth(left, bodyFace(14, false)) + 26
		if drawRoundPortrait(screen, info.Next.TemplateID, nx+15, L.view.y+L.view.h/2, 15) {
			vector.StrokeCircle(screen, float32(nx+15), float32(L.view.y+L.view.h/2), 15, 1.5, themeGold, vecAA)
			nx += 38
		}
		nf := bodyFace(13, false)
		drawText(screen, ellipsize("Lundi : "+info.Next.Name, nf, L.later.x-nx-12), nf, nx, L.view.y+14, themeMuted, alignLeft)
	} else if info.Next.Name != "" {
		nf := bodyFace(13, false)
		drawText(screen, ellipsize("Lundi : "+info.Next.Name, nf, L.later.x-tx-12), nf, tx, L.view.y+32, themeMuted, alignLeft)
	}

	drawButton(screen, L.later.x, L.later.y, L.later.w, L.later.h, "Plus tard", btnSecondary)
	drawButton(screen, L.view.x, L.view.y, L.view.w, L.view.h, "Voir le capitaine", btnPrimary)
	drawCloseButton(screen, L.close.x+L.close.w/2, L.close.y+L.close.h/2, L.close.w/2)
}

// ---------------------------------------------------------------------------
// Bouton rond (à droite de la Boutique)

func (g *Game) weekButtonCircle() (cx, cy, r float64) {
	sx, sy, sr := g.shopButtonCircle()
	return sx + 2*sr + 12, sy, sr
}

func (g *Game) weekButtonVisible() bool {
	return g.asc.info != nil && g.asc.info.Week.TemplateID != ""
}

func (g *Game) weekButtonHit(x, y float64) bool {
	if !g.weekButtonVisible() {
		return false
	}
	cx, cy, r := g.weekButtonCircle()
	return math.Hypot(x-cx, y-cy) <= r+2
}

func (g *Game) drawWeekButton(screen *ebiten.Image) {
	if !g.weekButtonVisible() {
		return
	}
	info := g.asc.info
	cx, cy, r := g.weekButtonCircle()
	mx, my := cursorPositionF()
	hover := g.weekButtonHit(mx, my)
	vector.DrawFilledCircle(screen, float32(cx+1), float32(cy+3), float32(r), color.RGBA{0, 0, 0, 70}, vecAA)
	vector.DrawFilledCircle(screen, float32(cx), float32(cy), float32(r), color.RGBA{70, 40, 16, 235}, vecAA)
	if !drawRoundPortrait(screen, info.Week.TemplateID, cx, cy, r-3) {
		drawIcon(screen, "hat", cx, cy, r, themeGold)
	}
	if hover || g.weekCpt.open {
		vector.DrawFilledCircle(screen, float32(cx), float32(cy), float32(r), themePanelHi, vecAA)
	}
	vector.StrokeCircle(screen, float32(cx), float32(cy), float32(r), 2.5, rarityColor(info.Week.Rarity), vecAA)
	// Petit ruban « Semaine » sous le portrait.
	rf := bodyFace(10, true)
	rw := textWidth("SEMAINE", rf) + 12
	fillRoundRect(screen, cx-rw/2, cy+r-9, rw, 16, 8, themeGoldDark)
	drawText(screen, "SEMAINE", rf, cx, cy+r-8, themeInk, alignCenter)
	if hover && !pointer.usingTouch {
		label := "Capitaine de la semaine : " + info.Week.Name
		f := bodyFace(12, false)
		tw := textWidth(label, f)
		bx := math.Min(cx-tw/2-8, float64(g.screenWidth)-tw-24)
		fillRoundRect(screen, bx, cy+r+12, tw+16, 22, 8, themePanel)
		drawText(screen, label, f, bx+8, cy+r+15, themeText, alignLeft)
	}
}
