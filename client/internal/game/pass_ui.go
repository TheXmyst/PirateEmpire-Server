package game

import (
	"fmt"
	"image/color"
	"math"

	"time"

	"github.com/TheXmyst/Sea-Dogs/client/internal/client"
	"github.com/hajimehoshi/ebiten/v2"
)

// pass_ui.go : onglet « Passe de combat » de la Boutique (07/12/2026).
// 40 paliers sur 2 pistes (gratuite, premium) affichés par pages de 8, la
// barre d'XP de la saison, « Tout récupérer » et l'offre premium en bas.

const passPageSize = 8

// passLayout : les zones de l'onglet.
type passLayout struct {
	prev, next hudRect
	free, prem []hudRect // cases de la page affichée
	tiers      []int     // palier de chaque colonne
	claim      hudRect
	strip      hudRect // offre premium
}

func (g *Game) fetchBattlePass() {
	s := &g.shop
	go func() {
		d, err := g.api.GetBattlePass()
		if err != nil {
			g.Log("[PASS] passe indisponible : %v", err)
			return
		}
		if s.pass == nil {
			// Première ouverture : la page du prochain palier.
			s.passPage = passPageFor(d)
		}
		s.pass = d
	}()
}

func passPageFor(d *client.BattlePass) int {
	t := d.Tier
	if t >= len(d.Tiers) {
		t = len(d.Tiers) - 1
	}
	if t < 0 {
		t = 0
	}
	return t / passPageSize
}

func (g *Game) claimBattlePass() {
	s := &g.shop
	if s.busy {
		return
	}
	s.busy = true
	go func() {
		defer func() { s.busy = false }()
		d, err := g.api.ClaimBattlePass()
		if err != nil {
			g.shopNotice("Passe de combat", friendlyError(err))
			g.fetchBattlePass()
			return
		}
		s.pass = d
		g.showToast("Reçu : " + grantLinesText(d.Granted))
		g.afterShopDelivery()
	}()
}

func (g *Game) passPages() int {
	if g.shop.pass == nil || len(g.shop.pass.Tiers) == 0 {
		return 1
	}
	return (len(g.shop.pass.Tiers) + passPageSize - 1) / passPageSize
}

func (g *Game) passLayoutFor(a hudRect) passLayout {
	s := &g.shop
	var P passLayout
	y0 := a.y + 86
	labelW := 78.0
	P.prev = hudRect{a.x + 16 + labelW, y0 + 26, 30, 218}
	P.next = hudRect{a.x + a.w - 16 - 30, y0 + 26, 30, 218}
	gap := 6.0
	x0 := P.prev.x + P.prev.w + gap
	cw := (P.next.x - gap - x0 - float64(passPageSize-1)*gap) / passPageSize
	if s.pass != nil {
		if s.passPage >= g.passPages() {
			s.passPage = g.passPages() - 1
		}
		for i := 0; i < passPageSize; i++ {
			t := s.passPage*passPageSize + i + 1
			if t > len(s.pass.Tiers) {
				break
			}
			x := x0 + float64(i)*(cw+gap)
			P.tiers = append(P.tiers, t)
			P.free = append(P.free, hudRect{x, y0 + 26, cw, 106})
			P.prem = append(P.prem, hudRect{x, y0 + 138, cw, 106})
		}
	}
	P.claim = hudRect{a.x + 16, y0 + 258, 250, 42}
	P.strip = hudRect{a.x + 16, y0 + 312, a.w - 32, a.h - (y0 + 312 - a.y) - 10}
	return P
}

func (g *Game) drawShopPass(screen *ebiten.Image, L shopLayout) {
	s := &g.shop
	a := L.area
	d := s.pass
	if d == nil {
		drawText(screen, "Ouverture du passe…", bodyFace(15, false), a.x+a.w/2, a.y+a.h/2, themeMuted, alignCenter)
		return
	}
	P := g.passLayoutFor(a)
	tiers := len(d.Tiers)
	drawText(screen, fmt.Sprintf("Saison %d", d.Season), titleFace(20), a.x+16, a.y+10, themeGold, alignLeft)
	left := int(time.Until(d.EndsAt).Seconds())
	drawText(screen, fmt.Sprintf("Palier %d / %d   ·   fin de saison dans %s", d.Tier, tiers, humanDuration(left)),
		bodyFace(13, true), a.x+a.w-16, a.y+16, themeText, alignRight)

	// Barre d'XP vers le prochain palier.
	inTier, label := 0, ""
	if d.TierXP > 0 && d.Tier < tiers {
		inTier = d.XP - d.Tier*d.TierXP
		label = fmt.Sprintf("%d XP  ·  %d / %d vers le palier %d", d.XP, inTier, d.TierXP, d.Tier+1)
	} else if d.BonusEvery > 0 {
		inTier = (d.XP - tiers*d.TierXP) % d.BonusEvery
		label = fmt.Sprintf("%d XP  ·  %d / %d vers le prochain coffre bonus", d.XP, inTier, d.BonusEvery)
	}
	full := d.TierXP
	if d.Tier >= tiers && d.BonusEvery > 0 {
		full = d.BonusEvery
	}
	p := 0.0
	if full > 0 {
		p = float64(inTier) / float64(full)
	}
	drawProgressBar(screen, a.x+16, a.y+44, a.w-32, 10, p, themeGold)
	drawText(screen, label, bodyFace(12, true), a.x+16, a.y+60, themeText, alignLeft)
	drawText(screen, "XP = points des quêtes du jour + 100 par quête de la semaine", bodyFace(12, false), a.x+a.w-16, a.y+60, themeMuted, alignRight)

	// Étiquettes des pistes.
	if len(P.free) > 0 {
		lx := a.x + 16 + 39
		drawText(screen, "Gratuit", bodyFace(13, true), lx, P.free[0].y+P.free[0].h/2-8, themeText, alignCenter)
		drawIcon(screen, "crown", lx, P.prem[0].y+P.prem[0].h/2-16, 20, themeGold)
		drawText(screen, "Premium", bodyFace(13, true), lx, P.prem[0].y+P.prem[0].h/2+2, themeGold, alignCenter)
	}
	// Flèches de page.
	for i, r := range []hudRect{P.prev, P.next} {
		on := (i == 0 && s.passPage > 0) || (i == 1 && s.passPage < g.passPages()-1)
		kind := btnSecondary
		if !on {
			kind = btnDisabled
		}
		drawButton(screen, r.x, r.y, r.w, r.h, []string{"‹", "›"}[i], kind)
	}
	for i, t := range P.tiers {
		tier := d.Tiers[t-1]
		r := P.free[i]
		clr := color.Color(themeMuted)
		if tier.Reached {
			clr = themeGold
		}
		big := t%5 == 0
		f := bodyFace(12.5, true)
		if big {
			f = titleFace(15)
		}
		drawText(screen, fmt.Sprintf("%d", t), f, r.x+r.w/2, r.y-22, clr, alignCenter)
		g.drawPassCell(screen, r, tier.Free, tier.Reached, tier.FreeClaimed, true, big, false)
		g.drawPassCell(screen, P.prem[i], tier.Premium, tier.Reached, tier.PremiumClaimed, d.Premium, big, true)
	}

	label2, kind := "Tout récupérer", btnPrimary
	if d.Claimable > 0 {
		label2 = fmt.Sprintf("Tout récupérer (%d)", d.Claimable)
	} else {
		kind = btnDisabled
	}
	if s.busy {
		kind = btnDisabled
	}
	drawButton(screen, P.claim.x, P.claim.y, P.claim.w, P.claim.h, label2, kind)
	info := ""
	if d.BonusEvery > 0 {
		info = fmt.Sprintf("Après le palier %d : un coffre bonus tous les %d XP.", tiers, d.BonusEvery)
		if d.BonusEarned > 0 {
			info += fmt.Sprintf(" Pris : %d / %d.", d.BonusClaimed, d.BonusEarned)
		}
	}
	if !d.Premium {
		info = "Piste premium verrouillée : avec le passe premium, tu récupères aussi les paliers déjà franchis. " + info
	}
	f := bodyFace(12, false)
	for i, line := range wrapText(info, f, a.x+a.w-16-(P.claim.x+P.claim.w+16)) {
		if i > 1 {
			break
		}
		drawText(screen, line, f, P.claim.x+P.claim.w+16, P.claim.y+4+float64(i)*lineH(17), themeMuted, alignLeft)
	}
	g.drawPassOffer(screen, L, P)
}

// drawPassCell : une case de récompense d'un palier.
func (g *Game) drawPassCell(screen *ebiten.Image, r hudRect, grants []client.GrantLine, reached, claimed, unlocked, big, premium bool) {
	fill := color.Color(color.NRGBA{60, 38, 20, 200})
	border := color.Color(themeGoldDim)
	if premium {
		fill = color.NRGBA{70, 44, 90, 200}
	}
	if big {
		fill = color.NRGBA{95, 60, 25, 215}
		if premium {
			fill = color.NRGBA{100, 60, 130, 215}
		}
	}
	ready := reached && !claimed && unlocked
	if ready {
		a := 0.55 + 0.45*math.Sin(float64(time.Now().UnixMilli())/250)
		fillRoundRect(screen, r.x-3, r.y-3, r.w+6, r.h+6, 10, withAlpha(themeGold, 0.25*a+0.1))
		border = themeGold
	}
	fillRoundRect(screen, r.x, r.y, r.w, r.h, 8, fill)
	strokeRoundRect(screen, r.x, r.y, r.w, r.h, 8, 1.5, border)
	tiles, th := rewardTileRects(len(grants), 2, r.x+6, r.y+8, r.w-12, 54, 4)
	for k, gl := range grants {
		g.drawRewardTile(screen, gl, tiles[k].x, tiles[k].y, tiles[k].w)
		g.shop.tips = append(g.shop.tips, tipSpot{tiles[k], grantTip(gl)})
	}
	f := bodyFace(12, false)
	ty := r.y + 8 + th + 5
	maxLines := 2
	if len(grants) > 1 {
		maxLines = 1
	}
	for _, gl := range grants {
		for k, line := range wrapText(grantName(gl), f, r.w-8) {
			if k == maxLines || ty > r.y+r.h-16 {
				break
			}
			if k == maxLines-1 {
				line = ellipsize(line, f, r.w-8)
			}
			drawText(screen, line, f, r.x+r.w/2, ty, themeText, alignCenter)
			ty += lineH(15)
		}
	}
	switch {
	case claimed:
		fillRoundRect(screen, r.x, r.y, r.w, r.h, 8, color.NRGBA{10, 40, 15, 150})
		fillRoundRect(screen, r.x+8, r.y+r.h-26, r.w-16, 20, 6, color.NRGBA{30, 90, 40, 230})
		drawText(screen, "Pris ✓", bodyFace(12, true), r.x+r.w/2, r.y+r.h-24, themeGreen, alignCenter)
	case !unlocked:
		fillRoundRect(screen, r.x, r.y, r.w, r.h, 8, color.NRGBA{0, 0, 0, 90})
	case !reached:
		fillRoundRect(screen, r.x, r.y, r.w, r.h, 8, color.NRGBA{0, 0, 0, 115})
	}
}

// drawPassOffer : l'offre premium (pack de l'onglet) en bandeau.
func (g *Game) drawPassOffer(screen *ebiten.Image, L shopLayout, P passLayout) {
	s := &g.shop
	if len(L.cards) == 0 {
		return
	}
	c := L.cards[0]
	r := P.strip
	drawCard(screen, r.x, r.y, r.w, r.h, false)
	drawIcon(screen, "sword", r.x+34, r.y+r.h/2, 30, themeGold)
	tx := r.x + 64
	drawText(screen, c.pack.Name, bodyFace(15, true), tx, r.y+10, themeText, alignLeft)
	sub := "Ouvre la piste premium pendant 30 jours + un lot de départ : " + grantLinesText(c.pack.Grants) + "."
	clr := color.Color(themeMuted)
	if s.pass != nil && s.pass.Premium && s.pass.PremiumUntil != nil {
		sub, clr = "Passe premium actif jusqu'au "+s.pass.PremiumUntil.Local().Format("02/01/2006")+". Un nouvel achat le prolonge.", themeGold
	}
	f := bodyFace(12, false)
	for i, line := range wrapText(sub, f, c.buy.x-tx-12) {
		if i > 2 {
			break
		}
		drawText(screen, line, f, tx, r.y+34+float64(i)*lineH(16), clr, alignLeft)
	}
	price := "1000 €"
	if s.data != nil && s.data.PriceLabel != "" {
		price = s.data.PriceLabel
	}
	kind := btnPrimary
	if s.busy {
		kind = btnDisabled
	}
	drawButton(screen, c.buy.x, c.buy.y, c.buy.w, c.buy.h, price, kind)
	drawButton(screen, c.gift.x, c.gift.y, c.gift.w, c.gift.h, "Offrir", btnSecondary)
}

// passClick : clic dans l'onglet du passe. true si le clic est pris.
func (g *Game) passClick(L shopLayout, mx, my float64) bool {
	s := &g.shop
	if s.pass == nil {
		return false
	}
	P := g.passLayoutFor(L.area)
	switch {
	case P.prev.has(mx, my):
		if s.passPage > 0 {
			s.passPage--
		}
		return true
	case P.next.has(mx, my):
		if s.passPage < g.passPages()-1 {
			s.passPage++
		}
		return true
	case P.claim.has(mx, my):
		if s.pass.Claimable > 0 {
			g.claimBattlePass()
		}
		return true
	}
	for i := range P.tiers {
		if (P.free[i].has(mx, my) || P.prem[i].has(mx, my)) && s.pass.Claimable > 0 {
			g.claimBattlePass()
			return true
		}
	}
	return false
}

// passPackCard : la carte de l'offre premium, placée dans le bandeau.
func passPackCard(p client.ShopPack, strip hudRect) shopCard {
	c := shopCard{pack: p, r: strip}
	by := strip.y + strip.h/2 - 17
	c.gift = hudRect{strip.x + strip.w - 14 - 100, by, 100, 34}
	c.buy = hudRect{c.gift.x - 10 - 120, by, 120, 34}
	return c
}
