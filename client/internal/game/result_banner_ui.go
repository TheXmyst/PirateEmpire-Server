package game

import (
	"fmt"
	"image/color"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/TheXmyst/Sea-Dogs/client/internal/domain"
	"github.com/hajimehoshi/ebiten/v2"
)

// result_banner_ui.go : le résultat d'un combat sur la bannière dessinée par
// Kevin (drapeau vert, crâne, parchemin doré ; 11/12/2026). Titre sur le
// parchemin, butin et pertes dans la zone verte, boutons sous le filet doré.
// « Rapport » ouvre l'ancienne fenêtre détaillée (manches, duel).

var (
	bannerImg      *ebiten.Image
	bannerTried    bool
	bannerOpenRes  *domain.CombatResult
	bannerOpenedAt time.Time
)

func resultBannerImage() *ebiten.Image {
	if !bannerTried {
		bannerTried = true
		bannerImg = loadImage("resources/ui/combat_banner.png")
	}
	return bannerImg
}

type bannerLayout struct {
	x, y, w, h          float64
	replay, detail, end uiBox
	hasReplay           bool
}

func (g *Game) resultBannerLayout() bannerLayout {
	sw, sh := float64(g.screenWidth), float64(g.screenHeight)
	ratio := 720.0 / 790.0
	if img := resultBannerImage(); img != nil {
		ratio = float64(img.Bounds().Dx()) / float64(img.Bounds().Dy())
	}
	h := math.Min(sh*0.96, 780)
	w := h * ratio
	if w > sw*0.92 {
		w = sw * 0.92
		h = w / ratio
	}
	L := bannerLayout{x: math.Round(sw/2 - w/2), y: math.Round(sh/2 - h/2), w: w, h: h}
	L.hasReplay = canAnimateCombat(g.ui.PveCombatResult)
	bh := math.Max(38, h*0.06)
	cy := L.y + h*0.735
	left, right := L.x+w*0.2, L.x+w*0.8
	gap := 10.0
	n := 2.0
	if L.hasReplay {
		n = 3
	}
	bw := (right - left - gap*(n-1)) / n
	bx := left
	if L.hasReplay {
		L.replay = uiBox{bx, cy - bh/2, bw, bh}
		bx += bw + gap
	}
	L.detail = uiBox{bx, cy - bh/2, bw, bh}
	L.end = uiBox{bx + bw + gap, cy - bh/2, bw, bh}
	return L
}

type bannerRow struct {
	label, value string
	head, note   bool
	good, bad    bool
}

// resultBannerRows : les lignes de la zone verte.
func (g *Game) resultBannerRows() []bannerRow {
	res, rep := g.ui.PveCombatResult, g.ui.PveResultReport
	var rows []bannerRow
	if res == nil {
		return []bannerRow{{label: "Le résultat du combat n'a pas pu être chargé.", note: true}}
	}
	if b := g.ui.PveBossReport; b != nil {
		rows = append(rows,
			bannerRow{label: "Dégâts infligés", value: fmtThousands(b.Damage), good: true},
			bannerRow{label: "PV du boss", value: fmtThousands(b.HP) + " / " + fmtThousands(b.HPMax)},
			bannerRow{label: "Tes attaques du jour", value: fmt.Sprintf("%d / %d", b.AttemptsUsed, b.AttemptsMax)},
			bannerRow{label: "Tes dégâts du jour", value: fmtThousands(b.MyDamage)})
		if rep != nil && rep.Enemy != "" {
			rows = append([]bannerRow{{label: rep.Enemy, head: true}}, rows...)
		}
		return rows
	}
	if rep == nil || rep.Side == "defense" {
		return []bannerRow{{label: res.ReasonMessage, note: true}}
	}
	if rep.Enemy != "" {
		rows = append(rows, bannerRow{label: "Contre " + rep.Enemy, head: true})
	}
	lost := len(res.ShipsDestroyedA)
	switch res.Winner {
	case "fleet_a":
		keys := make([]string, 0, len(rep.Loot))
		for k := range rep.Loot {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			name := resourceNameFR[k]
			if k == "captain_ticket" {
				name = "Tickets"
			}
			if name == "" {
				name = k
			}
			if r := []rune(name); len(r) > 0 {
				name = strings.ToUpper(string(r[0])) + string(r[1:])
			}
			rows = append(rows, bannerRow{label: name, value: "+" + fmtThousands(rep.Loot[k]), good: true})
		}
		if len(res.ShipsDestroyedB) > 0 {
			rows = append(rows, bannerRow{label: "Navires ennemis coulés", value: fmt.Sprint(len(res.ShipsDestroyedB))})
		}
		v := "aucun"
		if lost > 0 {
			v = fmt.Sprint(lost)
		}
		rows = append(rows, bannerRow{label: "Navires perdus", value: v, bad: lost > 0})
		if extra := eliteDropText(rep); extra != "" {
			rows = append(rows, bannerRow{label: "Dans ton Sac : " + extra + ".", note: true})
		}
		if rep.Overload != "" {
			rows = append(rows, bannerRow{label: rep.Overload + " au retour.", note: true})
		}
		if rep.LootLeft >= 1 {
			rows = append(rows, bannerRow{label: fmt.Sprintf("Cale pleine : %s laissés sur l'épave.", fmtThousands(rep.LootLeft)), note: true})
		}
	case "fleet_b":
		v := "aucun, ta flotte s'est échappée"
		if lost > 0 {
			v = fmt.Sprint(lost)
		}
		rows = append(rows, bannerRow{label: "Navires coulés", value: v, bad: lost > 0})
		if rep.MilitiaLost > 0 {
			rows = append(rows, bannerRow{label: "Matelots perdus", value: fmtThousands(float64(rep.MilitiaLost)), bad: true})
		}
		if rep.CaptainInjuredUntil != nil {
			name := rep.CaptainName
			if name == "" {
				name = "Ton capitaine"
			}
			rows = append(rows, bannerRow{label: fmt.Sprintf("%s est blessé jusqu'à %s (Infirmerie).", name, rep.CaptainInjuredUntil.Local().Format("15h04")), note: true})
		}
	default:
		rows = append(rows, bannerRow{label: "Personne ne l'emporte.", note: true})
	}
	return rows
}

func (g *Game) drawResultBanner(screen *ebiten.Image) {
	res := g.ui.PveCombatResult
	if bannerOpenRes != res || bannerOpenedAt.IsZero() {
		bannerOpenRes, bannerOpenedAt = res, time.Now()
	}
	q := math.Min(1, time.Since(bannerOpenedAt).Seconds()/0.5)
	e := 1 - math.Pow(1-q, 3)
	drawDimBackground(screen, uint8(150*q))
	L := g.resultBannerLayout()
	scrollBlocker(L.x, L.y, L.w, L.h)
	dy := -(1 - e) * L.h * 0.5
	x, y, w, h := L.x, L.y+dy, L.w, L.h

	img := resultBannerImage()
	if img != nil {
		op := &ebiten.DrawImageOptions{Filter: ebiten.FilterLinear}
		op.GeoM.Scale(w/float64(img.Bounds().Dx()), h/float64(img.Bounds().Dy()))
		op.GeoM.Translate(x, y)
		op.ColorScale.ScaleAlpha(float32(q))
		screen.DrawImage(img, op)
	} else {
		drawThemePanel(screen, x+w*0.12, y+h*0.12, w*0.76, h*0.76, 18)
	}

	// Titre sur le parchemin.
	title := "Égalité"
	switch {
	case g.ui.PveBossReport != nil && g.ui.PveBossReport.Killed:
		title = "Le boss est tombé !"
	case g.ui.PveBossReport != nil:
		title = "Boss touché !"
	case res != nil && res.Winner == "fleet_a":
		title = "Victoire !"
	case res != nil && res.Winner == "fleet_b":
		title = "Défaite…"
	}
	tf := titleFace(math.Round(h * 0.048))
	ty := y + h*0.258 - h*0.03
	drawText(screen, title, tf, x+w/2, ty+1.5, color.NRGBA{255, 240, 190, 150}, alignCenter)
	drawText(screen, title, tf, x+w/2, ty, color.RGBA{58, 31, 8, 255}, alignCenter)

	// Lignes (après la descente de la bannière).
	if q >= 1 {
		left, right := x+w*0.21, x+w*0.79
		top, bottom := y+h*0.355, y+h*0.66
		size := math.Max(13, math.Round(h*0.028))
		lh := size * 1.75
		cy := top
		for _, r := range g.resultBannerRows() {
			if cy+lh > bottom {
				break
			}
			switch {
			case r.head:
				f := bodyFace(size, true)
				drawText(screen, ellipsize(r.label, f, right-left), f, x+w/2, cy, themeGold, alignCenter)
				cy += lh * 1.15
			case r.note:
				f := bodyFace(size-1, false)
				for _, l := range wrapText(r.label, f, right-left) {
					if cy+lh > bottom {
						break
					}
					drawText(screen, l, f, left, cy, themeText, alignLeft)
					cy += lh * 0.85
				}
			default:
				f, fb := bodyFace(size, false), bodyFace(size, true)
				drawText(screen, r.label, f, left, cy, themeText, alignLeft)
				clr := color.Color(themeText)
				if r.good {
					clr = color.RGBA{155, 224, 127, 255}
				} else if r.bad {
					clr = color.RGBA{238, 120, 96, 255}
				}
				drawText(screen, r.value, fb, right, cy, clr, alignRight)
				cy += lh
			}
		}
		if L.hasReplay {
			drawButton(screen, L.replay.x, L.replay.y+dy, L.replay.w, L.replay.h, "Revoir", btnSecondary)
		}
		drawButton(screen, L.detail.x, L.detail.y+dy, L.detail.w, L.detail.h, "Rapport", btnSecondary)
		drawButton(screen, L.end.x, L.end.y+dy, L.end.w, L.end.h, "Fermer", btnPrimary)
	}
}

// updateResultBanner : boutons de la bannière ; la fenêtre garde le pointeur.
func (g *Game) updateResultBanner() bool {
	L := g.resultBannerLayout()
	defer capturePointer()
	if isKeyJustPressed(ebiten.KeyEscape) {
		g.closeResultBanner()
		return true
	}
	if !isMouseJustPressed(ebiten.MouseButtonLeft) || time.Since(bannerOpenedAt) < 400*time.Millisecond {
		return true
	}
	mx, my := cursorPosition()
	fx, fy := float64(mx), float64(my)
	switch {
	case L.hasReplay && L.replay.has(fx, fy):
		res, boss := g.ui.PveCombatResult, g.ui.PveBossReport
		enemy := ""
		if g.ui.PveResultReport != nil {
			enemy = g.ui.PveResultReport.Enemy
		}
		g.ui.ShowPveResultUI = false
		g.startCombatAnim(res, boss, enemy, func() {
			g.ui.ShowPveResultUI = true
			bannerOpenedAt = time.Now()
		})
	case L.detail.has(fx, fy):
		g.ui.PveResultDetail = true
		g.ui.PveResultScroll = 0
	case L.end.has(fx, fy), !(uiBox{L.x + L.w*0.08, L.y, L.w * 0.84, L.h}).has(fx, fy):
		g.closeResultBanner()
	}
	return true
}

func (g *Game) closeResultBanner() {
	g.ui.ShowPveResultUI = false
	g.ui.PveResultDetail = false
	bannerOpenRes = nil
	g.Log("[PVE UI] close")
}
