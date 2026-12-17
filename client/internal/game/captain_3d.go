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
	"github.com/solarlune/tetra3d"
)

// captain_3d.go : les capitaines en vraie 3D (Capitaines › Liste).
//
// Un capitaine de la liste captain3DModels est affiché en 3D à la place de
// son image en pied : il respire, tourne la tête de temps en temps, et on le
// fait tourner en glissant dessus. Ses fichiers :
//
//	resources/assets/captains/3d/<template_id>.glb : modèle et animations
//	resources/assets/captains/3d/<template_id>.jpg : sa texture
//
// Le sous-dossier web/ contient des versions allégées pour le navigateur,
// téléchargées à la demande. Si quelque chose ne va pas (fichier absent,
// erreur), on garde simplement l'image en pied.
//
// Le .glb contient deux animations de captain3DClip secondes, « Respiration »
// et « Tete », qui commencent et finissent sur la même pose : on passe de
// l'une à l'autre sans saut.

// captain3DModels : les capitaines qui ont un modèle 3D.
var captain3DModels = map[string]bool{
	"mist_shadow": true, // Akane
}

const (
	captain3DClip  = 4.0 // durée des deux animations (secondes)
	captain3DRig   = "AkaneRig"
	captain3DFOV   = 24.0 // angle de vue vertical (degrés)
	captain3DWidth = 1.2  // largeur toujours visible autour du capitaine (mètres)
	captain3DMidY  = 0.95 // hauteur visée par la caméra (mètres)
)

// captain3D : le capitaine affiché en 3D. Un seul à la fois est gardé en
// mémoire, celui de la fiche ouverte.
type captain3D struct {
	id    string
	scene *tetra3d.Scene
	cam   *tetra3d.Camera
	anim  *tetra3d.AnimationPlayer

	clip      string
	t         float64 // position dans l'animation
	untilTurn float64 // secondes avant de tourner la tête
	angle     float64 // rotation choisie par le joueur
	spin      float64 // élan après un glisser
	dragging  bool
	dragX     int

	lastDraw   time.Time
	lastRender time.Time
	rect       hudRect // où il est dessiné, pour le glisser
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
	glb, err := readAsset(base + ".glb")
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
	lib, err := tetra3d.LoadGLTFData(bytes.NewReader(glb), nil)
	if err != nil {
		log.Printf("capitaine 3D %s : %v", templateID, err)
		return nil
	}
	tex := ebiten.NewImageFromImage(dec)
	for _, m := range lib.Materials {
		m.Texture, m.UseTexture = tex, true
		m.TextureFilterMode = tetra3d.TextureFilterBilinear
		m.Shadeless = true       // les ombres sont déjà peintes dans la texture
		m.BackfaceCulling = true // cache les doublures des tissus vues de dos
	}
	c = &captain3D{id: templateID, scene: lib.ExportedScene.Clone(), untilTurn: captain3DTurnDelay()}
	c.anim = tetra3d.NewAnimationPlayer(c.scene.Root.Get(captain3DRig))
	c.play("Respiration")
	return c
}

// captain3DTurnDelay : le temps, au hasard, avant de tourner la tête.
func captain3DTurnDelay() float64 { return 8 + rand.Float64()*12 }

func (c *captain3D) play(clip string) {
	c.clip = clip
	c.anim.PlayByName(clip)
}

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
	if c.untilTurn <= 0 && c.clip != "Tete" {
		c.untilTurn = captain3DClip + captain3DTurnDelay()
		c.play("Tete")
	} else if c.clip != "Respiration" {
		c.play("Respiration")
	}
}

// render dessine le capitaine dans une image transparente de w x h pixels du
// jeu (rendue plus grande, puis réduite : contours plus doux).
func (c *captain3D) render(w, h float64) *ebiten.Image {
	now := time.Now()
	dt := now.Sub(c.lastDraw).Seconds()
	if dt > 0.5 { // la fiche vient d'être (ré)ouverte : de face
		dt, c.angle, c.spin, c.dragging = 0, 0, 0, false
		c.lastRender = time.Time{}
	}
	c.lastDraw = now
	c.step(dt)

	super := 2.0
	every := time.Duration(0)
	if IsWebBuild { // plus lent dans un navigateur : 30 images/s suffisent
		super, every = 1.5, 30*time.Millisecond
	}
	pw, ph := int(w*super), int(h*super)
	if c.cam == nil {
		c.cam = tetra3d.NewCamera("Camera", pw, ph)
		c.cam.SetFieldOfView(captain3DFOV)
		c.cam.SetNear(1)
		c.cam.SetFar(20)
		c.cam.RenderDepth = false // un seul objet : le tri des triangles suffit
		c.scene.Root.AddChildren(c.cam)
	} else if cw, ch := c.cam.Size(); cw != pw || ch != ph {
		c.cam.Resize(pw, ph)
		c.lastRender = time.Time{}
	}
	if now.Sub(c.lastRender) < every {
		return c.cam.ColorTexture()
	}
	c.lastRender = now

	// Assez loin pour voir tout le capitaine, même dans une colonne étroite.
	half := math.Tan(captain3DFOV / 2 * math.Pi / 180)
	dist := math.Max(5, captain3DWidth/2/(half*w/h))
	sin, cos := math.Sincos(-c.angle)
	c.cam.SetLocalPosition(float32(sin*dist), captain3DMidY, float32(cos*dist))
	c.cam.SetLocalRotation(tetra3d.NewMatrix4Rotate(0, 1, 0, float32(-c.angle)))
	c.anim.SetPlayhead(float32(c.t))
	c.cam.ClearWithColor(tetra3d.NewColor4(0, 0, 0, 0))
	c.cam.RenderScene(c.scene)
	return c.cam.ColorTexture()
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
