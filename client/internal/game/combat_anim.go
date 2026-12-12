package game

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"math/rand"

	"github.com/TheXmyst/Sea-Dogs/client/internal/domain"
	"github.com/google/uuid"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
)

// combat_anim.go : le combat naval rejoué en animation avant la fenêtre de
// résultat (demande de Kevin, 11/12/2026). Les deux flottes entrent et se
// mettent flanc contre flanc, puis chaque manche du vrai combat (envoyé par
// le serveur : CombatResult.Rounds et .Ships) devient une bordée : flammes et
// fumée de poudre au canon, boulet, impact (feu, éclats, fumée noire) ou
// gerbe d'eau si le tir est raté. Les navires abîmés brûlent, ceux à 0
// coulent. Boutons « Passer » et « x2 ». Réglage : settings.NoCombatAnim.

const (
	canimAlign    = 2.0  // entrée des flottes (s)
	canimRound    = 1.1  // durée d'une manche (s)
	canimFlight   = 0.45 // vol d'un boulet (s)
	canimTail     = 1.0  // pause après la dernière manche
	canimMaxParts = 420
)

// Longueur à l'écran par type (part de la largeur de référence) et largeur
// de la coque dans la case de 256 px de l'atlas (pour l'échelle).
var canimLen = map[string]float64{"sloop": 0.11, "brigantine": 0.13, "frigate": 0.16, "galleon": 0.19, "manowar": 0.22}
var canimHullPx = map[string]float64{"sloop": 95, "brigantine": 117, "frigate": 154, "galleon": 180, "manowar": 212}

type canimShip struct {
	typ, name     string
	side          int // 0 = nous (en bas), 1 = l'ennemi (en haut)
	idx, n        int
	hp, max, show float64
	sink, flash   float64
	shake         float64
	dead          bool
	boss          bool
	creature      *seaEliteSprite
	level         int
	fires         [3]float64 // position des foyers (part de la longueur)
}

type canimShot struct {
	at         float64 // départ
	from, to   *canimShip
	miss       bool
	dmg        float64
	kill       bool
	ox, tx, ty float64 // décalages de départ / d'arrivée
	fired      bool
}

type canimPart struct {
	kind                    uint8
	x, y, vx, vy, grav      float64
	age, life, r, rot, spin float64
	grey, alpha, grow       float64
	tex                     int
}

const (
	cpSmoke uint8 = iota
	cpFire
	cpSpark
	cpWood
	cpSplash
)

type combatAnim struct {
	res     *domain.CombatResult
	boss    *domain.BossReport
	enemy   string
	ships   []*canimShip
	byID    map[uuid.UUID]*canimShip
	nUs     int
	nThem   int
	t       float64
	speed   float64
	fired   int
	shots   []*canimShot
	parts   []canimPart
	end     float64
	rnd     *rand.Rand
	duelTxt string
	onDone  func()
}

// canAnimateCombat : le rapport a de quoi rejouer le combat.
func canAnimateCombat(res *domain.CombatResult) bool {
	if res == nil || len(res.Rounds) == 0 || len(res.Ships) == 0 {
		return false
	}
	a, b := 0, 0
	for _, s := range res.Ships {
		if s.Side == "a" {
			a++
		} else {
			b++
		}
	}
	return a > 0 && b > 0
}

// startCombatAnim lance l'animation ; onDone est appelé à la fin (ou sur
// « Passer ») pour ouvrir la fenêtre de résultat.
func (g *Game) startCombatAnim(res *domain.CombatResult, boss *domain.BossReport, enemy string, onDone func()) {
	g.sea.load()
	a := &combatAnim{res: res, boss: boss, enemy: enemy, speed: 1, byID: map[uuid.UUID]*canimShip{},
		rnd: rand.New(rand.NewSource(int64(len(res.Rounds))*7919 + int64(len(res.Ships)))), onDone: onDone}
	var us, them []domain.CombatShip
	for _, s := range res.Ships {
		if s.Side == "a" {
			us = append(us, s)
		} else {
			them = append(them, s)
		}
	}
	mk := func(s domain.CombatShip, side, idx, n int) *canimShip {
		typ := s.Type
		if _, ok := canimLen[typ]; !ok {
			typ = "sloop"
		}
		c := &canimShip{typ: typ, name: s.Name, side: side, idx: idx, n: n, hp: s.HP, max: math.Max(s.MaxHP, s.HP)}
		for i := range c.fires {
			c.fires[i] = (a.rnd.Float64() - 0.5) * 0.6
		}
		return c
	}
	for i, s := range us {
		c := mk(s, 0, i, len(us))
		a.ships = append(a.ships, c)
		a.byID[s.ID] = c
	}
	a.nUs = len(us)
	switch {
	case boss != nil:
		// Le boss : un seul grand navire, sa barre = PV communs de l'événement.
		c := mk(them[0], 1, 0, 1)
		c.boss, c.name = true, enemy
		c.max = math.Max(1, boss.HPMax)
		c.hp = math.Min(c.max, boss.HP+boss.Damage)
		a.ships = append(a.ships, c)
		for _, s := range them {
			a.byID[s.ID] = c
		}
	case res.EnemySprite != "" && g.sea.elites[res.EnemySprite] != nil:
		// Élite : la créature remplace ses navires, une seule barre de vie.
		c := &canimShip{typ: "creature", name: enemy, side: 1, n: 1, creature: g.sea.elites[res.EnemySprite]}
		c.level = map[string]int{"megalodon": 1, "leviathan": 2, "kraken": 3}[res.EnemySprite]
		for i := range c.fires {
			c.fires[i] = (a.rnd.Float64() - 0.5) * 0.5
		}
		for _, s := range them {
			c.hp += s.HP
			c.max += math.Max(s.MaxHP, s.HP)
			a.byID[s.ID] = c
		}
		a.ships = append(a.ships, c)
	default:
		for i, s := range them {
			c := mk(s, 1, i, len(them))
			if c.name == "" || len(c.name) > 22 {
				c.name = ""
			}
			a.ships = append(a.ships, c)
			a.byID[s.ID] = c
		}
	}
	for _, c := range a.ships {
		c.show = c.hp
	}
	a.nThem = len(a.ships) - a.nUs
	if d := res.Duel; d != nil {
		switch {
		case d.DamageBonusA > 0:
			a.duelTxt = fmt.Sprintf("Duel des capitaines gagné : +%.0f %% de dégâts", d.DamageBonusA*100)
		case d.DamageBonusB > 0 && boss == nil:
			a.duelTxt = fmt.Sprintf("Duel des capitaines perdu : +%.0f %% de dégâts pour l'ennemi", d.DamageBonusB*100)
		}
	}
	// Les tirs, manche par manche (départ décalé au hasard dans la manche).
	for ri, r := range res.Rounds {
		for _, at := range r.Attacks {
			from, to := a.byID[at.AttackerID], a.byID[at.TargetID]
			if from == nil || to == nil {
				continue
			}
			s := &canimShot{at: canimAlign + float64(ri)*canimRound + a.rnd.Float64()*0.35, from: from, to: to,
				miss: at.Missed, dmg: at.DamageTaken, kill: at.TargetDestroyed,
				ox: (a.rnd.Float64() - 0.5) * 0.5, tx: (a.rnd.Float64() - 0.5) * 0.5, ty: a.rnd.Float64()}
			if s.miss {
				s.tx = (a.rnd.Float64() - 0.5) * 1.1
			}
			a.shots = append(a.shots, s)
		}
	}
	a.end = canimAlign + float64(len(res.Rounds))*canimRound + canimFlight + canimTail
	g.canim = a
	g.Log("[COMBAT_ANIM] start rounds=%d ships=%d", len(res.Rounds), len(a.ships))
}

// finishCombatAnim : fin de l'animation, ouverture du résultat.
func (g *Game) finishCombatAnim() {
	a := g.canim
	g.canim = nil
	if a != nil && a.onDone != nil {
		a.onDone()
	}
}

// --- mise en page -----------------------------------------------------------

func (g *Game) canimRef() (sw, sh, ref float64) {
	sw, sh = float64(g.screenWidth), float64(g.screenHeight)
	return sw, sh, math.Min(sw, sh*1.78)
}

// shipLen : longueur à l'écran d'un navire (ou de la créature).
func (g *Game) canimShipLen(c *canimShip) float64 {
	sw, _, ref := g.canimRef()
	if c.creature != nil {
		return ref * (0.26 + 0.05*float64(c.level))
	}
	l := ref * canimLen[c.typ]
	if c.boss {
		l *= 1.45
	}
	return math.Min(l, sw/(float64(c.n)+0.6)*0.9)
}

// canimPos : position (ligne d'eau) d'un navire au temps t.
func (g *Game) canimPos(c *canimShip, t float64) (float64, float64) {
	sw, sh, _ := g.canimRef()
	lane := 0.69
	if c.side == 1 {
		lane = 0.36
	}
	fx := float64(c.idx+1) / float64(c.n+1)
	k := math.Min(1, t/canimAlign)
	e := 1 - math.Pow(1-k, 3)
	from := -0.25
	if c.side == 1 {
		from = 1.25
	}
	x := (from + (fx-from)*e) * sw
	bob := math.Sin(t*1.6+float64(c.idx)*1.3+float64(c.side)*2) * sh * 0.004
	return x, lane*sh + bob + c.sink*sh*0.05
}

// --- mise à jour ------------------------------------------------------------

// updateCombatAnim : avance l'animation ; true tant qu'elle occupe l'écran
// (le reste du jeu ne reçoit alors ni clic ni touche).
func (g *Game) updateCombatAnim() bool {
	a := g.canim
	if a == nil {
		return false
	}
	sw, sh, _ := g.canimRef()
	skip, fast := g.canimButtons()
	clicked := isMouseJustPressed(ebiten.MouseButtonLeft)
	mx, my := cursorPosition()
	fx, fy := float64(mx), float64(my)
	if isKeyJustPressed(ebiten.KeyEscape) || isKeyJustPressed(ebiten.KeySpace) || (clicked && skip.has(fx, fy)) {
		capturePointer()
		g.finishCombatAnim()
		return true
	}
	if clicked && fast.has(fx, fy) {
		if a.speed == 1 {
			a.speed = 2
		} else {
			a.speed = 1
		}
	}
	capturePointer()

	dt := math.Min(0.05, g.dt) * a.speed
	a.t += dt
	eco := seaEco()

	// Tirs : départ (flammes, fumée) puis impact.
	for _, s := range a.shots {
		if !s.fired && a.t >= s.at {
			s.fired = true
			x, y := g.canimMuzzle(s)
			g.canimMuzzleFX(a, x, y, s.from.side, eco)
		}
		if s.fired && s.dmg >= 0 && a.t >= s.at+canimFlight {
			x, y := g.canimImpact(s)
			if s.miss {
				a.part(canimPart{kind: cpSplash, x: x, y: y, life: 0.7, r: sh * 0.06})
			} else {
				g.canimHitFX(a, x, y, eco)
				t := s.to
				t.flash, t.shake = 1, sh*0.01
				t.hp = math.Max(0, t.hp-s.dmg)
				if s.kill && !t.boss {
					t.hp = 0
				} else if t.hp <= 0 && !(t.boss && a.boss != nil && a.boss.Killed) {
					t.hp = t.max * 0.01
				}
			}
			s.dmg = -1 // fait
		}
	}

	// Navires : barres, feux, naufrages.
	for _, c := range a.ships {
		c.show += (c.hp - c.show) * math.Min(1, dt*6)
		c.flash = math.Max(0, c.flash-dt*4)
		c.shake = math.Max(0, c.shake-dt*sh*0.04)
		if c.hp <= 0 {
			c.dead = true
			c.sink = math.Min(1, c.sink+dt*0.45)
		}
		if c.sink < 0.95 {
			x, y := g.canimPos(c, a.t)
			g.canimBurn(a, c, x, y, dt, eco)
		}
	}

	// Particules.
	wind := sh * 0.05
	alive := a.parts[:0]
	for _, p := range a.parts {
		p.age += dt
		if p.age > p.life {
			continue
		}
		p.x += p.vx * dt
		p.y += p.vy * dt
		p.vy += p.grav * dt
		if p.kind == cpSmoke {
			p.vx = p.vx*(1-dt*0.6) + wind*dt
			p.vy = p.vy*(1-dt*0.8) - sh*0.015*dt
		}
		alive = append(alive, p)
	}
	a.parts = alive
	_ = sw

	if a.t >= a.end {
		g.finishCombatAnim()
	}
	return true
}

func (a *combatAnim) part(p canimPart) {
	max := canimMaxParts
	if seaEco() {
		max = 180
	}
	if len(a.parts) >= max {
		return
	}
	if p.kind == cpSmoke || p.kind == cpFire {
		p.rot = a.rnd.Float64() * 2 * math.Pi
		p.spin = (a.rnd.Float64() - 0.5) * 0.6
		p.tex = a.rnd.Intn(16)
	}
	a.parts = append(a.parts, p)
}

func (g *Game) canimMuzzle(s *canimShot) (float64, float64) {
	x, y := g.canimPos(s.from, 99)
	l := g.canimShipLen(s.from)
	_, sh, _ := g.canimRef()
	dir := -1.0
	if s.from.side == 1 {
		dir = 1
	}
	return x + s.ox*l, y - l*0.08 + dir*sh*0.015
}

func (g *Game) canimImpact(s *canimShot) (float64, float64) {
	x, y := g.canimPos(s.to, 99)
	l := g.canimShipLen(s.to)
	_, sh, _ := g.canimRef()
	if s.miss {
		d := 1.0
		if s.to.side == 1 {
			d = -1
		}
		return x + s.tx*l, y + d*sh*0.06
	}
	return x + s.tx*l*0.7, y - l*0.1*s.ty
}

// canimMuzzleFX : flammes du canon et nuage de poudre.
func (g *Game) canimMuzzleFX(a *combatAnim, x, y float64, side int, eco bool) {
	_, sh, _ := g.canimRef()
	r := a.rnd
	dir := -1.0
	if side == 1 {
		dir = 1
	}
	nf, ns := 9, 5
	if eco {
		nf, ns = 4, 2
	}
	for i := 0; i < nf; i++ {
		a.part(canimPart{kind: cpFire, x: x + (r.Float64()-0.5)*sh*0.02, y: y, vx: (r.Float64() - 0.5) * sh * 0.15,
			vy: dir * sh * (0.5 + r.Float64()*0.6), life: 0.18 + r.Float64()*0.12, r: sh * (0.012 + r.Float64()*0.012)})
	}
	for i := 0; i < ns; i++ {
		a.part(canimPart{kind: cpSmoke, x: x + (r.Float64()-0.5)*sh*0.08, y: y + dir*sh*0.02,
			vx: (r.Float64()-0.5)*sh*0.06 + sh*0.03, vy: dir*sh*(0.05+r.Float64()*0.08) - sh*0.02,
			life: 2.2 + r.Float64()*1.5, r: sh * (0.02 + r.Float64()*0.02), grey: 0.8 + r.Float64()*0.15, alpha: 0.6, grow: 2.6})
	}
}

// canimHitFX : impact (boule de feu, étincelles, éclats de bois, fumée noire).
func (g *Game) canimHitFX(a *combatAnim, x, y float64, eco bool) {
	_, sh, _ := g.canimRef()
	r := a.rnd
	n := 1
	if eco {
		n = 2
	}
	for i := 0; i < 14/n; i++ {
		an, v := r.Float64()*2*math.Pi, sh*(0.2+r.Float64()*0.5)
		a.part(canimPart{kind: cpSpark, x: x, y: y, vx: math.Cos(an) * v, vy: math.Sin(an)*v - sh*0.25, life: 0.4 + r.Float64()*0.4, r: sh * 0.004, grav: sh * 1.2})
	}
	for i := 0; i < 6/n; i++ {
		a.part(canimPart{kind: cpWood, x: x, y: y, vx: (r.Float64() - 0.5) * sh * 0.5, vy: -sh * (0.3 + r.Float64()*0.4), life: 0.8, r: sh * 0.006, grav: sh * 1.4, rot: r.Float64() * 6, spin: 9})
	}
	a.part(canimPart{kind: cpFire, x: x, y: y, life: 0.35, r: sh * 0.06, grow: -1}) // boule de feu
	for i := 0; i < 8/n; i++ {
		a.part(canimPart{kind: cpFire, x: x + (r.Float64()-0.5)*sh*0.03, y: y + (r.Float64()-0.5)*sh*0.02, vx: (r.Float64() - 0.5) * sh * 0.1, vy: -sh * (0.1 + r.Float64()*0.2), life: 0.4 + r.Float64()*0.3, r: sh * (0.015 + r.Float64()*0.015)})
	}
	for i := 0; i < 5/n; i++ {
		a.part(canimPart{kind: cpSmoke, x: x, y: y, vx: (r.Float64()-0.5)*sh*0.05 + sh*0.02, vy: -sh * (0.06 + r.Float64()*0.06), life: 2 + r.Float64(), r: sh * (0.02 + r.Float64()*0.02), grey: 0.3 + r.Float64()*0.15, alpha: 0.65, grow: 2.4})
	}
}

// canimBurn : feux sur le pont d'un navire abîmé (1 à 3 foyers) et colonne
// de fumée noire.
func (g *Game) canimBurn(a *combatAnim, c *canimShip, x, y, dt float64, eco bool) {
	if c.max <= 0 || c.creature != nil {
		return // une créature ne brûle pas
	}
	share := c.show / c.max
	lvl := 0
	switch {
	case c.hp <= 0:
		lvl = 3
	case share < 0.35:
		lvl = 2
	case share < 0.7:
		lvl = 1
	}
	if lvl == 0 {
		return
	}
	_, sh, _ := g.canimRef()
	l := g.canimShipLen(c)
	r := a.rnd
	k := 1.0
	if eco {
		k = 0.4
	}
	for i := 0; i < lvl; i++ {
		fx, fy := x+c.fires[i]*l, y-l*0.04
		if r.Float64() < dt*28*k {
			a.part(canimPart{kind: cpFire, x: fx + (r.Float64()-0.5)*l*0.05, y: fy, vx: (r.Float64() - 0.5) * sh * 0.03, vy: -sh * (0.12 + r.Float64()*0.12), life: 0.35 + r.Float64()*0.25, r: sh * (0.01 + r.Float64()*0.012) * (1 + float64(lvl)*0.2)})
		}
		if r.Float64() < dt*4*k {
			a.part(canimPart{kind: cpSmoke, x: fx, y: fy - sh*0.03, vx: sh*0.025 + (r.Float64()-0.5)*sh*0.02, vy: -sh * (0.07 + r.Float64()*0.05), life: 2 + r.Float64()*1.2, r: sh * (0.018 + r.Float64()*0.012), grey: 0.17 + r.Float64()*0.14, alpha: 0.42, grow: 1.6})
		}
	}
}

// --- boutons ----------------------------------------------------------------

func (g *Game) canimButtons() (skip, fast uiBox) {
	sw, sh, _ := g.canimRef()
	w, h := 150.0, 46.0
	skip = uiBox{sw - w - 16, sh - h - 16, w, h}
	fast = uiBox{skip.x - 90 - 10, skip.y, 90, h}
	return
}

// --- dessin -----------------------------------------------------------------

func (g *Game) drawCombatAnim(screen *ebiten.Image) {
	a := g.canim
	if a == nil {
		return
	}
	sw, sh, _ := g.canimRef()
	tx := canimTextures()
	g.canimSea(screen, a.t, tx)

	// Ennemis (derrière) puis nous.
	for side := 1; side >= 0; side-- {
		for _, c := range a.ships {
			if c.side == side {
				g.canimDrawShip(screen, a, c)
			}
		}
	}

	// Boulets (au-dessus des navires).
	for _, s := range a.shots {
		if !s.fired || s.dmg < 0 {
			continue
		}
		k := (a.t - s.at) / canimFlight
		if k < 0 || k > 1 {
			continue
		}
		x1, y1 := g.canimMuzzle(s)
		x2, y2 := g.canimImpact(s)
		x := x1 + (x2-x1)*k
		y := y1 + (y2-y1)*k - math.Sin(k*math.Pi)*sh*0.08
		r := math.Max(2, sh*0.007)
		if s.from.creature != nil {
			// jet d'eau de la créature
			canimDraw(screen, tx.glow, x, y, r*3.2, 0, 0.75, 0.9, 1, 0.8, true)
			continue
		}
		vector.DrawFilledCircle(screen, float32(x), float32(y), float32(r), color.RGBA{20, 18, 16, 255}, vecAA)
	}

	// Fumée, brume de bataille, puis feu (additif) par-dessus.
	for i := range a.parts {
		p := &a.parts[i]
		if p.kind != cpSmoke {
			continue
		}
		q := p.age / p.life
		r := p.r * (1.2 + q*p.grow) * 2.2
		alpha := math.Min(1, p.alpha*1.6) * (1 - q) * (1 - q*0.3) * math.Min(1, q*10)
		img := tx.puffL[p.tex%len(tx.puffL)]
		if p.grey < 0.5 {
			img = tx.puffD[p.tex%len(tx.puffD)]
		}
		g := p.grey
		if g >= 0.5 {
			g = 1
		} else {
			g = p.grey / 0.3
		}
		canimDrawScaled(screen, img, p.x, p.y, r*(1+q*0.5), r, p.rot+p.age*p.spin, g, g, g, alpha, false)
	}
	if !seaEco() {
		h := math.Min(0.2, math.Max(0, a.t-canimAlign)*0.02)
		if h > 0 {
			op := &ebiten.DrawImageOptions{Filter: ebiten.FilterLinear}
			op.GeoM.Scale(sw/float64(tx.haze.Bounds().Dx()), sh*0.6/float64(tx.haze.Bounds().Dy()))
			op.GeoM.Translate(0, sh*0.2)
			op.ColorScale.ScaleAlpha(float32(h / 0.2))
			screen.DrawImage(tx.haze, op)
		}
	}
	for i := range a.parts {
		p := &a.parts[i]
		q := p.age / p.life
		switch p.kind {
		case cpFire:
			if p.grow < 0 { // boule de feu de l'impact
				r := p.r * (q + 0.4)
				canimDraw(screen, tx.glow, p.x, p.y, r, 0, 1, 0.75-0.4*q, 0.3, 1-q, true)
				canimDraw(screen, tx.glow, p.x, p.y, r*0.45, 0, 1, 1, 0.85, 1-q, true)
				continue
			}
			r := p.r * (1 - q*0.6) * 2
			canimDraw(screen, tx.glow, p.x, p.y, r, 0, 1, 0.55-0.3*q, 0.12, 0.9*(1-q), true)
			if q < 0.4 {
				canimDraw(screen, tx.glow, p.x, p.y, r*0.45, 0, 1, 0.95, 0.7, 1-q*2.5, true)
			}
		case cpSpark:
			vector.DrawFilledRect(screen, float32(p.x), float32(p.y), float32(p.r), float32(p.r), color.NRGBA{255, uint8(220 - q*120), 80, uint8(255 * (1 - q))}, false)
		case cpWood:
			canimDrawScaled(screen, tx.plank, p.x, p.y, p.r*2, p.r*0.7, p.rot+p.age*p.spin, 0.35, 0.21, 0.1, 1, false)
		case cpSplash:
			c := color.NRGBA{230, 245, 255, uint8(255 * (1 - q))}
			hgt := math.Sin(q * math.Pi)
			for k := -2; k <= 2; k++ {
				fk := float64(k)
				vector.StrokeLine(screen, float32(p.x+fk*sh*0.008), float32(p.y), float32(p.x+fk*sh*0.016),
					float32(p.y-p.r*(1-math.Abs(fk)*0.2)*hgt), float32(math.Max(1.5, sh*0.005)), c, vecAA)
			}
		}
	}

	g.canimHUD(screen, a)
}

// canimSea : fond de mer simple et léger (dégradé + lignes de houle).
func (g *Game) canimSea(screen *ebiten.Image, t float64, tx *canimTex) {
	sw, sh, _ := g.canimRef()
	op := &ebiten.DrawImageOptions{Filter: ebiten.FilterLinear}
	op.GeoM.Scale(sw/float64(tx.bg.Bounds().Dx()), sh/float64(tx.bg.Bounds().Dy()))
	screen.DrawImage(tx.bg, op)
	ww := float64(tx.wave.Bounds().Dx())
	scale := sh / 700
	for row := 0; row < 14; row++ {
		y := (float64(row) + 0.5) / 14 * sh
		off := math.Mod(t*20*scale+float64(row)*37, ww*scale)
		for x := -off; x < sw; x += ww * scale {
			o := &ebiten.DrawImageOptions{Filter: ebiten.FilterLinear}
			o.GeoM.Translate(0, -float64(tx.wave.Bounds().Dy())/2)
			o.GeoM.Scale(scale, scale)
			o.GeoM.Translate(x, y+math.Sin(t*1.2+float64(row))*sh*0.006)
			o.ColorScale.ScaleAlpha(0.12)
			screen.DrawImage(tx.wave, o)
		}
	}
	if v := g.sea.vignetteFor(int(sw), int(sh)); v != nil {
		o := &ebiten.DrawImageOptions{Filter: ebiten.FilterLinear}
		o.GeoM.Scale(sw/float64(v.Bounds().Dx()), sh/float64(v.Bounds().Dy()))
		screen.DrawImage(v, o)
	}
}

func (g *Game) canimDrawShip(screen *ebiten.Image, a *combatAnim, c *canimShip) {
	_, sh, _ := g.canimRef()
	x, y := g.canimPos(c, a.t)
	x += (a.rnd.Float64() - 0.5) * c.shake
	l := g.canimShipLen(c)
	alpha := 1 - c.sink
	if alpha <= 0.02 {
		return
	}
	tilt := c.sink * 0.35
	if c.side == 1 {
		tilt = -tilt
	}
	var img *ebiten.Image
	var k, ancX, ancY float64
	if c.creature != nil {
		n := len(c.creature.frames)
		img = c.creature.frames[int(a.t*krakenFPS)%n]
		k = l / float64(img.Bounds().Dx())
		ancX, ancY = c.creature.ancX, c.creature.ancY
	} else {
		cells, ok := g.sea.ships[c.typ]
		if !ok {
			return
		}
		cell := 0
		if c.side == 1 {
			cell = 8
		}
		img = cells[cell]
		k = l / canimHullPx[c.typ]
		ancX, ancY = seaShipAncX, seaShipAncY
	}
	// Ombre et remous sous la coque.
	g.sea.ellipse(screen, x, y+2, l*0.48, l*0.07, 0, 0, 0.08, 0.12, 0.35*alpha)
	op := &ebiten.DrawImageOptions{Filter: ebiten.FilterLinear}
	op.GeoM.Translate(-ancX, -ancY)
	op.GeoM.Scale(k, k)
	op.GeoM.Rotate(tilt)
	op.GeoM.Translate(x, y)
	op.ColorScale.ScaleAlpha(float32(alpha))
	screen.DrawImage(img, op)
	if c.flash > 0 {
		op.Blend = ebiten.BlendLighter
		op.ColorScale.Reset()
		op.ColorScale.Scale(float32(0.6*c.flash), float32(0.45*c.flash), float32(0.3*c.flash), float32(0.6*c.flash))
		screen.DrawImage(img, op)
	}
	if c.sink > 0.2 || c.max <= 0 {
		return
	}
	// Barre de coque + nom.
	bw, bh := l*0.7, math.Max(6, sh*0.012)
	if c.boss || c.creature != nil {
		bw = l * 0.6
	}
	bx := x - bw/2
	by := y + l*0.06
	if c.side == 1 {
		by = y - l*0.55
		if c.creature != nil {
			by = math.Max(sh*0.12, y-ancY*k*0.75)
		}
		by = math.Max(by, 80) // sous « Manche N / 12 »
	}
	vector.DrawFilledRect(screen, float32(bx-2), float32(by-2), float32(bw+4), float32(bh+4), color.RGBA{42, 22, 8, 230}, false)
	vector.DrawFilledRect(screen, float32(bx), float32(by), float32(bw), float32(bh), color.RGBA{91, 28, 18, 255}, false)
	share := math.Max(0, math.Min(1, c.show/c.max))
	fill := color.RGBA{123, 201, 111, 255}
	switch {
	case c.boss:
		fill = color.RGBA{214, 90, 200, 255}
	case share < 0.25:
		fill = color.RGBA{224, 90, 58, 255}
	case share < 0.5:
		fill = color.RGBA{224, 179, 74, 255}
	}
	vector.DrawFilledRect(screen, float32(bx), float32(by), float32(bw*share), float32(bh), fill, false)
	if c.name != "" {
		f := bodyFace(12, true)
		ty := by + bh + 4
		if c.side == 1 {
			ty = by - 18
		}
		drawText(screen, ellipsize(c.name, f, math.Max(bw, 120)), f, x+1, ty+1, color.RGBA{0, 0, 0, 200}, alignCenter)
		drawText(screen, ellipsize(c.name, f, math.Max(bw, 120)), f, x, ty, themeText, alignCenter)
	}
}

func (g *Game) canimHUD(screen *ebiten.Image, a *combatAnim) {
	sw, _, _ := g.canimRef()
	if a.t < canimAlign {
		// Bandeau d'entrée.
		w, h := math.Min(520, sw*0.6), 84.0
		if a.duelTxt != "" {
			h = 108
		}
		x, y := sw/2-w/2, 14.0
		drawThemePanel(screen, x, y, w, h, 14)
		drawText(screen, "En position !", titleFace(30), sw/2, y+10, themeGold, alignCenter)
		drawText(screen, ellipsize("Contre "+a.enemy, bodyFace(15, false), w-30), bodyFace(15, false), sw/2, y+52, themeText, alignCenter)
		if a.duelTxt != "" {
			drawText(screen, a.duelTxt, bodyFace(13, true), sw/2, y+78, themeGold, alignCenter)
		}
	} else {
		n := int((a.t-canimAlign)/canimRound) + 1
		if n > len(a.res.Rounds) {
			n = len(a.res.Rounds)
		}
		s := fmt.Sprintf("Manche %d / 12", n)
		f := titleFace(26)
		drawText(screen, s, f, sw/2+2, 20, color.RGBA{0, 0, 0, 180}, alignCenter)
		drawText(screen, s, f, sw/2, 18, themeGold, alignCenter)
	}
	skip, fast := g.canimButtons()
	label := "x2"
	if a.speed > 1 {
		label = "x1"
	}
	drawButton(screen, fast.x, fast.y, fast.w, fast.h, label, btnSecondary)
	drawButton(screen, skip.x, skip.y, skip.w, skip.h, "Passer »", btnPrimary)
}

// canimDraw : image centrée en (x, y), de rayon r (côté = 2r).
func canimDraw(dst, img *ebiten.Image, x, y, r, rot float64, cr, cg, cb, ca float64, lighter bool) {
	canimDrawScaled(dst, img, x, y, r, r, rot, cr, cg, cb, ca, lighter)
}

func canimDrawScaled(dst, img *ebiten.Image, x, y, rx, ry, rot float64, cr, cg, cb, ca float64, lighter bool) {
	if ca <= 0.005 {
		return
	}
	b := img.Bounds()
	w, h := float64(b.Dx()), float64(b.Dy())
	op := &ebiten.DrawImageOptions{Filter: ebiten.FilterLinear}
	op.GeoM.Translate(-w/2, -h/2)
	op.GeoM.Scale(2*rx/w, 2*ry/h)
	op.GeoM.Rotate(rot)
	op.GeoM.Translate(x, y)
	op.ColorScale.Scale(float32(cr*ca), float32(cg*ca), float32(cb*ca), float32(ca))
	if lighter {
		op.Blend = ebiten.BlendLighter
	}
	dst.DrawImage(img, op)
}

// --- textures (calculées une fois) -------------------------------------------

type canimTex struct {
	puffL, puffD []*ebiten.Image
	glow, plank  *ebiten.Image
	bg, wave     *ebiten.Image
	haze         *ebiten.Image
}

var canimTexCache *canimTex

func canimTextures() *canimTex {
	if canimTexCache != nil {
		return canimTexCache
	}
	t := &canimTex{}
	for i := 0; i < 5; i++ {
		t.puffL = append(t.puffL, ebiten.NewImageFromImage(makeSmokePuff(int64(31*(i+1)), false)))
	}
	for i := 0; i < 4; i++ {
		t.puffD = append(t.puffD, ebiten.NewImageFromImage(makeSmokePuff(int64(57*(i+1)+9), true)))
	}
	// Halo blanc (feu, boule de feu, jets d'eau ; teinté au dessin).
	{
		const n = 64
		im := image.NewNRGBA(image.Rect(0, 0, n, n))
		for y := 0; y < n; y++ {
			for x := 0; x < n; x++ {
				d := math.Hypot(float64(x)-n/2+0.5, float64(y)-n/2+0.5) / (n / 2)
				a := math.Max(0, 1-d)
				a = a * a * (3 - 2*a)
				im.SetNRGBA(x, y, color.NRGBA{255, 255, 255, uint8(255 * a)})
			}
		}
		t.glow = ebiten.NewImageFromImage(im)
	}
	t.plank = ebiten.NewImage(8, 3)
	t.plank.Fill(color.White)
	// Dégradé de la mer.
	{
		im := image.NewNRGBA(image.Rect(0, 0, 4, 66))
		for y := 0; y < 66; y++ {
			k := math.Max(0, math.Min(1, float64(y-1)/63))
			m := 1 - math.Abs(k-0.5)*2
			for x := 0; x < 4; x++ {
				im.SetNRGBA(x, y, color.NRGBA{uint8(12 + 5*m), uint8(61 + 27*m), uint8(92 + 30*m), 255})
			}
		}
		t.bg = ebiten.NewImageFromImage(im).SubImage(image.Rect(1, 1, 3, 65)).(*ebiten.Image)
	}
	// Ligne de houle (une période de sinus, raccordable).
	{
		const w, h = 256, 24
		im := image.NewNRGBA(image.Rect(0, 0, w, h))
		for x := 0; x < w; x++ {
			cy := h/2 + math.Sin(float64(x)/w*2*math.Pi*2)*5
			for y := 0; y < h; y++ {
				d := math.Abs(float64(y) - cy)
				if d < 2 {
					a := 1 - d/2
					im.SetNRGBA(x, y, color.NRGBA{190, 235, 255, uint8(255 * a)})
				}
			}
		}
		t.wave = ebiten.NewImageFromImage(im)
	}
	// Brume de bataille : bande grise qui s'efface en haut et en bas.
	{
		im := image.NewNRGBA(image.Rect(0, 0, 4, 64))
		for y := 0; y < 64; y++ {
			k := 1 - math.Abs(float64(y)/63-0.5)*2
			for x := 0; x < 4; x++ {
				im.SetNRGBA(x, y, color.NRGBA{170, 175, 170, uint8(51 * k)})
			}
		}
		t.haze = ebiten.NewImageFromImage(im).SubImage(image.Rect(1, 0, 3, 64)).(*ebiten.Image)
	}
	canimTexCache = t
	return t
}

// makeSmokePuff : une volute de fumée (128 px) : des disques flous éclairés
// par le dessus, puis un bruit de valeur à deux octaves qui effiloche les
// bords. dark = fumée noire d'incendie.
func makeSmokePuff(seed int64, dark bool) *image.NRGBA {
	const n = 128
	r := rand.New(rand.NewSource(seed))
	acc := make([][4]float64, n*n) // couleur prémultipliée + alpha
	top, bot := [3]float64{255, 252, 245}, [3]float64{150, 150, 155}
	if dark {
		top, bot = [3]float64{95, 88, 80}, [3]float64{25, 22, 20}
	}
	for i := 0; i < 26; i++ {
		an, d := r.Float64()*2*math.Pi, r.Float64()*n*0.28
		cx, cy := n/2+math.Cos(an)*d, n/2+math.Sin(an)*d*0.8
		rad := n * (0.12 + r.Float64()*0.16)
		t := math.Max(0, math.Min(1, (cy-n*0.2)/(n*0.6)))
		var col [3]float64
		for k := range col {
			col[k] = top[k] + (bot[k]-top[k])*t
		}
		x0, x1 := int(math.Max(0, cx-rad)), int(math.Min(n-1, cx+rad))
		y0, y1 := int(math.Max(0, cy-rad)), int(math.Min(n-1, cy+rad))
		for y := y0; y <= y1; y++ {
			for x := x0; x <= x1; x++ {
				dd := math.Hypot(float64(x)-cx, float64(y)-(cy-rad*0.15)) / rad
				if dd >= 1 {
					continue
				}
				a := 0.55 - (0.55-0.25)*dd/0.6
				if dd > 0.6 {
					a = 0.25 * (1 - dd) / 0.4
				}
				p := &acc[y*n+x]
				// « source-over » : nouveau disque par-dessus
				for k := 0; k < 3; k++ {
					p[k] = col[k]*a + p[k]*(1-a)
				}
				p[3] = a + p[3]*(1-a)
			}
		}
	}
	noise := func(g int) func(x, y float64) float64 {
		v := make([]float64, (g+1)*(g+1))
		for i := range v {
			v[i] = r.Float64()
		}
		sm := func(t float64) float64 { return t * t * (3 - 2*t) }
		return func(x, y float64) float64 {
			fx, fy := x*float64(g), y*float64(g)
			ix, iy := int(fx), int(fy)
			if ix >= g {
				ix = g - 1
			}
			if iy >= g {
				iy = g - 1
			}
			tx, ty := sm(fx-float64(ix)), sm(fy-float64(iy))
			q := func(a, b int) float64 { return v[b*(g+1)+a] }
			return (q(ix, iy)*(1-tx)+q(ix+1, iy)*tx)*(1-ty) + (q(ix, iy+1)*(1-tx)+q(ix+1, iy+1)*tx)*ty
		}
	}
	n1, n2 := noise(4), noise(16)
	out := image.NewNRGBA(image.Rect(0, 0, n, n))
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			p := acc[y*n+x]
			if p[3] <= 0 {
				continue
			}
			nv := 0.55*n1(float64(x)/n, float64(y)/n) + 0.45*n2(float64(x)/n, float64(y)/n)
			a := p[3] * math.Max(0, math.Min(1, (nv-0.25)*1.9))
			sh := 0.85 + nv*0.3
			cl := func(v float64) uint8 { return uint8(math.Max(0, math.Min(255, v*sh))) }
			out.SetNRGBA(x, y, color.NRGBA{cl(p[0]), cl(p[1]), cl(p[2]), uint8(255 * a)})
		}
	}
	return out
}
