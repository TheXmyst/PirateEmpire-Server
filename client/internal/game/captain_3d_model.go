package game

import (
	"encoding/binary"
	"errors"
	"image"
	"math"

	"github.com/hajimehoshi/ebiten/v2"
)

// captain_3d_model.go : lecture et affichage d'un personnage animé (.sd3).
//
// Un moteur 3D complet était trop lent sur téléphone (16 images/s). Ici on
// ne fait que le nécessaire, pour un seul personnage : on déplace ses points
// selon ses os, on range les triangles du plus loin au plus proche, et la
// carte graphique dessine tout en une seule fois.
//
// Format .sd3 (petit-boutiste), fabriqué avec Blender :
//
//	"SD3D", puis des uint32 : version (3), points, triangles, os, animations,
//	    triangles du dessus, et le nombre de poses de chaque animation
//	points    : x y z u v (float32), 4 os (uint8), 4 poids (float32)
//	triangles : 3 uint16
//	    (les derniers, ceux "du dessus", sont collés au visage : les paupières)
//	animations: pour chaque pose et chaque os, une matrice 3x4 (float32) ;
//	    model3DRate poses par seconde

type model3DVertex struct {
	x, y, z float32
	bone    [4]uint8
	weight  [4]float32
	same    int32 // premier point au même endroit (seule la texture change), ou lui-même
}

type model3D struct {
	verts []model3DVertex
	tris  []uint16
	bones int
	clips []model3DClip
	over  int           // les derniers triangles, dessinés par-dessus ce qu'ils touchent
	mats  [][12]float32 // une par os, pose après pose

	// Mémoire de travail, réutilisée à chaque image.
	cur   [][12]float32
	out   []ebiten.Vertex
	depth []float32
	keys  []uint16
	order []int32
	idx   []uint16
}

// model3DClip : une animation, poses first à first+poses-1.
type model3DClip struct{ first, poses int }

const (
	model3DHeader = 4 + 6*4
	model3DRate   = 15   // le jeu calcule les positions entre deux poses
	model3DOver   = 0.02 // avance des triangles du dessus dans le tri, en mètres
)

// parseModel3D lit un .sd3. texW, texH : taille de sa texture.
func parseModel3D(data []byte, texW, texH int) (*model3D, error) {
	if len(data) < model3DHeader || string(data[:4]) != "SD3D" {
		return nil, errors.New("ce n'est pas un fichier .sd3")
	}
	le := binary.LittleEndian
	var h [6]int
	for i := range h {
		h[i] = int(le.Uint32(data[4+i*4:]))
		if h[i] > 1<<20 {
			return nil, errors.New("fichier .sd3 abîmé")
		}
	}
	nv, nt, nb, nc := h[1], h[2], h[3], h[4]
	if h[0] != 3 || h[5] > nt || nv > math.MaxUint16 || nb == 0 || nb > 256 || nc == 0 || nc > 64 || len(data) < model3DHeader+nc*4 {
		return nil, errors.New("fichier .sd3 non reconnu")
	}
	clips, total := make([]model3DClip, nc), 0
	for i := range clips {
		n := int(le.Uint32(data[model3DHeader+i*4:]))
		if n < 2 || n > 10000 {
			return nil, errors.New("fichier .sd3 : animation vide ou trop longue")
		}
		clips[i] = model3DClip{total, n}
		total += n
	}
	if len(data) != model3DHeader+nc*4+nv*40+nt*6+total*nb*48 {
		return nil, errors.New("fichier .sd3 incomplet")
	}
	p := data[model3DHeader+nc*4:]
	f32 := func() float32 {
		v := math.Float32frombits(le.Uint32(p))
		p = p[4:]
		return v
	}
	m := &model3D{
		verts: make([]model3DVertex, nv), tris: make([]uint16, nt*3),
		bones: nb, clips: clips, over: h[5], mats: make([][12]float32, total*nb),
		cur: make([][12]float32, nb), out: make([]ebiten.Vertex, nv), depth: make([]float32, nv),
		keys: make([]uint16, nt), order: make([]int32, nt), idx: make([]uint16, 0, nt*3),
	}
	first := make(map[model3DVertex]int32, nv)
	for i := range m.verts {
		v := &m.verts[i]
		v.x, v.y, v.z = f32(), f32(), f32()
		m.out[i] = ebiten.Vertex{SrcX: f32() * float32(texW), SrcY: f32() * float32(texH), ColorR: 1, ColorG: 1, ColorB: 1, ColorA: 1}
		copy(v.bone[:], p[:4])
		p = p[4:]
		for j := range v.weight {
			v.weight[j] = f32()
			if int(v.bone[j]) >= nb {
				return nil, errors.New("fichier .sd3 : os inconnu")
			}
		}
		j, ok := first[*v]
		if !ok {
			j = int32(i)
			first[*v] = j
		}
		v.same = j
	}
	for i := range m.tris {
		m.tris[i] = le.Uint16(p)
		p = p[2:]
		if int(m.tris[i]) >= nv {
			return nil, errors.New("fichier .sd3 : point inconnu")
		}
	}
	for i := range m.mats {
		for j := range m.mats[i] {
			m.mats[i][j] = f32()
		}
	}
	return m, nil
}

// duration : durée d'une animation, en secondes.
func (m *model3D) duration(clip int) float64 { return float64(m.clips[clip].poses-1) / model3DRate }

// setPose calcule la position des os : animation clip, au moment t (secondes).
func (m *model3D) setPose(clip int, t float64) {
	c := m.clips[clip]
	f := math.Max(0, math.Min(float64(c.poses-1), t*model3DRate))
	i := min(int(f), c.poses-2)
	k := float32(f - float64(i))
	a := m.mats[(c.first+i)*m.bones:]
	b := a[m.bones:]
	for n := range m.cur {
		for j := range m.cur[n] {
			m.cur[n][j] = a[n][j] + (b[n][j]-a[n][j])*k
		}
	}
}

// project place les points à l'écran (w x h pixels) pour une caméra à la
// distance dist, qui vise la hauteur midY, le personnage tourné de angle.
// fov : angle de vue vertical, en radians.
func (m *model3D) project(w, h, angle, dist, midY, fov float64) {
	s64, c64 := math.Sincos(angle)
	sin, cos := float32(s64), float32(c64)
	focal := float32(h / 2 / math.Tan(fov/2))
	cx, cy, d, my := float32(w/2), float32(h/2), float32(dist), float32(midY)
	near, far := float32(math.MaxFloat32), float32(0)
	for i := range m.verts {
		v := &m.verts[i]
		if s := v.same; s != int32(i) { // déjà calculé
			m.out[i].DstX, m.out[i].DstY, m.depth[i] = m.out[s].DstX, m.out[s].DstY, m.depth[s]
			continue
		}
		var x, y, z float32
		for j, wt := range v.weight {
			if wt == 0 {
				break // poids rangés du plus grand au plus petit
			}
			b := &m.cur[v.bone[j]]
			x += wt * (b[0]*v.x + b[1]*v.y + b[2]*v.z + b[3])
			y += wt * (b[4]*v.x + b[5]*v.y + b[6]*v.z + b[7])
			z += wt * (b[8]*v.x + b[9]*v.y + b[10]*v.z + b[11])
		}
		depth := d - (z*cos - x*sin)
		k := focal / depth
		m.out[i].DstX = cx + (x*cos+z*sin)*k
		m.out[i].DstY = cy - (y-my)*k
		m.depth[i] = depth
		near, far = min(near, depth), max(far, depth)
	}
	m.sortTriangles(near, far)
}

// sortTriangles remplit idx avec les triangles vus de face, du plus loin au
// plus proche (tri par casiers : rapide, et toujours dans le même ordre).
func (m *model3D) sortTriangles(near, far float32) {
	const bins = 4096
	var count [bins + 1]int32
	scale := float32(bins-1) / (3 * max(far-near, 1e-6))
	const hidden = math.MaxUint16
	top := len(m.keys) - m.over
	for i := range m.keys {
		a, b, c := m.tris[i*3], m.tris[i*3+1], m.tris[i*3+2]
		pa, pb, pc := &m.out[a], &m.out[b], &m.out[c]
		if (pb.DstX-pa.DstX)*(pc.DstY-pa.DstY)-(pb.DstY-pa.DstY)*(pc.DstX-pa.DstX) >= 0 {
			m.keys[i] = hidden // vu de dos (doublure d'un tissu)
			continue
		}
		sum := m.depth[a] + m.depth[b] + m.depth[c]
		if i >= top {
			sum -= 3 * model3DOver
		}
		k := uint16(max(0, (3*far-sum)*scale))
		k = min(k, bins-1)
		m.keys[i] = k
		count[k+1]++
	}
	for i := 1; i <= bins; i++ {
		count[i] += count[i-1]
	}
	for i, k := range m.keys {
		if k != hidden {
			m.order[count[k]] = int32(i)
			count[k]++
		}
	}
	m.idx = m.idx[:0]
	for _, t := range m.order[:count[bins-1]] {
		m.idx = append(m.idx, m.tris[t*3], m.tris[t*3+1], m.tris[t*3+2])
	}
}

// draw dessine le personnage dans dst avec sa texture (après project).
func (m *model3D) draw(dst, tex *ebiten.Image) {
	dst.DrawTriangles(m.out, m.idx, tex, &ebiten.DrawTrianglesOptions{Filter: ebiten.FilterLinear, Address: ebiten.AddressClampToZero})
}

func imageSize(img image.Image) (w, h int) { return img.Bounds().Dx(), img.Bounds().Dy() }
