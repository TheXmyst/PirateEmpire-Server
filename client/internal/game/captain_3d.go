package game

import (
	"bytes"
	"image"
	"log"
	"math"
	"math/rand"
	"sync"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
)

// captain_3d.go : les capitaines en vraie 3D (Capitaines › Liste).
//
// Un capitaine de la liste captain3DModels est affiché en 3D à la place de
// son image en pied : il respire, tourne la tête de temps en temps, et on le
// fait tourner en glissant dessus. Ses fichiers :
//
//	resources/assets/captains/3d/<template_id>.sd3 : modèle et animations (captain_3d_model.go)
//	resources/assets/captains/3d/<template_id>.jpg : sa texture
//
// Le sous-dossier web/ contient des versions allégées pour le téléphone et le
// navigateur (qui les télécharge à la demande). Si quelque chose ne va pas (fichier absent,
// erreur), on garde simplement l'image en pied.
//
// La première animation du .sd3 est la respiration, jouée en boucle. Les autres
// (tourner la tête, main sur la hanche, regard par-dessus l'épaule...) sont
// jouées de temps en temps, au hasard. Toutes commencent et finissent sur la
// même pose : on passe de l'une à l'autre sans saut.

// captain3DModels : les capitaines qui ont un modèle 3D.
var captain3DModels = map[string]bool{
	"mist_shadow":  true, // Akane
	"lady_coral":   true, // Ophélie « Dame Corail »
	"victory_song": true, // Célestine « Rossignol »
}

const (
	captain3DFOV   = 24.0 // angle de vue vertical (degrés)
	captain3DWidth = 1.2  // largeur toujours visible autour du capitaine (mètres)
	captain3DMidY  = 0.95 // hauteur visée par la caméra (mètres)
)

// clipBreath : la respiration, première animation de chaque .sd3.
const clipBreath = 0

// captain3D : le capitaine affiché en 3D. Un seul à la fois est gardé en
// mémoire, celui de la fiche ouverte.
type captain3D struct {
	id    string
	model *model3D
	tex   *ebiten.Image
	view  *ebiten.Image // le capitaine, sur fond transparent

	clip      int     // animation en cours
	lastMove  int     // dernier geste joué, pour ne pas le répéter
	t         float64 // position dans l'animation
	untilMove float64 // secondes avant le prochain geste
	angle     float64 // rotation choisie par le joueur
	spin      float64 // élan après un glisser
	dragging  bool
	dragX     int

	lastDraw time.Time
	rect     hudRect // où il est dessiné, pour le glisser
}

var captain3DState struct {
	sync.Mutex
	cur     *captain3D
	loading string
	failed  map[string]bool
}

// captain3DFor : le modèle 3D d'un capitaine, ou nil (pas de modèle, pas
// encore chargé, ou erreur).
func captain3DFor(templateID string) *captain3D {
	if !captain3DModels[templateID] {
		return nil
	}
	s := &captain3DState
	s.Lock()
	defer s.Unlock()
	if s.cur != nil && s.cur.id == templateID {
		return s.cur
	}
	if s.failed[templateID] || s.loading != "" {
		return nil
	}
	s.loading = templateID
	go func() {
		c := loadCaptain3D(templateID)
		s.Lock()
		defer s.Unlock()
		s.loading = ""
		if c == nil {
			captain3DFailLocked(templateID)
			return
		}
		s.cur = c
	}()
	return nil
}

func captain3DFailLocked(templateID string) {
	s := &captain3DState
	if s.failed == nil {
		s.failed = map[string]bool{}
	}
	s.failed[templateID] = true
	if s.cur != nil && s.cur.id == templateID {
		s.cur = nil
	}
}

func loadCaptain3D(templateID string) (c *captain3D) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("capitaine 3D %s : %v", templateID, r)
			c = nil
		}
	}()
	base := "resources/assets/captains/3d/" + templateID
	if isMobileBuild {
		base = "resources/assets/captains/3d/web/" + templateID
	}
	sd3, err := readAsset(base + ".sd3")
	if err != nil {
		log.Printf("capitaine 3D %s : %v", templateID, err)
		return nil
	}
	jpg, err := readAsset(base + ".jpg")
	if err != nil {
		log.Printf("capitaine 3D %s : %v", templateID, err)
		return nil
	}
	dec, _, err := image.Decode(bytes.NewReader(jpg))
	if err != nil {
		log.Printf("capitaine 3D %s : %v", templateID, err)
		return nil
	}
	w, h := imageSize(dec)
	m, err := parseModel3D(sd3, w, h)
	if err != nil {
		log.Printf("capitaine 3D %s : %v", templateID, err)
		return nil
	}
	return &captain3D{id: templateID, model: m, tex: ebiten.NewImageFromImage(dec), untilMove: captain3DMoveDelay()}
}

// captain3DMoveDelay : le temps, au hasard, entre deux gestes (secondes).
func captain3DMoveDelay() float64 { return 4 + rand.Float64()*16 }

// nextMove choisit un geste au hasard, différent du précédent.
func (c *captain3D) nextMove() int {
	n := len(c.model.clips) - 1 // sans la respiration
	if n <= 1 {
		return n
	}
	move := 1 + rand.Intn(n)
	if move == c.lastMove {
		move = move%n + 1
	}
	return move
}

// step fait avancer l'animation et l'élan de dt secondes.
func (c *captain3D) step(dt float64) {
	if !c.dragging {
		c.angle += c.spin * dt
		c.spin *= math.Exp(-4 * dt) // il finit son tour en douceur
	}
	c.t += dt
	c.untilMove -= dt
	length := c.model.duration(c.clip)
	if c.t < length {
		return
	}
	// Fin d'une animation : elles ont toutes ici la même pose.
	c.t = math.Mod(c.t, length)
	if c.clip != clipBreath {
		c.clip = clipBreath
		c.untilMove = captain3DMoveDelay()
	} else if c.untilMove <= 0 {
		c.clip = c.nextMove()
		c.lastMove = c.clip
	}
}

// render dessine le capitaine dans une image transparente de w x h pixels du
// jeu (rendue plus grande, puis réduite : contours plus doux).
func (c *captain3D) render(w, h float64) *ebiten.Image {
	now := time.Now()
	dt := now.Sub(c.lastDraw).Seconds()
	if dt > 0.5 { // la fiche vient d'être (ré)ouverte : de face
		dt, c.angle, c.spin, c.dragging = 0, 0, 0, false
	}
	c.lastDraw = now
	c.step(dt)

	const super = 2
	pw, ph := int(w*super), int(h*super)
	if c.view == nil || c.view.Bounds().Dx() != pw || c.view.Bounds().Dy() != ph {
		if c.view != nil {
			c.view.Deallocate()
		}
		c.view = ebiten.NewImage(pw, ph)
	}

	// Assez loin pour voir tout le capitaine, même dans une colonne étroite.
	const fov = captain3DFOV * math.Pi / 180
	dist := math.Max(5, captain3DWidth/2/(math.Tan(fov/2)*w/h))
	c.model.setPose(c.clip, c.t)
	c.model.project(float64(pw), float64(ph), c.angle, dist, captain3DMidY, fov)
	c.view.Clear()
	c.model.draw(c.view, c.tex)
	diag.model += time.Since(now)
	return c.view
}

// drawCaptain3D dessine le capitaine en 3D dans (x, y, w, h). Renvoie false
// s'il n'a pas de modèle prêt : l'appelant dessine alors son image en pied.
func drawCaptain3D(screen *ebiten.Image, templateID string, x, y, w, h float64) (ok bool) {
	c := captain3DFor(templateID)
	if c == nil {
		return false
	}
	defer func() {
		if r := recover(); r != nil {
			log.Printf("capitaine 3D %s : %v", templateID, r)
			captain3DState.Lock()
			captain3DFailLocked(templateID)
			captain3DState.Unlock()
			ok = false
		}
	}()
	c.rect = hudRect{x, y, w, h}
	img := c.render(w, h)
	b := img.Bounds()
	sx, sy := w/float64(b.Dx()), h/float64(b.Dy())
	op := &ebiten.DrawImageOptions{Filter: ebiten.FilterLinear}
	op.GeoM.Scale(sx, sy)
	op.GeoM.Translate(x+4, y+6)
	op.ColorScale.Scale(0, 0, 0, 0.4) // ombre
	screen.DrawImage(img, op)
	op = &ebiten.DrawImageOptions{Filter: ebiten.FilterLinear}
	op.GeoM.Scale(sx, sy)
	op.GeoM.Translate(x, y)
	screen.DrawImage(img, op)
	return true
}

// updateCaptain3DDrag : glisser sur le capitaine (souris ou doigt) le fait
// tourner.
func updateCaptain3DDrag() {
	captain3DState.Lock()
	c := captain3DState.cur
	captain3DState.Unlock()
	if c == nil || time.Since(c.lastDraw) > 500*time.Millisecond {
		return // pas affiché
	}
	mx, my := cursorPosition()
	if !c.dragging {
		if !isPointerJustDown() || !c.rect.has(float64(mx), float64(my)) {
			return
		}
		c.dragging, c.dragX, c.spin = true, mx, 0
		return
	}
	if !isMousePressed(ebiten.MouseButtonLeft) {
		c.dragging = false
		return
	}
	// Traverser toute la largeur = un demi-tour.
	d := float64(mx-c.dragX) * math.Pi / math.Max(1, c.rect.w)
	c.dragX = mx
	c.angle += d
	c.spin = c.spin*0.7 + d*float64(ebiten.TPS())*0.3
}
