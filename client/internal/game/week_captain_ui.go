package game

// =============================================================================
//  CAPITAINE DE LA SEMAINE  (week_captain_ui.go, 13/12/2026)
// =============================================================================
//
// Une bannière qui s'ouvre toute seule à la première connexion du jour
// (le serveur s'en souvient : GET /ascension show_popup, POST
// /ascension/popup-seen). Ses objectifs sont dans le menu Événements
// (events_ui.go, bouton rond à côté de la Boutique).
//
// Le capitaine est dessiné en pied s'il a son image
// (resources/assets/captains/full/<template_id>.png, PNG détouré, il dépasse
// du cadre par le haut), sinon son portrait carré. Nom, rareté, talent,
// fragments et dates viennent du serveur : la bannière est juste chaque
// semaine sans rien redessiner.
//
// Habillage dessiné par Kevin (maquette + planche du 13/12) : les pièces
// sont dans resources/ui/week_banner/, posées dans le repère de sa maquette
// (1 868 x 842) puis réduites d'un bloc à l'écran.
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
// Pièces dessinées par Kevin (resources/ui/week_banner/, découpées de sa
// planche du 13/12). Une pièce absente n'est simplement pas dessinée.

var weekBanner = struct {
	sync.Mutex
	imgs map[string]*ebiten.Image
}{imgs: map[string]*ebiten.Image{}}

func weekBannerImage(name string) *ebiten.Image {
	weekBanner.Lock()
	defer weekBanner.Unlock()
	if img, ok := weekBanner.imgs[name]; ok {
		return img
	}
	var img *ebiten.Image
	if data, err := readAsset("resources/ui/week_banner/" + name + ".png"); err == nil {
		if dec, _, err := image.Decode(bytes.NewReader(data)); err == nil {
			img = ebiten.NewImageFromImage(dec)
		}
	}
	weekBanner.imgs[name] = img
	return img
}

// ---------------------------------------------------------------------------
// Géométrie (partagée par le dessin et les clics)
//
// La bannière est posée dans le repère de la maquette de Kevin (1 868 x 842)
// puis réduite d'un bloc à la taille de l'écran : PC et téléphone ont
// exactement la même mise en page.

const (
	weekDesignW = 1868.0
	weekDesignH = 842.0
)

type weekCaptainLayout struct {
	ox, oy, s   float64 // origine et échelle du repère de la maquette
	win         hudRect // cadre (à l'écran)
	close       hudRect
	later, view hudRect
}

// at : rectangle du repère de la maquette -> écran.
func (L weekCaptainLayout) at(x, y, w, h float64) hudRect {
	return hudRect{L.ox + x*L.s, L.oy + y*L.s, w * L.s, h * L.s}
}

func (g *Game) weekCaptainLayout() weekCaptainLayout {
	var L weekCaptainLayout
	sw, sh := float64(g.screenWidth), float64(g.screenHeight)
	L.s = math.Min(0.64, math.Min((sw-12)/weekDesignW, (sh-12)/weekDesignH))
	L.ox = (sw - weekDesignW*L.s) / 2
	L.oy = (sh - weekDesignH*L.s) / 2
	L.win = L.at(40, 55, 1760, 745)
	L.close = L.at(1712, 72, 84, 84)
	L.later = L.at(1052, 624, 240, 72)
	L.view = L.at(1306, 618, 300, 84)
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

// weekPart : dessine une pièce dans le repère de la maquette. h <= 0 garde
// les proportions de l'image. flipX/flipY : pièce retournée (coins du bas).
func (L weekCaptainLayout) part(screen *ebiten.Image, name string, x, y, w, h float64, flipX, flipY bool) {
	img := weekBannerImage(name)
	if img == nil {
		return
	}
	b := img.Bounds()
	iw, ih := float64(b.Dx()), float64(b.Dy())
	if h <= 0 {
		h = w * ih / iw
	}
	r := L.at(x, y, w, h)
	op := &ebiten.DrawImageOptions{}
	op.Filter = ebiten.FilterLinear
	sx, sy := r.w/iw, r.h/ih
	if flipX {
		op.GeoM.Scale(-1, 1)
		op.GeoM.Translate(iw, 0)
	}
	if flipY {
		op.GeoM.Scale(1, -1)
		op.GeoM.Translate(0, ih)
	}
	op.GeoM.Scale(sx, sy)
	op.GeoM.Translate(r.x, r.y)
	screen.DrawImage(img, op)
}

// partBar : barre étirée en largeur, bouts gardés (3 morceaux). fill < 1 :
// seulement le début de la barre (remplissage).
func (L weekCaptainLayout) partBar(screen *ebiten.Image, name string, x, y, w, h, capPx float64) {
	img := weekBannerImage(name)
	if img == nil {
		return
	}
	b := img.Bounds()
	iw, ih := float64(b.Dx()), float64(b.Dy())
	capW := capPx * h / ih // largeur du bout dans le repère
	seg := func(x0, x1 float64, dx, dw float64) {
		sub := img.SubImage(image.Rect(int(x0), 0, int(x1), int(ih))).(*ebiten.Image)
		r := L.at(dx, y, dw, h)
		op := &ebiten.DrawImageOptions{}
		op.Filter = ebiten.FilterLinear
		op.GeoM.Scale(r.w/(x1-x0), r.h/ih)
		op.GeoM.Translate(r.x, r.y)
		screen.DrawImage(sub, op)
	}
	seg(0, capPx, x, capW)
	seg(capPx, iw-capPx, x+capW, w-2*capW)
	seg(iw-capPx, iw, x+w-capW, capW)
}

// weekText : texte dans le repère de la maquette (taille en unités maquette).
func (L weekCaptainLayout) text(screen *ebiten.Image, s string, title bool, bold bool, size, x, y float64, clr color.Color, align textAlign) {
	fs := math.Round(size*L.s*2) / 2
	var f = bodyFace(fs, bold)
	if title {
		f = titleFace(fs)
	}
	drawText(screen, s, f, L.ox+x*L.s, L.oy+y*L.s, clr, align)
}

func (g *Game) drawWeekCaptainUI(screen *ebiten.Image) {
	if !g.weekCpt.open || g.asc.info == nil {
		return
	}
	info := g.asc.info
	L := g.weekCaptainLayout()
	drawDimBackground(screen, 160)
	scrollBlocker(0, 0, float64(g.screenWidth), float64(g.screenHeight))

	cream := color.RGBA{255, 241, 207, 255}
	soft := color.RGBA{236, 222, 196, 255}

	// --- Fond : bois sombre, carte au trésor, coucher de soleil à gauche.
	fr := L.win
	fillRoundRect(screen, fr.x, fr.y, fr.w, fr.h, 26*L.s, color.RGBA{34, 22, 12, 255})
	L.part(screen, "map", 70, 86, 1702, 684, false, false)
	L.part(screen, "sunset", 74, 90, 680, 676, false, false)

	// Drapés rouges en haut du panneau.
	L.part(screen, "drape_l", 96, 80, 330, 0, false, false)
	L.part(screen, "drape_c", 500, 74, 420, 0, false, false)

	// --- Cadre doré : filets + cordes tressées en haut et en bas.
	gold := color.RGBA{214, 166, 70, 255}
	goldDark := color.RGBA{120, 82, 30, 255}
	strokeRoundRect(screen, fr.x+4*L.s, fr.y+4*L.s, fr.w-8*L.s, fr.h-8*L.s, 24*L.s, 14*L.s, goldDark)
	strokeRoundRect(screen, fr.x+4*L.s, fr.y+4*L.s, fr.w-8*L.s, fr.h-8*L.s, 24*L.s, 5*L.s, gold)
	strokeRoundRect(screen, fr.x+24*L.s, fr.y+24*L.s, fr.w-48*L.s, fr.h-48*L.s, 16*L.s, 2.5*L.s, gold)
	for _, ry := range []float64{40, 772} {
		for x := 250.0; x < 1560; x += 480 {
			w := math.Min(508, 1620-x)
			L.part(screen, "rope_long", x, ry, w, 46, false, ry > 400)
		}
	}
	L.part(screen, "lantern", 66, 250, 84, 0, false, false)

	// --- Le capitaine, sur le coucher de soleil, il dépasse par le haut.
	if full := captainFullBody(info.Week.TemplateID); full != nil {
		b := full.Bounds()
		fh := 740.0
		fw := fh * float64(b.Dx()) / float64(b.Dy())
		r := L.at(400-fw/2, 765-fh, fw, fh)
		op := &ebiten.DrawImageOptions{}
		op.Filter = ebiten.FilterLinear
		op.GeoM.Scale(r.w/float64(b.Dx()), r.h/float64(b.Dy()))
		op.GeoM.Translate(r.x+6*L.s, r.y+8*L.s)
		op.ColorScale.Scale(0, 0, 0, 0.45) // ombre
		screen.DrawImage(full, op)
		op.GeoM.Translate(-6*L.s, -8*L.s)
		op.ColorScale.Reset()
		screen.DrawImage(full, op)
	} else {
		p := L.at(170, 190, 440, 440)
		if !drawPortrait(screen, info.Week.TemplateID, p.x, p.y, p.w, rarityColor(info.Week.Rarity), 1) {
			fillRoundRect(screen, p.x, p.y, p.w, p.h, 12*L.s, themePanel)
		}
	}

	// --- Coins sculptés, crâne et volutes (par-dessus le capitaine).
	L.part(screen, "corner_tl", 22, 34, 268, 0, false, false)
	L.part(screen, "corner_tr", 1580, 34, 268, 0, false, false)
	L.part(screen, "corner_tl", 22, 516, 268, 0, false, true)
	L.part(screen, "corner_tr", 1580, 516, 268, 0, false, true)
	L.part(screen, "orn_top_l", 640, 38, 262, 0, false, false)
	L.part(screen, "orn_top_r", 1150, 38, 262, 0, false, false)
	L.part(screen, "skull", 794, 6, 470, 0, false, false)
	L.part(screen, "orn_bot_l", 590, 752, 310, 0, false, false)
	L.part(screen, "orn_bot_r", 1000, 750, 314, 0, false, false)
	L.part(screen, "anchor", 893, 694, 110, 0, false, false)
	L.part(screen, "flag", 1590, 140, 250, 0, false, false)

	// --- Titres.
	tc := 1120.0 // centre de la colonne de texte
	L.part(screen, "ribbon", tc-300, 128, 600, 0, false, false)
	// Le texte suit la courbe du ruban (plus haut au milieu), centré dans
	// la bande rouge.
	{
		kick := "Capitaine de la semaine"
		fs := math.Round(40*L.s*2) / 2
		kf := titleFace(fs)
		total := textWidth(kick, kf) / L.s
		x := tc - total/2
		for _, r := range kick {
			ch := string(r)
			cw := textWidth(ch, kf) / L.s
			d := (x + cw/2 - tc) / 300 // -1..1 sur la largeur du ruban
			L.text(screen, ch, true, false, 40, x, 140+16*d*d, cream, alignLeft)
			x += cw
		}
	}

	size := 92.0
	for size > 50 && textWidth(info.Week.Name, titleFace(size*L.s)) > 900*L.s {
		size -= 2
	}
	L.text(screen, info.Week.Name, true, false, size, tc+3, 238+4, color.RGBA{70, 40, 10, 230}, alignCenter)
	L.text(screen, info.Week.Name, true, false, size, tc, 238, color.RGBA{246, 214, 140, 255}, alignCenter)
	nw := textWidth(info.Week.Name, titleFace(math.Round(size*L.s*2)/2)) / L.s
	L.part(screen, "separator", tc-nw/2-210, 290, 190, 0, false, false)
	L.part(screen, "separator", tc+nw/2+20, 290, 190, 0, true, false)

	// Rareté + talent.
	chip := strings.ToUpper(rarityLabel(info.Week.Rarity))
	cf := bodyFace(math.Round(22*L.s*2)/2, true)
	cw := textWidth(chip, cf)/L.s + 60
	talent := ""
	if len(info.Week.EffectLines) > 0 {
		talent = "Talent : " + info.Week.EffectLines[0]
	}
	tf := bodyFace(math.Round(24*L.s*2)/2, false)
	rowW := cw + 20 + textWidth(talent, tf)/L.s
	rx := tc - rowW/2
	pill := L.at(rx, 340, cw, 44)
	fillRoundRect(screen, pill.x, pill.y, pill.w, pill.h, pill.h/2, rarityColor(info.Week.Rarity))
	strokeRoundRect(screen, pill.x, pill.y, pill.w, pill.h, pill.h/2, 2*L.s, color.RGBA{255, 230, 160, 200})
	L.text(screen, chip, false, true, 22, rx+cw/2, 349, themeInk, alignCenter)
	if talent != "" {
		L.text(screen, talent, false, false, 24, rx+cw+20, 348, soft, alignLeft)
	}

	// Accroche LR sur la plaque à boussole.
	L.part(screen, "plaque_compass", 660, 400, 976, 100, false, false)
	L.part(screen, "diamond", 692, 414, 72, 0, false, false)
	L.text(screen, "LR", true, false, 26, 728, 432, cream, alignCenter)
	L.text(screen, "Monte-le jusqu'en LR !", true, false, 38, 786, 414, themeGold, alignLeft)
	L.text(screen, ellipsize("Ses fragments tombent sur les élites et dans l'événement Capitaine de la semaine",
		bodyFace(math.Round(19*L.s*2)/2, false), 830*L.s), false, false, 19, 786, 460, soft, alignLeft)

	// Fragments.
	bx, by, bw, bh := 662.0, 556.0, 956.0, 32.0
	switch {
	case !info.Owned:
		L.text(screen, fmt.Sprintf("Fragments : %d", info.Shards), false, true, 24, 670, 520, cream, alignLeft)
		L.text(screen, "Tu ne l'as pas encore : ses fragments sont gardés pour lui.", false, false, 21, 670, 562, soft, alignLeft)
	case info.NextRarity == "":
		L.text(screen, "Rareté maximale atteinte : bravo, capitaine !", false, true, 24, 670, 520, themeGreen, alignLeft)
		L.partBar(screen, "bar_full", bx, by, bw, bh, 30)
	default:
		need := 0
		if c, ok := info.Steps[info.NextRarity]; ok {
			need = c.Shards
		}
		head := fmt.Sprintf("Fragments : %d / %d pour %s", info.Shards, need, rarityLabel(info.NextRarity))
		clr := color.Color(cream)
		if need > 0 && info.Shards >= need {
			clr = themeGreen
		}
		L.text(screen, head, false, true, 24, 670, 520, clr, alignLeft)
		p := 1.0
		if need > 0 {
			p = math.Min(1, float64(info.Shards)/float64(need))
		}
		L.partBar(screen, "bar_empty", bx, by+2, bw, bh-4, 30)
		if p > 0 {
			// La partie violette, coupée à la progression (bout arrondi gardé).
			if img := weekBannerImage("bar_full"); img != nil {
				b := img.Bounds()
				iw, ih := float64(b.Dx()), float64(b.Dy())
				// Dans l'image : violet de 22 px à ~iw-58 px.
				in0, in1 := 20.0, iw-56
				cut := in0 + (in1-in0)*p
				capW := in0 * bh / ih
				innerW := (bw - 2*capW) * p
				// début (bout gauche), milieu étiré, petite fin arrondie
				parts := []struct{ x0, x1, dx, dw float64 }{
					{0, in0, bx, capW},
					{in0, math.Max(in0+1, cut-6), bx + capW, math.Max(1, innerW-6*bh/ih)},
					{in1 - 6, in1, bx + capW + math.Max(1, innerW-6*bh/ih), 6 * bh / ih},
				}
				for _, s := range parts {
					sub := img.SubImage(image.Rect(int(s.x0), 0, int(s.x1), int(ih))).(*ebiten.Image)
					r := L.at(s.dx, by, s.dw, bh)
					op := &ebiten.DrawImageOptions{}
					op.Filter = ebiten.FilterLinear
					op.GeoM.Scale(r.w/(s.x1-s.x0), r.h/ih)
					op.GeoM.Translate(r.x, r.y)
					screen.DrawImage(sub, op)
				}
			}
		}
	}

	// Fin de la semaine et capitaine suivant.
	L.part(screen, "hourglass", 664, 618, 26, 0, false, false)
	L.text(screen, "Se termine dans "+formatLeft(time.Until(info.EndsAt)), false, false, 23, 702, 624, soft, alignLeft)
	if info.Next.Name != "" {
		L.part(screen, "calendar", 658, 662, 36, 0, false, false)
		L.text(screen, ellipsize("Lundi : "+info.Next.Name, bodyFace(math.Round(23*L.s*2)/2, false), 390*L.s),
			false, false, 23, 702, 667, soft, alignLeft)
	}

	// Boutons.
	L.part(screen, "btn_brown", 1052, 624, 240, 72, false, false)
	L.text(screen, "Plus tard", false, true, 28, 1172, 643, cream, alignCenter)
	L.part(screen, "btn_gold", 1306, 618, 300, 84, false, false)
	L.text(screen, "Voir le capitaine", false, true, 27, 1456, 643, color.RGBA{58, 32, 8, 255}, alignCenter)

	// Décor du bas (par-dessus le cadre).
	L.part(screen, "chest_open", 16, 560, 270, 0, false, false)
	L.part(screen, "coral", 1648, 530, 200, 0, false, false)
	L.part(screen, "map_scroll", 1600, 650, 250, 0, false, false)
	L.part(screen, "compass", 1720, 700, 110, 0, false, false)

	drawCloseButton(screen, L.close.x+L.close.w/2, L.close.y+L.close.h/2, L.close.w/2)
}
