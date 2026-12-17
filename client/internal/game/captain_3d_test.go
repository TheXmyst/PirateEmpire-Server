package game

import (
	"math"
	"os"
	"testing"
	"time"
)

func loadTestModel(tb testing.TB, path string) *model3D {
	tb.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		tb.Fatal(err)
	}
	m, err := parseModel3D(data, 1024, 1024)
	if err != nil {
		tb.Fatal(err)
	}
	return m
}

// Chaque capitaine 3D a ses deux versions, lisibles, et ses animations
// s'enchaînent sans saut (même pose au début et à la fin).
func TestCaptain3DModels(t *testing.T) {
	for id := range captain3DModels {
		for _, dir := range []string{"", "web/"} {
			m := loadTestModel(t, "resources/assets/captains/3d/"+dir+id+".sd3")
			if m.clips <= clipTurn {
				t.Fatalf("%s%s : animation absente", dir, id)
			}
			m.setPose(clipBreath, 0)
			ref := append([][12]float32(nil), m.cur...)
			for clip := 0; clip < m.clips; clip++ {
				for _, at := range []float64{0, 1} {
					m.setPose(clip, at)
					for b := range ref {
						for j := range ref[b] {
							if math.Abs(float64(ref[b][j]-m.cur[b][j])) > 1e-3 {
								t.Fatalf("%s%s : saut à l'animation %d (t=%v, os %d)", dir, id, clip, at, b)
							}
						}
					}
				}
			}
			m.project(400, 900, 0, 5, captain3DMidY, 0.42)
			if n := len(m.idx) / 3; n < len(m.tris)/3/4 {
				t.Fatalf("%s%s : seulement %d triangles visibles", dir, id, n)
			}
		}
	}
}

func TestParseModel3DRefusesBadFiles(t *testing.T) {
	data, err := os.ReadFile("resources/assets/captains/3d/mist_shadow.sd3")
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]byte{nil, []byte("SD3D"), data[:len(data)/2]} {
		if _, err := parseModel3D(bad, 1, 1); err == nil {
			t.Fatal("fichier abîmé accepté")
		}
	}
}

func BenchmarkCaptain3D(b *testing.B) {
	m := loadTestModel(b, "resources/assets/captains/3d/mist_shadow.sd3")
	for i := 0; i < b.N; i++ {
		m.setPose(clipTurn, 0.4)
		m.project(640, 900, 0.5, 5, captain3DMidY, 0.42)
	}
}

// Un doigt qui glisse sur le capitaine le fait tourner, en passant par la
// vraie boucle du jeu (sur l'île, la fenêtre Capitaines n'écoute sinon que
// les clics).
func TestCaptain3DTurnsWithFinger(t *testing.T) {
	saved := pointer
	defer func() { pointer, captain3DState.cur = saved, nil }()
	for _, state := range []GameState{StatePlaying, StateWorldMap} {
		c := &captain3D{id: "mist_shadow", rect: hudRect{100, 100, 300, 400}}
		captain3DState.cur = c
		g := &Game{state: state, camZoom: 1, logChan: make(chan LogEntry, 100)}
		g.ui.ShowCaptainUI = true
		finger := func(x int, down, pressed bool) {
			c.lastDraw = time.Now()
			pointer = pointerState{zoomFactor: 1, usingTouch: true, primaryActive: pressed, pressed: pressed, justDown: down, x: x, y: 250}
			if err := g.updateByState(); err != nil {
				t.Fatal(err)
			}
		}
		finger(150, true, true)
		for x := 160; x <= 300; x += 10 {
			finger(x, false, true)
		}
		if want := math.Pi / 2; math.Abs(c.angle-want) > 0.01 {
			t.Errorf("état %v : angle %.2f, attendu %.2f", state, c.angle, want)
		}
		finger(-10000, false, false)
		if c.dragging {
			t.Errorf("état %v : le doigt est levé mais le capitaine suit encore", state)
		}
	}
}
