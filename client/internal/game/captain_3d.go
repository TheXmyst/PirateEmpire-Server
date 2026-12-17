package game

import (
	"bytes"
	"errors"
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
// Le sous-dossier web/ contient des versions allégées pour le navigateur,
// téléchargées à la demande. Si quelque chose ne va pas (fichier absent,
// erreur), on garde simplement l'image en pied.
//
// Le .sd3 contient deux animations de captain3DClip secondes, « Respiration »
// et « Tete », qui commencent et finissent sur la même pose : on passe de
// l'une à l'autre sans saut.

// captain3DModels : les capitaines qui ont un modèle 3D.
var captain3DModels = map[string]bool{
	"mist_shadow": true, // Akane
}

const (
	captain3DClip  = 4.0  // durée des deux animations (secondes)
	captain3DFOV   = 24.0 // angle de vue vertical (degrés)
	captain3DWidth = 1.2  // largeur toujours visible autour du capitaine (mètres)
	captain3DMidY  = 0.95 // hauteur visée par la caméra (mètres)
)

// Les animations, dans l'ordre du fichier .sd3.
const (
	clipBreath = iota // il respire
	clipTurn          // il respire et tourne la tête
)

// captain3D : le capitaine affiché en 3D. Un seul à la fois est gardé en
// mémoire, celui de la fiche ouverte.
type captain3D struct {
	id    string
	model *model3D
	tex   *ebiten.Image
	view  *ebiten.Image // le capitaine, sur fond transparent

	clip      int     // clipBreath ou clipTurn
	t         float64 // position dans l'animation
	untilTurn float64 // secondes avant de tourner la tête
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
	if IsWebBuild {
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
	if err == nil && m.clips <= clipTurn {
		err = errors.New("animation absente")
	}
	if err != nil {
		log.Printf("capitaine 3D %s : %v", templateID, err)
		return nil
	}
	return &captain3D{id: templateID, model: m, tex: ebiten.NewImageFromImage(dec), untilTurn: captain3DTurnDelay()}
}

// captain3DTurnDelay : le temps, au hasard, avant de tourner la tête.
func captain3DTurnDelay() float64 { return 8 + rand.Float64()*12 }

// step fait avancer l'animation et l'élan de dt secondes.
func (c *captain3D) step(dt float64) {
	if !c.dragging {
		c.angle += c.spin * dt
		c.spin *= math.Exp(-4 * dt) // il finit son tour en douceur
	}
	c.t += dt
	c.untilTurn -= dt
	if c.t < captain3DClip {
		return
	}
	// Fin d'un cycle : les deux animations ont ici la même pose.
	c.t = math.Mod(c.t, captain3DClip)
	if c.untilTurn <= 0 && c.clip != clipTurn {
		c.untilTurn = captain3DClip + captain3DTurnDelay()
		c.clip = clipTurn
	} else {
		c.clip = clipBreath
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
	c.model.setPose(c.clip, c.t/captain3DClip)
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
// tourner. Renvoie true tant que le geste lui appartient.
func updateCaptain3DDrag() bool {
	captain3DState.Lock()
	c := captain3DState.cur
	captain3DState.Unlock()
	if c == nil || time.Since(c.lastDraw) > 500*time.Millisecond {
		return false // pas affiché
	}
	mx, my := cursorPosition()
	if !c.dragging {
		if !isPointerJustDown() || !c.rect.has(float64(mx), float64(my)) {
			return false
		}
		c.dragging, c.dragX, c.spin = true, mx, 0
		return true
	}
	if !isMousePressed(ebiten.MouseButtonLeft) {
		c.dragging = false
		return true
	}
	// Traverser toute la largeur = un demi-tour.
	d := float64(mx-c.dragX) * math.Pi / math.Max(1, c.rect.w)
	c.dragX = mx
	c.angle += d
	c.spin = c.spin*0.7 + d*float64(ebiten.TPS())*0.3
	return true
}
