package game

import (
	"fmt"
	"image/color"
	"math"
	"strings"
	"time"

	"github.com/TheXmyst/Sea-Dogs/client/internal/client"
	"github.com/google/uuid"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
)

// shop_ui.go : la Boutique (bouton rond avec un coffre, en haut de l'écran).
//   - onglet Récompenses : le calendrier de connexion de 7 jours (une case
//     par jour, le 7e jour donne un ticket légendaire garanti) ;
//   - onglets Passe de combat, VIP, Ressources, Tickets : les offres, toutes
//     au même prix affiché, avec « Offrir » pour faire un cadeau à un joueur.
// Aucun paiement réel pour l'instant : le serveur répond que le paiement
// n'est pas disponible, sauf pour un admin, pour qui tout est gratuit.
// La pastille rouge du bouton dit que la case du jour attend.

const shopDailyPollEvery = 5 * time.Minute

type shopUI struct {
	playerID uuid.UUID

	daily         *client.DailyRewards
	dailyAt       time.Time
	dailyFetching bool
	// Ouverture automatique du calendrier : au plus une fois par jour, et
	// seulement tant que la case du jour n'est pas prise.
	autoPending bool
	autoShownOn string // jour (AAAA-MM-JJ) de la dernière ouverture automatique

	open    bool
	tab     string
	data    *client.Shop
	busy    bool
	scrollY float64
	// areaY : défilement des onglets Récompenses et Passe quand l'écran est
	// trop court pour les afficher en entier (téléphone).
	areaY float64

	// Passe de combat : la saison et la page de paliers affichée.
	pass     *client.BattlePass
	passPage int

	// Offrir : le pack choisi et le pseudo tapé.
	gift      *client.ShopPack
	giftTo    string
	giftFocus bool
	giftErr   string

	// Petite fenêtre d'information (paiement indisponible, cadeau envoyé...).
	noticeTitle, notice string

	// Bulles d'aide des tuiles de récompense : les zones dessinées à la
	// dernière image, et celle touchée (mobile).
	tips []tipSpot
	tip  *tipSpot
}

// ---------------------------------------------------------------------------
// Données

func (g *Game) updateShop() {
	if g.player == nil || g.state == StateLogin {
		return
	}
	s := &g.shop
	if s.playerID != g.player.ID {
		*s = shopUI{playerID: g.player.ID}
	}
	// La case du jour attend : on ouvre le calendrier tout seul, dès que
	// l'île est affichée sans fenêtre ni tutoriel par-dessus.
	if s.autoPending && !s.open && g.state == StatePlaying && !g.IsModalOpen() && !g.tutorialActive() {
		s.autoPending, s.autoShownOn = false, time.Now().Format("2006-01-02")
		g.openShopUI("daily")
	}
	if s.dailyFetching {
		return
	}
	due := s.daily == nil || time.Since(s.dailyAt) >= shopDailyPollEvery
	if s.daily != nil && !s.daily.CanClaim && time.Since(s.dailyAt) > time.Duration(s.daily.NextInSeconds+5)*time.Second {
		due = true // minuit est passé : nouvelle case
	}
	if due && time.Since(s.dailyAt) >= 20*time.Second {
		g.fetchDailyRewards()
	}
}

func (g *Game) fetchDailyRewards() {
	s := &g.shop
	s.dailyFetching = true
	s.dailyAt = time.Now()
	go func() {
		defer func() { s.dailyFetching = false }()
		d, err := g.api.GetDailyRewards()
		if err != nil {
			g.Log("[SHOP] calendrier indisponible : %v", err)
			return
		}
		s.daily = d
		s.dailyAt = time.Now()
		s.autoPending = d.CanClaim && s.autoShownOn != time.Now().Format("2006-01-02")
		g.fetchBattlePass()
	}()
}

func (g *Game) fetchShop() {
	s := &g.shop
	go func() {
		d, err := g.api.GetShop()
		if err != nil {
			g.Log("[SHOP] boutique indisponible : %v", err)
			return
		}
		s.data = d
	}()
}

// shopBadge : la case du jour, un palier du carnet ou du passe attend.
func (g *Game) shopBadge() bool { return g.dailyTabBadge() || g.passBadge() }

// passBadge : un palier du passe attend.
func (g *Game) passBadge() bool { return g.shop.pass != nil && g.shop.pass.Claimable > 0 }

// dailyTabBadge : la case du jour ou un palier du carnet attend.
func (g *Game) dailyTabBadge() bool {
	d := g.shop.daily
	if d == nil {
		return false
	}
	if d.CanClaim {
		return true
	}
	for _, m := range d.Monthly {
		if m.Ready && !m.Claimed {
			return true
		}
	}
	return false
}

func (g *Game) openShopUI(tab string) {
	g.closeMainPanels()
	s := &g.shop
	s.open = true
	s.tab = tab
	if s.tab == "" {
		s.tab = "daily"
	}
	s.scrollY = 0
	s.gift = nil
	s.notice = ""
	g.fetchShop()
	if !s.dailyFetching {
		g.fetchDailyRewards()
	}
}

func (g *Game) shopNotice(title, msg string) {
	g.shop.noticeTitle, g.shop.notice = title, msg
}

func (g *Game) afterShopDelivery() {
	g.fetchInventory()
	g.fetchShop()
	g.refreshStatusSoon()
}

func (g *Game) claimDailyReward() {
	s := &g.shop
	if s.busy {
		return
	}
	s.busy = true
	go func() {
		defer func() { s.busy = false }()
		res, err := g.api.ClaimDailyReward()
		if err != nil {
			g.shopNotice("Récompense du jour", friendlyError(err))
			g.fetchDailyRewards()
			return
		}
		s.daily = &res.Daily
		s.dailyAt = time.Now()
		g.showToast("Reçu : " + grantLinesText(res.Granted))
		g.afterShopDelivery()
	}()
}

func (g *Game) shopBuy(p client.ShopPack) {
	s := &g.shop
	if s.busy {
		return
	}
	s.busy = true
	go func() {
		defer func() { s.busy = false }()
		res, err := g.api.ShopBuy(p.ID)
		if err != nil {
			g.shopNotice(p.Name, friendlyError(err))
			return
		}
		g.shopNotice("C'est dans ton Sac !", res.Message+"\n\nContenu : "+grantLinesText(res.Granted)+".")
		g.afterShopDelivery()
	}()
}

func (g *Game) shopSendGift() {
	s := &g.shop
	if s.busy || s.gift == nil {
		return
	}
	to := strings.TrimSpace(s.giftTo)
	if to == "" {
		s.giftErr = "Tape le pseudo du joueur."
		return
	}
	p := *s.gift
	s.busy = true
	s.giftErr = ""
	go func() {
		defer func() { s.busy = false }()
		res, err := g.api.ShopGift(p.ID, to)
		if err != nil {
			msg := friendlyError(err)
			if strings.Contains(msg, "paiement") {
				s.gift, s.giftFocus = nil, false
				g.shopNotice("Offrir « "+p.Name+" »", msg)
				return
			}
			s.giftErr = msg
			return
		}
		s.gift, s.giftFocus = nil, false
		g.shopNotice("Cadeau envoyé !", res.Message+"\n\n"+to+" le trouvera dans son Sac, avec un message dans ses Annonces.")
	}()
}

// grantLinesText : « 2 x Accélérateur 15 min, 1 x Ticket de recrutement ».
func grantLinesText(gs []client.GrantLine) string {
	parts := make([]string, 0, len(gs))
	for _, l := range gs {
		parts = append(parts, fmt.Sprintf("%s x %s", formatThousands(l.Qty), l.Label))
	}
	return strings.Join(parts, ", ")
}

// shopTyping : le champ « Offrir à » reçoit le clavier.
func (g *Game) shopTyping() bool {
	return g.shop.open && g.shop.gift != nil && g.shop.giftFocus
}

// ---------------------------------------------------------------------------
// Bouton rond de la Boutique (barre du haut, à droite des ressources)

func (g *Game) shopButtonCircle() (cx, cy, r float64) {
	bar, _ := g.resourceRects()
	r = 27
	return bar.x + bar.w + 14 + r, bar.y + bar.h/2, r
}

func (g *Game) shopButtonHit(x, y float64) bool {
	cx, cy, r := g.shopButtonCircle()
	return math.Hypot(x-cx, y-cy) <= r+2
}

func (g *Game) drawShopButton(screen *ebiten.Image) {
	cx, cy, r := g.shopButtonCircle()
	mx, my := cursorPositionF()
	hover := g.shopButtonHit(mx, my)
	badge := g.shopBadge()
	// Halo doré qui respire quand un cadeau attend.
	if badge {
		a := 0.25 + 0.2*math.Sin(float64(time.Now().UnixMilli())/300)
		vector.DrawFilledCircle(screen, float32(cx), float32(cy), float32(r+7), withAlpha(themeGold, a), vecAA)
	}
	vector.DrawFilledCircle(screen, float32(cx+1), float32(cy+3), float32(r), color.RGBA{0, 0, 0, 70}, vecAA)
	vector.DrawFilledCircle(screen, float32(cx), float32(cy), float32(r), color.RGBA{70, 40, 16, 235}, vecAA)
	if hover || g.shop.open {
		vector.DrawFilledCircle(screen, float32(cx), float32(cy), float32(r), themePanelHi, vecAA)
	}
	vector.StrokeCircle(screen, float32(cx), float32(cy), float32(r), 2.5, themeGold, vecAA)
	vector.StrokeCircle(screen, float32(cx), float32(cy), float32(r-4), 1, themeGoldDim, vecAA)
	drawIcon(screen, "chest", cx, cy+1, r*1.05, themeGold)
	if badge {
		bx, by := cx+r*0.72, cy-r*0.72
		vector.DrawFilledCircle(screen, float32(bx), float32(by), 9, themeRed, vecAA)
		vector.StrokeCircle(screen, float32(bx), float32(by), 9, 1.5, themeText, vecAA)
		drawText(screen, "!", bodyFace(12, true), bx, by-8, color.White, alignCenter)
	}
	if hover && !pointer.usingTouch {
		label := "Boutique"
		if badge {
			label = "Boutique · récompense du jour !"
		}
		f := bodyFace(12, false)
		tw := textWidth(label, f)
		fillRoundRect(screen, cx-tw/2-8, cy+r+8, tw+16, 22, 8, themePanel)
		drawText(screen, label, f, cx, cy+r+11, themeText, alignCenter)
	}
}

// ---------------------------------------------------------------------------
// Géométrie de la fenêtre (partagée par l'affichage et les clics)

type shopCard struct {
	pack       client.ShopPack
	r          hudRect
	buy, gift  hudRect
	descLines  []string
	grantLines []string // aperçus (« • … »)
	tilesH     float64  // hauteur des tuiles du contenu
}

// packTileRects : les tuiles du contenu d'une offre, à gauche, sur la
// largeur w (rangées de tuiles de 52 px).
func packTileRects(n int, x, y, w float64) ([]hudRect, float64) {
	const size, gap = 52.0, 8.0
	if n <= 0 {
		return nil, 0
	}
	per := int((w + gap) / (size + gap))
	if per < 1 {
		per = 1
	}
	out := make([]hudRect, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, hudRect{x + float64(i%per)*(size+gap), y + float64(i/per)*(size+gap), size, size})
	}
	rows := (n + per - 1) / per
	return out, float64(rows)*size + float64(rows-1)*gap
}

type shopLayout struct {
	win, close, area, list hudRect
	// view : partie visible de l'onglet. Pour Récompenses et Passe, area a sa
	// hauteur naturelle et défile dans view.
	view hudRect
	tabs []hudRect
	// onglet Récompenses
	cells []hudRect
	claim hudRect
	month hudRect   // carnet de bord du mois
	pills []hudRect // ses paliers
	// autres onglets
	cards    []shopCard
	contentH float64
}

const shopCardGap = 12.0

// shopTabNaturalH : hauteur dont les onglets Récompenses et Passe ont besoin.
// Sur un écran plus court, ils défilent.
var shopTabNaturalH = map[string]float64{"daily": 506, "pass": 520}

// dailyCellH : hauteur d'une case du calendrier.
const dailyCellH = 212.0

func (g *Game) shopLayout() shopLayout {
	s := &g.shop
	w := math.Min(880, float64(g.screenWidth)-40)
	h := math.Min(620, float64(g.screenHeight)-40)
	L := shopLayout{win: hudRect{float64(g.screenWidth)/2 - w/2, float64(g.screenHeight)/2 - h/2, w, h}}
	x, y := L.win.x, L.win.y
	L.close = hudRect{x + w - 46, y + 11, 32, 32}
	tabs := g.shopTabs()
	tx := x + 20
	tw := (w - 40 - float64(len(tabs)-1)*6) / float64(len(tabs))
	for range tabs {
		L.tabs = append(L.tabs, hudRect{tx, y + 58, tw, 36})
		tx += tw + 6
	}
	L.area = hudRect{x + 20, y + 104, w - 40, h - 104 - 46}
	L.view = L.area
	if natural := shopTabNaturalH[s.tab]; natural > L.view.h {
		maxY := natural - L.view.h
		s.areaY = math.Max(0, math.Min(s.areaY, maxY))
		L.area = hudRect{L.view.x, L.view.y - s.areaY, L.view.w, natural}
	} else {
		s.areaY = 0
	}

	if s.tab == "daily" {
		n := 7
		if s.daily != nil && len(s.daily.Days) > 0 {
			n = len(s.daily.Days)
		}
		gap := 10.0
		cw := (L.area.w - 32 - float64(n-1)*gap) / float64(n)
		cy := L.area.y + 54
		for i := 0; i < n; i++ {
			L.cells = append(L.cells, hudRect{L.area.x + 16 + float64(i)*(cw+gap), cy, cw, dailyCellH})
		}
		L.claim = hudRect{L.area.x + L.area.w/2 - 140, cy + dailyCellH + 14, 280, 44}
		L.month = hudRect{L.area.x + 16, L.claim.y + L.claim.h + 36, L.area.w - 32, 84}
		m := 4
		if s.daily != nil && len(s.daily.Monthly) > 0 {
			m = len(s.daily.Monthly)
		}
		pg := 10.0
		pw := (L.month.w - 24 - float64(m-1)*pg) / float64(m)
		for i := 0; i < m; i++ {
			L.pills = append(L.pills, hudRect{L.month.x + 12 + float64(i)*(pw+pg), L.month.y + 44, pw, 32})
		}
		return L
	}

	if s.tab == "pass" {
		// Le passe : paliers en haut, l'offre premium en bandeau en bas.
		P := g.passLayoutFor(L.area)
		L.list = P.strip
		if s.data != nil {
			for _, p := range s.data.Packs {
				if p.Tab == "pass" {
					L.cards = append(L.cards, passPackCard(p, P.strip))
					break
				}
			}
		}
		return L
	}

	// Offres de l'onglet : 2 colonnes (1 si l'onglet n'a qu'une offre).
	L.list = hudRect{L.area.x, L.area.y + 40, L.area.w, L.area.h - 40}
	var packs []client.ShopPack
	if s.data != nil {
		for _, p := range s.data.Packs {
			if p.Tab == s.tab {
				packs = append(packs, p)
			}
		}
	}
	cols := 2
	if len(packs) <= 1 {
		cols = 1
	}
	colW := (L.list.w - 24 - float64(cols-1)*shopCardGap) / float64(cols)
	desc, small := bodyFace(12.5, false), bodyFace(12, false)
	cy := L.list.y + 12 - s.scrollY
	rowH := 0.0
	for i, p := range packs {
		col := i % cols
		if col == 0 && i > 0 {
			cy += rowH + shopCardGap
			rowH = 0
		}
		textW := colW - 106
		c := shopCard{pack: p}
		c.descLines = wrapText(p.Description, desc, textW)
		_, c.tilesH = packTileRects(len(p.Grants), 0, 0, textW)
		for _, pv := range p.Preview {
			c.grantLines = append(c.grantLines, wrapText("• "+pv, small, textW)...)
		}
		ch := 44 + float64(len(c.descLines))*lineH(17) + 10 + c.tilesH + 8 + float64(len(c.grantLines))*lineH(16) + 62
		ch = math.Max(ch, 170)
		c.r = hudRect{L.list.x + 12 + float64(col)*(colW+shopCardGap), cy, colW, ch}
		rowH = math.Max(rowH, ch)
		L.cards = append(L.cards, c)
	}
	// Même hauteur pour les cartes d'une rangée, boutons en bas.
	for i := range L.cards {
		row := i / cols
		hMax := 0.0
		for j := row * cols; j < len(L.cards) && j < (row+1)*cols; j++ {
			hMax = math.Max(hMax, L.cards[j].r.h)
		}
		c := &L.cards[i]
		c.r.h = hMax
		by := c.r.y + c.r.h - 46
		c.buy = hudRect{c.r.x + c.r.w - 16 - 120 - 10 - 110, by, 120, 34}
		c.gift = hudRect{c.r.x + c.r.w - 16 - 110, by, 110, 34}
	}
	if len(L.cards) > 0 {
		cy += rowH
	}
	L.contentH = cy + 12 + s.scrollY - L.list.y
	return L
}

func (g *Game) shopTabs() []client.ShopTab {
	if g.shop.data != nil && len(g.shop.data.Tabs) > 0 {
		return g.shop.data.Tabs
	}
	return []client.ShopTab{{ID: "daily", Name: "Récompenses"}, {ID: "pass", Name: "Passe de combat"},
		{ID: "vip", Name: "VIP"}, {ID: "resources", Name: "Ressources"}, {ID: "tickets", Name: "Tickets"}}
}

// ---------------------------------------------------------------------------
// Affichage

func (g *Game) drawShopUI(screen *ebiten.Image) {
	s := &g.shop
	if !s.open {
		return
	}
	L := g.shopLayout()
	s.tips = s.tips[:0]
	drawDimBackground(screen, 160)
	scrollBlocker(L.win.x, L.win.y, L.win.w, L.win.h)
	drawWindowFrame(screen, L.win.x, L.win.y, L.win.w, L.win.h, "Boutique")
	drawCloseButton(screen, L.close.x+16, L.close.y+16, 16)
	for i, t := range g.shopTabs() {
		r := L.tabs[i]
		drawTab(screen, r.x, r.y, r.w, r.h, t.Name, s.tab == t.ID)
		if (t.ID == "daily" && g.dailyTabBadge()) || (t.ID == "pass" && g.passBadge()) {
			vector.DrawFilledCircle(screen, float32(r.x+r.w-12), float32(r.y+10), 5, themeRed, vecAA)
		}
	}
	drawInset(screen, L.view.x, L.view.y, L.view.w, L.view.h)
	if s.tab == "daily" || s.tab == "pass" {
		clip := clipTo(screen, L.view.x, L.view.y+2, L.view.w, L.view.h-4)
		if s.tab == "daily" {
			g.drawShopDaily(clip, L)
		} else {
			g.drawShopPass(clip, L)
		}
		scrollRegion(screen, &s.areaY, L.view.x, L.view.y, L.view.w, L.view.h, L.area.h)
	} else {
		g.drawShopPacks(screen, L)
	}

	// Pied de fenêtre : rappel « pas de paiement ».
	foot, clr := "Boutique en test : aucun paiement réel pour l'instant.", color.Color(themeMuted)
	if s.data != nil && s.data.IsAdmin {
		foot, clr = "Mode admin : acheter et offrir sont gratuits pour toi.", themeGold
	}
	f := bodyFace(12.5, true)
	drawText(screen, ellipsize(foot, f, L.area.w), f, L.win.x+L.win.w/2, L.win.y+L.win.h-32, clr, alignCenter)
	g.drawShopTip(screen, L)

	if s.gift != nil {
		g.drawShopGift(screen)
	}
	if s.notice != "" {
		g.drawShopNotice(screen)
	}
}

func (g *Game) drawShopDaily(screen *ebiten.Image, L shopLayout) {
	s := &g.shop
	a := L.area
	drawText(screen, "Récompenses de connexion", titleFace(20), a.x+16, a.y+12, themeGold, alignLeft)
	drawText(screen, "Du lundi au dimanche : viens 7 jours d'affilée pour le ticket légendaire !", bodyFace(12.5, false), a.x+a.w-16, a.y+18, themeMuted, alignRight)
	d := s.daily
	if d == nil {
		drawText(screen, "Ouverture du coffre…", bodyFace(15, false), a.x+a.w/2, a.y+a.h/2, themeMuted, alignCenter)
		return
	}
	taken := 0
	for _, day := range d.Days {
		if day.Claimed {
			taken++
		}
	}
	for i, day := range d.Days {
		if i >= len(L.cells) {
			break
		}
		tomorrow := !d.CanClaim && day.Day == taken+1 && d.DaysLeftInWeek > 1
		g.drawDailyCell(screen, L.cells[i], day, i == len(d.Days)-1, d.CanClaim, tomorrow)
	}
	label, kind := "Récupérer", btnPrimary
	if !d.CanClaim {
		left := d.NextInSeconds - int(time.Since(s.dailyAt).Seconds())
		label, kind = "Prochaine case dans "+humanDuration(left), btnDisabled
		if taken >= len(d.Days) || d.DaysLeftInWeek <= 1 {
			label = "Nouvelle semaine dans " + humanDuration(left)
		}
	}
	if s.busy {
		kind = btnDisabled
	}
	drawButton(screen, L.claim.x, L.claim.y, L.claim.w, L.claim.h, label, kind)

	// Règle de la semaine.
	vy := L.claim.y + L.claim.h + 14
	if taken < len(d.Days) {
		info, clr := fmt.Sprintf("Encore %d jour(s) avant la remise à zéro de lundi.", d.DaysLeftInWeek), color.Color(themeMuted)
		if !d.LastReachable {
			info, clr = "Un jour a été manqué cette semaine : le jour 7 n'est plus atteignable. Nouveau départ lundi !", themeOrange
		}
		drawText(screen, info, bodyFace(12.5, !d.LastReachable), a.x+a.w/2, vy, clr, alignCenter)
	} else {
		drawText(screen, "Semaine parfaite, bravo ! Le calendrier repart lundi.", bodyFace(12.5, true), a.x+a.w/2, vy, themeGreen, alignCenter)
	}
	g.drawMonthlyLog(screen, L)
	vy = L.month.y + L.month.h + 12

	// Bonus VIP.
	bonus := grantLinesText(d.VipBonus)
	if d.Vip {
		txt := "Bonus VIP chaque jour : " + bonus
		if d.VipUntil != nil {
			txt += " (VIP jusqu'au " + d.VipUntil.Local().Format("02/01") + ")"
		}
		drawIcon(screen, "crown", a.x+30, vy+9, 20, themeGold)
		for i, line := range wrapText(txt, bodyFace(13, true), a.w-80) {
			drawText(screen, line, bodyFace(13, true), a.x+48, vy+float64(i)*lineH(18), themeGold, alignLeft)
		}
	} else if bonus != "" {
		drawIcon(screen, "crown", a.x+30, vy+9, 20, themeMuted)
		for i, line := range wrapText("Les VIP reçoivent en plus chaque jour : "+bonus+".", bodyFace(12.5, false), a.w-80) {
			drawText(screen, line, bodyFace(12.5, false), a.x+48, vy+float64(i)*lineH(17), themeMuted, alignLeft)
		}
	}
}

func (g *Game) drawDailyCell(screen *ebiten.Image, r hudRect, day client.DailyRewardDay, big, canClaim, tomorrow bool) {
	ready := day.Today && canClaim
	fill := color.Color(color.NRGBA{60, 38, 20, 200})
	border := color.Color(themeGoldDim)
	if big {
		fill = color.NRGBA{90, 50, 110, 200}
		border = rarityColor("legendary")
	}
	if ready {
		a := 0.55 + 0.45*math.Sin(float64(time.Now().UnixMilli())/250)
		fillRoundRect(screen, r.x-4, r.y-4, r.w+8, r.h+8, 14, withAlpha(themeGold, 0.25*a+0.1))
		border = themeGold
	}
	fillRoundRect(screen, r.x, r.y, r.w, r.h, 10, fill)
	strokeRoundRect(screen, r.x, r.y, r.w, r.h, 10, 2, border)

	drawText(screen, fmt.Sprintf("Jour %d", day.Day), titleFace(17), r.x+r.w/2, r.y+8, themeText, alignCenter)
	// Les récompenses en tuiles (2 par rangée), puis leur nom en dessous.
	tiles, th := rewardTileRects(len(day.Grants), 2, r.x+8, r.y+38, r.w-16, 60, 6)
	for i, gl := range day.Grants {
		g.drawRewardTile(screen, gl, tiles[i].x, tiles[i].y, tiles[i].w)
		g.shop.tips = append(g.shop.tips, tipSpot{tiles[i], grantTip(gl)})
	}
	f := bodyFace(12, false)
	ty := r.y + 38 + th + 8
	for _, gl := range day.Grants {
		if ty > r.y+r.h-40 {
			break
		}
		drawText(screen, ellipsize(grantName(gl), f, r.w-10), f, r.x+r.w/2, ty, themeText, alignCenter)
		ty += lineH(16)
	}
	state, clr := "", color.Color(themeMuted)
	switch {
	case day.Claimed:
		state, clr = "Pris ✓", themeGreen
		fillRoundRect(screen, r.x, r.y, r.w, r.h, 10, color.NRGBA{0, 0, 0, 90})
	case ready:
		state, clr = "Aujourd'hui !", themeGold
	case tomorrow:
		state = "Demain"
	}
	if state != "" {
		drawText(screen, state, bodyFace(12.5, true), r.x+r.w/2, r.y+r.h-22, clr, alignCenter)
	}
}

var frMonths = []string{"janvier", "février", "mars", "avril", "mai", "juin", "juillet", "août", "septembre", "octobre", "novembre", "décembre"}

// monthLabel : « décembre » pour « 2026-12 ».
func monthLabel(ym string) string {
	var y, m int
	if _, err := fmt.Sscanf(ym, "%d-%d", &y, &m); err != nil || m < 1 || m > 12 {
		return "ce mois"
	}
	return frMonths[m-1]
}

// drawMonthlyLog : le carnet de bord du mois (jours de calendrier pris dans
// le mois et paliers à réclamer).
func (g *Game) drawMonthlyLog(screen *ebiten.Image, L shopLayout) {
	d := g.shop.daily
	if d == nil || len(d.Monthly) == 0 {
		return
	}
	r := L.month
	fillRoundRect(screen, r.x, r.y, r.w, r.h, 10, color.NRGBA{40, 26, 14, 210})
	strokeRoundRect(screen, r.x, r.y, r.w, r.h, 10, 1.5, themeGoldDim)
	drawIcon(screen, "scroll", r.x+22, r.y+16, 20, themeGold)
	drawText(screen, fmt.Sprintf("Carnet de bord de %s : %d jour(s) de connexion", monthLabel(d.Month), d.MonthDays), titleFace(15), r.x+38, r.y+7, themeGold, alignLeft)
	drawText(screen, fmt.Sprintf("Encore %d jour(s) dans le mois", d.DaysLeftInMonth), bodyFace(12, false), r.x+r.w-14, r.y+9, themeMuted, alignRight)
	last := d.Monthly[len(d.Monthly)-1].Days
	p := 0.0
	if last > 0 {
		p = math.Min(1, float64(d.MonthDays)/float64(last))
	}
	drawProgressBar(screen, r.x+12, r.y+31, r.w-24, 7, p, themeGold)
	for i, m := range d.Monthly {
		if i >= len(L.pills) {
			break
		}
		pr := L.pills[i]
		fill, border, clr := color.Color(color.NRGBA{60, 38, 20, 220}), color.Color(themeGoldDim), color.Color(themeMuted)
		label := fmt.Sprintf("%d j : ", m.Days)
		parts := make([]string, 0, len(m.Grants))
		for _, gl := range m.Grants {
			parts = append(parts, shortGrant(gl))
		}
		label += strings.Join(parts, " + ")
		switch {
		case m.Claimed:
			fill, clr, label = color.NRGBA{30, 70, 35, 220}, themeGreen, fmt.Sprintf("%d j : pris ✓", m.Days)
		case m.Ready:
			a := 0.55 + 0.45*math.Sin(float64(time.Now().UnixMilli())/250)
			fillRoundRect(screen, pr.x-3, pr.y-3, pr.w+6, pr.h+6, 10, withAlpha(themeGold, 0.25*a+0.1))
			border, clr = themeGold, themeGold
		}
		fillRoundRect(screen, pr.x, pr.y, pr.w, pr.h, 8, fill)
		strokeRoundRect(screen, pr.x, pr.y, pr.w, pr.h, 8, 1.5, border)
		f := bodyFace(11.5, m.Ready && !m.Claimed)
		drawText(screen, ellipsize(label, f, pr.w-10), f, pr.x+pr.w/2, pr.y+9, clr, alignCenter)
	}
}

func (g *Game) claimMonthlyReward(days int) {
	s := &g.shop
	if s.busy {
		return
	}
	s.busy = true
	go func() {
		defer func() { s.busy = false }()
		res, err := g.api.ClaimMonthlyReward(days)
		if err != nil {
			g.shopNotice("Carnet de bord", friendlyError(err))
			g.fetchDailyRewards()
			return
		}
		s.daily = &res.Daily
		s.dailyAt = time.Now()
		g.showToast("Reçu : " + grantLinesText(res.Granted))
		g.afterShopDelivery()
	}()
}

// grantIcon : icône et couleur d'une ligne de récompense.
func grantIcon(l client.GrantLine) (string, color.Color) {
	switch {
	case l.Category == "summon_ticket":
		return "ticket", rarityColor(l.Rarity)
	case l.Category == "tickets":
		return "ticket", themeGold
	case l.Category == "speedup":
		return "clock", themeText
	case l.Category == "resource":
		return "crate", themeGold
	case l.Category == "shield":
		return "shield", themeText
	}
	return "chest", themeGold
}

// grantIconKey : l'objet dont on montre l'icône peinte (les tickets de
// recrutement ne sont pas un objet du Sac mais ont leur icône).
func grantIconKey(l client.GrantLine) string {
	if l.Item == "" && l.Category == "tickets" {
		return "tickets"
	}
	return l.Item
}

// shortGrant : « 2 x Accél. 15 min » pour une case du calendrier.
func shortGrant(l client.GrantLine) string {
	label := l.Label
	label = strings.Replace(label, "Accélérateur", "Accél.", 1)
	label = strings.Replace(label, "construction", "constr.", 1)
	label = strings.Replace(label, "Coffre d'équipement", "Coffre équip.", 1)
	label = strings.Replace(label, " garanti", "", 1)
	label = strings.Replace(label, "Tickets de recrutement", "tickets", 1)
	label = strings.Replace(label, "Ticket de recrutement", "1 ticket", 1)
	if l.Qty == 1 {
		return label
	}
	return formatThousands(l.Qty) + " x " + label
}

func (g *Game) drawShopPacks(screen *ebiten.Image, L shopLayout) {
	s := &g.shop
	a := L.area
	// En-tête de l'onglet.
	head, clr := "", color.Color(themeMuted)
	now := time.Now()
	switch s.tab {
	case "vip":
		head = "Pas encore VIP. Un VIP a une couronne à côté de son nom et une case bonus chaque jour."
		if s.data != nil && s.data.VipUntil != nil && s.data.VipUntil.After(now) {
			head, clr = "Tu es VIP jusqu'au "+s.data.VipUntil.Local().Format("02/01/2006 à 15:04")+".", themeGold
		}
	case "pass":
		head = "Les paliers à gagner en jouant arrivent bientôt. Le passe premium donne déjà un gros lot de départ."
		if s.data != nil && s.data.PassPremiumUntil != nil && s.data.PassPremiumUntil.After(now) {
			head, clr = "Passe premium actif jusqu'au "+s.data.PassPremiumUntil.Local().Format("02/01/2006")+".", themeGold
		}
	default:
		head = "Tout arrive directement dans ton Sac."
	}
	f := bodyFace(13, clr == color.Color(themeGold))
	drawText(screen, ellipsize(head, f, a.w-32), f, a.x+16, a.y+14, clr, alignLeft)

	if s.data == nil {
		drawText(screen, "Ouverture de la boutique…", bodyFace(15, false), a.x+a.w/2, a.y+a.h/2, themeMuted, alignCenter)
		return
	}
	clip := clipTo(screen, L.list.x, L.list.y+2, L.list.w, L.list.h-4)
	for _, c := range L.cards {
		if c.r.y+c.r.h < L.list.y || c.r.y > L.list.y+L.list.h {
			continue
		}
		g.drawShopCard(clip, c)
	}
	scrollRegion(screen, &s.scrollY, L.list.x, L.list.y, L.list.w, L.list.h, L.contentH)
}

func (g *Game) drawShopCard(screen *ebiten.Image, c shopCard) {
	s := &g.shop
	r := c.r
	drawCard(screen, r.x, r.y, r.w, r.h, false)
	// Médaillon.
	iconClr := color.Color(themeGold)
	switch c.pack.Icon {
	case "ticket_legendary":
		iconClr = rarityColor("legendary")
	case "ticket_ultra":
		iconClr = rarityColor("ultra")
	}
	icon := strings.TrimSuffix(strings.TrimSuffix(c.pack.Icon, "_legendary"), "_ultra")
	if icon == "" {
		icon = "chest"
	}
	if len(c.pack.Grants) == 1 && c.pack.Icon != "crown" && grantIconKey(c.pack.Grants[0]) != "" && drawItemTile(screen, grantIconKey(c.pack.Grants[0]), c.pack.Grants[0].Rarity, r.x+14, r.y+16, 72) {
		// Un seul objet : son icône peinte en médaillon.
	} else {
		vector.DrawFilledCircle(screen, float32(r.x+50), float32(r.y+52), 34, color.NRGBA{20, 12, 6, 200}, vecAA)
		vector.StrokeCircle(screen, float32(r.x+50), float32(r.y+52), 34, 2, iconClr, vecAA)
		drawIcon(screen, icon, r.x+50, r.y+52, 38, iconClr)
	}

	tx := r.x + 98
	drawText(screen, c.pack.Name, bodyFace(16, true), tx, r.y+14, themeText, alignLeft)
	ty := r.y + 44
	for _, l := range c.descLines {
		drawText(screen, l, bodyFace(12.5, false), tx, ty, themeMuted, alignLeft)
		ty += lineH(17)
	}
	ty += 10
	tiles, _ := packTileRects(len(c.pack.Grants), tx, ty, r.w-106)
	for k, gl := range c.pack.Grants {
		g.drawRewardTile(screen, gl, tiles[k].x, tiles[k].y, tiles[k].w)
		s.tips = append(s.tips, tipSpot{tiles[k], grantTip(gl)})
	}
	ty += c.tilesH + 8
	for _, l := range c.grantLines {
		drawText(screen, l, bodyFace(12, false), tx, ty, themeGold, alignLeft)
		ty += lineH(16)
	}
	kind, gk := btnPrimary, btnSecondary
	if s.busy || s.data == nil {
		kind, gk = btnDisabled, btnDisabled
	}
	price := "1000 €"
	if s.data != nil && s.data.PriceLabel != "" {
		price = s.data.PriceLabel
	}
	drawButton(screen, c.buy.x, c.buy.y, c.buy.w, c.buy.h, price, kind)
	drawButton(screen, c.gift.x, c.gift.y, c.gift.w, c.gift.h, "   Offrir", gk)
	drawIcon(screen, "gift", c.gift.x+24, c.gift.y+15, 18, themeText)
}

// shopModalRect : la petite fenêtre « Offrir » / information.
func (g *Game) shopModalRect(h float64) hudRect {
	w := math.Min(500, float64(g.screenWidth)-40)
	return hudRect{float64(g.screenWidth)/2 - w/2, float64(g.screenHeight)/2 - h/2, w, h}
}

type shopGiftLayout struct {
	win, field, cancel, send hudRect
	friends                  []hudRect
	names                    []string
}

func (g *Game) shopGiftLayout() shopGiftLayout {
	var names []string
	if g.soc.ov != nil {
		for _, f := range g.soc.ov.Friends {
			names = append(names, f.Username)
			if len(names) == 8 {
				break
			}
		}
	}
	h := 250.0
	if len(names) > 0 {
		h += 30 + 36*math.Ceil(float64(len(names))/4)
	}
	L := shopGiftLayout{win: g.shopModalRect(h), names: names}
	x, y, w := L.win.x, L.win.y, L.win.w
	L.field = hudRect{x + 24, y + 104, w - 48, 40}
	cy := y + 160
	if len(names) > 0 {
		cy += 26
		cw := (w - 48 - 3*8) / 4
		for i := range names {
			L.friends = append(L.friends, hudRect{x + 24 + float64(i%4)*(cw+8), cy + float64(i/4)*36, cw, 30})
		}
		cy += 36 * math.Ceil(float64(len(names))/4)
	}
	L.cancel = hudRect{x + w/2 - 8 - 150, y + h - 64, 150, 42}
	L.send = hudRect{x + w/2 + 8, y + h - 64, 170, 42}
	return L
}

func (g *Game) drawShopGift(screen *ebiten.Image) {
	s := &g.shop
	L := g.shopGiftLayout()
	drawDimBackground(screen, 120)
	fillRoundRect(screen, L.win.x, L.win.y, L.win.w, L.win.h, 14, color.RGBA{30, 20, 12, 255}) // fond plein
	drawWindowFrame(screen, L.win.x, L.win.y, L.win.w, L.win.h, "Offrir")
	x, y, w := L.win.x, L.win.y, L.win.w
	drawText(screen, ellipsize("« "+s.gift.Name+" »", bodyFace(15, true), w-48), bodyFace(15, true), x+w/2, y+56, themeGold, alignCenter)
	drawText(screen, "À quel joueur veux-tu l'offrir ?", bodyFace(13, false), x+24, y+82, themeMuted, alignLeft)
	registerTextField(textField{id: "shop-gift", x: L.field.x, y: L.field.y, w: L.field.w, h: L.field.h, value: &s.giftTo, focused: s.giftFocus, label: "Pseudo du joueur"})
	drawInputField(screen, L.field.x, L.field.y, L.field.w, L.field.h, s.giftTo, "Pseudo du joueur", s.giftFocus)
	if len(L.names) > 0 {
		drawText(screen, "Tes amis :", bodyFace(12.5, true), x+24, L.friends[0].y-24, themeMuted, alignLeft)
		for i, n := range L.names {
			r := L.friends[i]
			k := btnSecondary
			if strings.EqualFold(n, s.giftTo) {
				k = btnPrimary
			}
			drawButton(screen, r.x, r.y, r.w, r.h, n, k)
		}
	}
	if s.giftErr != "" {
		drawText(screen, ellipsize(s.giftErr, bodyFace(12.5, true), w-48), bodyFace(12.5, true), x+w/2, L.cancel.y-26, themeOrange, alignCenter)
	}
	drawButton(screen, L.cancel.x, L.cancel.y, L.cancel.w, L.cancel.h, "Annuler", btnSecondary)
	label := "Offrir (" + s.data.PriceLabel + ")"
	if s.data.IsAdmin {
		label = "Offrir gratuitement"
	}
	k := btnPrimary
	if s.busy {
		k = btnDisabled
	}
	drawButton(screen, L.send.x, L.send.y, L.send.w, L.send.h, label, k)
}

func (g *Game) shopNoticeLayout() (win, ok hudRect, lines []string) {
	f := bodyFace(14, false)
	w := math.Min(500, float64(g.screenWidth)-40)
	for _, part := range strings.Split(g.shop.notice, "\n") {
		if part == "" {
			lines = append(lines, "")
			continue
		}
		lines = append(lines, wrapText(part, f, w-56)...)
	}
	h := 140 + float64(len(lines))*lineH(20)
	win = g.shopModalRect(h)
	ok = hudRect{win.x + win.w/2 - 80, win.y + h - 62, 160, 42}
	return
}

func (g *Game) drawShopNotice(screen *ebiten.Image) {
	win, ok, lines := g.shopNoticeLayout()
	drawDimBackground(screen, 120)
	fillRoundRect(screen, win.x, win.y, win.w, win.h, 14, color.RGBA{30, 20, 12, 255}) // fond plein
	drawWindowFrame(screen, win.x, win.y, win.w, win.h, ellipsize(g.shop.noticeTitle, titleFace(22), win.w-60))
	f := bodyFace(14, false)
	for i, l := range lines {
		drawText(screen, l, f, win.x+win.w/2, win.y+62+float64(i)*lineH(20), themeText, alignCenter)
	}
	drawButton(screen, ok.x, ok.y, ok.w, ok.h, "D'accord", btnPrimary)
}

// ---------------------------------------------------------------------------
// Clics

// UpdateShopUI : clics dans la Boutique. Renvoie true si l'entrée a été utilisée.
func (g *Game) UpdateShopUI() bool {
	s := &g.shop
	if !s.open {
		return false
	}
	click := isMouseJustPressed(ebiten.MouseButtonLeft)
	mx, my := cursorPositionF()

	// Fenêtre d'information par-dessus tout.
	if s.notice != "" {
		_, ok, _ := g.shopNoticeLayout()
		if isKeyJustPressed(ebiten.KeyEscape) || isKeyJustPressed(ebiten.KeyEnter) || (click && ok.has(mx, my)) {
			s.notice = ""
		}
		return true
	}

	// Fenêtre « Offrir ».
	if s.gift != nil {
		if s.giftFocus {
			typeInto(&s.giftTo, 20)
		}
		if isKeyJustPressed(ebiten.KeyEscape) {
			s.gift, s.giftFocus = nil, false
			return true
		}
		if isKeyJustPressed(ebiten.KeyEnter) {
			g.shopSendGift()
			return true
		}
		if !click {
			return true
		}
		L := g.shopGiftLayout()
		switch {
		case L.field.has(mx, my):
			s.giftFocus = true
			return true
		case L.cancel.has(mx, my) || !L.win.has(mx, my):
			s.gift, s.giftFocus = nil, false
			return true
		case L.send.has(mx, my):
			s.giftFocus = false
			g.shopSendGift()
			return true
		}
		for i, r := range L.friends {
			if r.has(mx, my) {
				s.giftTo, s.giftErr = L.names[i], ""
				s.giftFocus = false
				return true
			}
		}
		s.giftFocus = false
		return true
	}

	if isKeyJustPressed(ebiten.KeyEscape) {
		s.open = false
		return true
	}
	if !click {
		return true
	}
	L := g.shopLayout()
	if L.close.has(mx, my) || !L.win.has(mx, my) {
		s.open = false
		return true
	}
	for i, t := range g.shopTabs() {
		if L.tabs[i].has(mx, my) {
			if s.tab != t.ID {
				s.tab, s.scrollY, s.areaY, s.tip = t.ID, 0, 0, nil
			}
			return true
		}
	}
	if s.busy {
		return true
	}
	if (s.tab == "daily" || s.tab == "pass") && !L.view.has(mx, my) {
		return true
	}
	// Toucher une récompense montre son nom (et le clic continue).
	s.tip = nil
	for i := range s.tips {
		if s.tips[i].r.has(mx, my) {
			t := s.tips[i]
			s.tip = &t
			break
		}
	}
	if s.tab == "daily" {
		if s.daily != nil && s.daily.CanClaim && L.claim.has(mx, my) {
			g.claimDailyReward()
		}
		if s.daily != nil {
			for i, m := range s.daily.Monthly {
				if i < len(L.pills) && L.pills[i].has(mx, my) && m.Ready && !m.Claimed {
					g.claimMonthlyReward(m.Days)
				}
			}
		}
		return true
	}
	if s.tab == "pass" && g.passClick(L, mx, my) {
		return true
	}
	if !L.list.has(mx, my) || s.data == nil {
		return true
	}
	for _, c := range L.cards {
		switch {
		case c.buy.has(mx, my):
			g.shopBuy(c.pack)
			return true
		case c.gift.has(mx, my):
			p := c.pack
			s.gift, s.giftTo, s.giftErr, s.giftFocus = &p, "", "", true
			if g.soc.ov == nil {
				g.refreshSocial() // pour proposer ses amis
			}
			return true
		}
	}
	return true
}

// drawShopTip : la bulle de la récompense survolée (PC) ou touchée (mobile),
// seulement si sa tuile est visible.
func (g *Game) drawShopTip(screen *ebiten.Image, L shopLayout) {
	s := &g.shop
	if s.gift != nil || s.notice != "" {
		return
	}
	vis := L.view
	if s.tab != "daily" && s.tab != "pass" {
		vis = L.list
	}
	show := func(t tipSpot) bool {
		if t.r.y+t.r.h/2 < vis.y || t.r.y+t.r.h/2 > vis.y+vis.h {
			return false
		}
		g.drawTipBubble(screen, t.text, t.r)
		return true
	}
	if !pointer.usingTouch {
		for _, t := range s.tips {
			if isHovered(t.r.x, t.r.y, t.r.w, t.r.h) && show(t) {
				return
			}
		}
	}
	if s.tip != nil {
		for _, t := range s.tips { // la tuile a pu bouger (défilement)
			if t.text == s.tip.text && math.Abs(t.r.x-s.tip.r.x) < 1 {
				show(t)
				return
			}
		}
	}
}
