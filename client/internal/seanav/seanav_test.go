package seanav

import (
	"fmt"
	"math"
	"math/rand"
	"testing"
	"time"
)

// hexIslands : îles d'une mer pleine (nid d'abeille de 220, comme sea_slots).
func hexIslands() []Island {
	var out []Island
	row := 220 * math.Sqrt(3) / 2
	for r := -4; r <= 4; r++ {
		off := 0.0
		if r%2 != 0 {
			off = 110
		}
		for x := -800.0 + off; x <= 800; x += 220 {
			out = append(out, Island{x, float64(r) * row})
		}
	}
	return out
}

func TestStraightLineWhenClear(t *testing.T) {
	n := NewNavigator()
	wx, wy := n.Next("a", -1000, -1000, -1000, 1000, hexIslands())
	if wx != -1000 || wy != 1000 {
		t.Fatalf("ligne droite attendue, eu %v,%v", wx, wy)
	}
}

// Des centaines de trajets au hasard dans une mer pleine : on arrive toujours
// et on ne passe jamais sur une île (sauf celles du départ et de l'arrivée).
func TestNeverCrossIslands(t *testing.T) {
	obs := hexIslands()
	rng := rand.New(rand.NewSource(1))
	n := NewNavigator()
	start := time.Now()
	for k := 0; k < 500; k++ {
		pick := func() (float64, float64) {
			if rng.Intn(3) == 0 { // le centre d'une île (port, attaque)
				o := obs[rng.Intn(len(obs))]
				return o.X, o.Y
			}
			for {
				x, y := rng.Float64()*2400-1200, rng.Float64()*2400-1200
				if !Inside(x, y, obs) {
					return x, y
				}
			}
		}
		x, y := pick()
		gx, gy := pick()
		sx, sy := x, y
		key := fmt.Sprint(k)
		ok := false
		for step := 0; step < 4000; step++ {
			wx, wy := n.Next(key, x, y, gx, gy, obs)
			dx, dy := wx-x, wy-y
			d := math.Hypot(dx, dy)
			if math.Hypot(gx-x, gy-y) < 5 {
				ok = true
				break
			}
			m := math.Min(5, d)
			if d > 0 {
				x += dx / d * m
				y += dy / d * m
			}
			for _, o := range obs {
				if inside(o, sx, sy, 0) || inside(o, gx, gy, 0) {
					continue
				}
				if inside(o, x, y, -8) {
					t.Fatalf("trajet %d : sur l'île %v en (%.0f,%.0f), de (%.0f,%.0f) vers (%.0f,%.0f)", k, o, x, y, sx, sy, gx, gy)
				}
			}
		}
		if !ok {
			t.Fatalf("trajet %d : pas arrivé, de (%.0f,%.0f) vers (%.0f,%.0f), reste en (%.0f,%.0f)", k, sx, sy, gx, gy, x, y)
		}
	}
	t.Logf("500 trajets en %v", time.Since(start))
}

func BenchmarkPath(b *testing.B) {
	obs := hexIslands()
	for i := 0; i < b.N; i++ {
		Path(-1200, -900, 1200, 900, obs)
	}
}
