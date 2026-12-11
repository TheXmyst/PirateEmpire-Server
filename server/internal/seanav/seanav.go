// Package seanav : contournement des îles en mer (11/12/2026).
//
// Les navires (flottes des joueurs et ennemis PvE) ne traversent plus les
// îles. Une île est un obstacle en forme d'ellipse (la terre vue de dessus,
// plus large que haute). Quand la ligne droite vers la destination est libre,
// rien ne change ; sinon on calcule un chemin sur une grille (A*), lissé en
// lignes droites, et le navire vise le prochain point de ce chemin.
//
// Les îles de départ et d'arrivée (son port, l'île qu'on attaque) ne sont pas
// des obstacles.
//
// IMPORTANT : ce fichier existe en double, à l'identique, dans le client
// (client/internal/seanav) pour que la prédiction des déplacements suive le
// même chemin que le serveur. Modifier les deux ensemble.
package seanav

import (
	"container/heap"
	"math"
	"sync"
	"time"
)

// Demi-axes de l'obstacle « île » pour la navigation (terre + un peu d'eau
// pour que la coque ne frôle pas la plage). Îles posées tous les 220.
const (
	IslandRX = 82.0
	IslandRY = 52.0
	cell     = 10.0 // pas de la grille du A*
	maxCells = 400  // côté maximal de la grille (sécurité)
)

// Island : centre d'une île.
type Island struct{ X, Y float64 }

// inside : (x, y) est-il dans l'ellipse de l'île, agrandie de m ?
func inside(o Island, x, y, m float64) bool {
	dx, dy := (x-o.X)/(IslandRX+m), (y-o.Y)/(IslandRY+m)
	return dx*dx+dy*dy < 1
}

// Inside : le point est-il sur une île (pour les points de patrouille) ?
func Inside(x, y float64, obs []Island) bool {
	for _, o := range obs {
		if inside(o, x, y, 0) {
			return true
		}
	}
	return false
}

// segHits : le segment (ax, ay)-(bx, by) coupe-t-il l'ellipse agrandie de m ?
func segHits(o Island, ax, ay, bx, by, m float64) bool {
	rx, ry := IslandRX+m, IslandRY+m
	// Repère où l'ellipse devient un cercle de rayon 1.
	px, py := (ax-o.X)/rx, (ay-o.Y)/ry
	qx, qy := (bx-o.X)/rx, (by-o.Y)/ry
	dx, dy := qx-px, qy-py
	l2 := dx*dx + dy*dy
	t := 0.0
	if l2 > 0 {
		t = math.Max(0, math.Min(1, -(px*dx+py*dy)/l2))
	}
	cx, cy := px+t*dx, py+t*dy
	return cx*cx+cy*cy < 1
}

// active : les îles qui gênent ce trajet (ni celle du départ, ni celle de
// l'arrivée).
func active(x, y, gx, gy float64, obs []Island) []Island {
	out := make([]Island, 0, len(obs))
	for _, o := range obs {
		if inside(o, x, y, 0) || inside(o, gx, gy, 0) {
			continue
		}
		out = append(out, o)
	}
	return out
}

func clear(ax, ay, bx, by float64, obs []Island) bool {
	for _, o := range obs {
		if segHits(o, ax, ay, bx, by, 0) {
			return false
		}
	}
	return true
}

// Path : chemin de (x, y) à (gx, gy) qui évite les îles (points à suivre,
// le dernier est la destination). nil si la ligne droite est libre ou si
// aucun chemin n'existe (on va alors tout droit).
func Path(x, y, gx, gy float64, obs []Island) [][2]float64 {
	act := active(x, y, gx, gy, obs)
	if clear(x, y, gx, gy, act) {
		return nil
	}
	// Grille autour du trajet, avec de la marge pour contourner.
	minX, maxX := math.Min(x, gx)-300, math.Max(x, gx)+300
	minY, maxY := math.Min(y, gy)-300, math.Max(y, gy)+300
	w := int(math.Ceil((maxX-minX)/cell)) + 1
	h := int(math.Ceil((maxY-minY)/cell)) + 1
	if w > maxCells || h > maxCells {
		// Très long trajet : grille plus grossière.
		k := math.Max(float64(w), float64(h)) / maxCells
		return pathOnGrid(x, y, gx, gy, act, minX, minY, cell*k, maxCells, maxCells)
	}
	return pathOnGrid(x, y, gx, gy, act, minX, minY, cell, w, h)
}

type node struct {
	i    int
	f, g float64
	idx  int
}
type pq []*node

func (q pq) Len() int            { return len(q) }
func (q pq) Less(a, b int) bool  { return q[a].f < q[b].f }
func (q pq) Swap(a, b int)       { q[a], q[b] = q[b], q[a]; q[a].idx = a; q[b].idx = b }
func (q *pq) Push(v interface{}) { n := v.(*node); n.idx = len(*q); *q = append(*q, n) }
func (q *pq) Pop() interface{} {
	old := *q
	n := old[len(old)-1]
	*q = old[:len(old)-1]
	return n
}

func pathOnGrid(x, y, gx, gy float64, act []Island, minX, minY, cs float64, w, h int) [][2]float64 {
	pos := func(i int) (float64, float64) { return minX + float64(i%w)*cs, minY + float64(i/w)*cs }
	idx := func(px, py float64) int {
		cx := int(math.Round((px - minX) / cs))
		cy := int(math.Round((py - minY) / cs))
		cx = max(0, min(w-1, cx))
		cy = max(0, min(h-1, cy))
		return cy*w + cx
	}
	// Cases bloquées : un peu plus large que l'île pour que le chemin lissé
	// (testé sur l'île exacte) passe toujours.
	blocked := make([]bool, w*h)
	margin := cs * 0.8
	for _, o := range act {
		x0 := int(math.Floor((o.X - IslandRX - margin - minX) / cs))
		x1 := int(math.Ceil((o.X + IslandRX + margin - minX) / cs))
		y0 := int(math.Floor((o.Y - IslandRY - margin - minY) / cs))
		y1 := int(math.Ceil((o.Y + IslandRY + margin - minY) / cs))
		for cy := max(0, y0); cy <= min(h-1, y1); cy++ {
			for cx := max(0, x0); cx <= min(w-1, x1); cx++ {
				px, py := minX+float64(cx)*cs, minY+float64(cy)*cs
				if inside(o, px, py, margin) {
					blocked[cy*w+cx] = true
				}
			}
		}
	}
	start, goal := idx(x, y), idx(gx, gy)
	// Autour du départ et de l'arrivée, seule l'île exacte bloque (un navire
	// qui longe une côte doit pouvoir repartir).
	for _, c := range []int{start, goal} {
		cx0, cy0 := c%w, c/w
		for cy := max(0, cy0-3); cy <= min(h-1, cy0+3); cy++ {
			for cx := max(0, cx0-3); cx <= min(w-1, cx0+3); cx++ {
				j := cy*w + cx
				if !blocked[j] {
					continue
				}
				px, py := pos(j)
				free := true
				for _, o := range act {
					if inside(o, px, py, 0) {
						free = false
						break
					}
				}
				blocked[j] = !free
			}
		}
	}
	blocked[start], blocked[goal] = false, false

	gs := make([]float64, w*h)
	for i := range gs {
		gs[i] = math.Inf(1)
	}
	from := make([]int32, w*h)
	closed := make([]bool, w*h)
	hfn := func(i int) float64 {
		px, py := pos(i)
		dx, dy := math.Abs(px-gx), math.Abs(py-gy)
		return math.Max(dx, dy) + (math.Sqrt2-1)*math.Min(dx, dy)
	}
	q := &pq{}
	gs[start] = 0
	heap.Push(q, &node{i: start, g: 0, f: hfn(start)})
	found := false
	dirs := [8][3]float64{{1, 0, 1}, {-1, 0, 1}, {0, 1, 1}, {0, -1, 1}, {1, 1, math.Sqrt2}, {1, -1, math.Sqrt2}, {-1, 1, math.Sqrt2}, {-1, -1, math.Sqrt2}}
	for q.Len() > 0 {
		n := heap.Pop(q).(*node)
		if closed[n.i] {
			continue
		}
		closed[n.i] = true
		if n.i == goal {
			found = true
			break
		}
		cx, cy := n.i%w, n.i/w
		for _, d := range dirs {
			nx, ny := cx+int(d[0]), cy+int(d[1])
			if nx < 0 || ny < 0 || nx >= w || ny >= h {
				continue
			}
			j := ny*w + nx
			if blocked[j] || closed[j] {
				continue
			}
			if d[2] > 1 && (blocked[cy*w+nx] || blocked[ny*w+cx]) {
				continue // pas de coin coupé
			}
			g := n.g + d[2]*cs
			if g < gs[j] {
				gs[j] = g
				from[j] = int32(n.i)
				heap.Push(q, &node{i: j, g: g, f: g + hfn(j)})
			}
		}
	}
	if !found {
		return nil
	}
	var raw [][2]float64
	for i := goal; i != start; i = int(from[i]) {
		px, py := pos(i)
		raw = append(raw, [2]float64{px, py})
	}
	// raw va de l'arrivée vers le départ : on remet dans l'ordre, la vraie
	// destination à la fin.
	for a, b := 0, len(raw)-1; a < b; a, b = a+1, b-1 {
		raw[a], raw[b] = raw[b], raw[a]
	}
	if len(raw) > 0 {
		raw[len(raw)-1] = [2]float64{gx, gy}
	} else {
		raw = append(raw, [2]float64{gx, gy})
	}
	// Lissage : on garde le point le plus loin visible en ligne droite.
	var out [][2]float64
	cx, cy := x, y
	for k := 0; k < len(raw); {
		far := k
		for j := len(raw) - 1; j > k; j-- {
			if clear(cx, cy, raw[j][0], raw[j][1], act) {
				far = j
				break
			}
		}
		out = append(out, raw[far])
		cx, cy = raw[far][0], raw[far][1]
		k = far + 1
	}
	return out
}

// Navigator : retient le chemin de chaque navire pour ne pas le recalculer à
// chaque image. Sûr pour plusieurs goroutines.
type Navigator struct {
	mu    sync.Mutex
	paths map[string]*route
	calls int
}

type route struct {
	gx, gy float64
	pts    [][2]float64
	used   time.Time
}

func NewNavigator() *Navigator { return &Navigator{paths: map[string]*route{}} }

// Next : point à viser maintenant pour aller de (x, y) à (gx, gy) sans
// traverser d'île. key identifie le navire (id de flotte ou de cible).
func (n *Navigator) Next(key string, x, y, gx, gy float64, obs []Island) (float64, float64) {
	if len(obs) == 0 {
		return gx, gy
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	now := time.Now()
	n.calls++
	if n.calls%2000 == 0 {
		for k, r := range n.paths {
			if now.Sub(r.used) > 5*time.Minute {
				delete(n.paths, k)
			}
		}
	}
	wx, wy := n.next(key, x, y, gx, gy, obs, now)
	return guard(x, y, gx, gy, wx, wy, obs)
}

// guard : un navire qui longe une côte (dans la marge de l'île, hors de son
// port) ne doit jamais s'en rapprocher : on le pousse vers le large.
func guard(x, y, gx, gy, wx, wy float64, obs []Island) (float64, float64) {
	for _, o := range obs {
		dx, dy := (x-o.X)/IslandRX, (y-o.Y)/IslandRY
		m := dx*dx + dy*dy
		if m >= 1 || m < portZone || inside(o, gx, gy, 0) {
			continue
		}
		nx, ny := dx/IslandRX, dy/IslandRY // vers le large
		if (wx-x)*nx+(wy-y)*ny >= 0 {
			continue
		}
		l := math.Hypot(nx, ny)
		return x + nx/l*20, y + ny/l*20
	}
	return wx, wy
}

// portZone : en dessous (mesure elliptique), le navire est dans le port de
// l'île : il en sort librement.
const portZone = 0.6

func (n *Navigator) next(key string, x, y, gx, gy float64, obs []Island, now time.Time) (float64, float64) {
	act := active(x, y, gx, gy, obs)
	if clear(x, y, gx, gy, act) {
		delete(n.paths, key)
		return gx, gy
	}
	r := n.paths[key]
	// Chemin à refaire : nouvelle destination (une cible qui bouge de plus
	// de 25), ou chemin épuisé.
	if r == nil || math.Hypot(r.gx-gx, r.gy-gy) > 25 || len(r.pts) == 0 {
		pts := Path(x, y, gx, gy, obs)
		if len(pts) == 0 {
			delete(n.paths, key)
			return gx, gy
		}
		r = &route{gx: gx, gy: gy, pts: pts}
		n.paths[key] = r
	}
	r.used = now
	// La cible a un peu bougé : le dernier point suit.
	r.pts[len(r.pts)-1] = [2]float64{gx, gy}
	// On saute les points atteints ou déjà visibles plus loin.
	for len(r.pts) > 1 {
		p := r.pts[0]
		if math.Hypot(p[0]-x, p[1]-y) < 4 || clear(x, y, r.pts[1][0], r.pts[1][1], act) {
			r.pts = r.pts[1:]
			continue
		}
		break
	}
	return r.pts[0][0], r.pts[0][1]
}

// Forget : oublie le chemin d'un navire.
func (n *Navigator) Forget(key string) {
	n.mu.Lock()
	delete(n.paths, key)
	n.mu.Unlock()
}
