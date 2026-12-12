package game

import (
	"encoding/json"
	"fmt"
	"image/color"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/TheXmyst/Sea-Dogs/client/internal/client"
	"github.com/TheXmyst/Sea-Dogs/client/internal/domain"
	"github.com/google/uuid"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

// =============================================================================
//  MESSAGERIE  (mail_ui.go)
// =============================================================================
//
// Le bouton « Messages » de la barre du bas ouvre cette fenêtre. Quatre
// onglets : Tous, Combats (rapports d'attaque et de défense), Privés (entre
// joueurs) et Annonces (le jeu et les admins). Trois vues :
//   - la liste des messages de l'onglet ;
//   - un message ouvert (avec « Voir le rapport détaillé » pour un combat,
//     qui ouvre la fenêtre « Résultat du combat ») ;
//   - l'écriture d'un message privé.
//
// Les non lus sont demandés au serveur toutes les 30 s pour la pastille.
// =============================================================================

const mailPollEvery = 30 * time.Second

const (
	mailMaxBody    = 500
	mailMaxSubject = 60
)

type mailView int

const (
	mailViewList mailView = iota
	mailViewDetail
	mailViewCompose
)

// Champs de saisie de l'écriture.
const (
	mailFieldNone = iota
	mailFieldTo
	mailFieldSubject
	mailFieldBody
)

type mailTab struct{ cat, label string }

var mailTabs = []mailTab{
	{"", "Tous"}, {"combat", "Combats"}, {"prive", "Privés"}, {"annonce", "Annonces"},
}

type mailUI struct {
	playerID uuid.UUID
	unread   client.MailUnread
	polled   bool // premier sondage fait (pas de « nouveau message » au lancement)
	polling  bool
	lastPoll time.Time

	open    bool
	tab     string
	view    mailView
	list    []client.MailMessage
	listFor string // onglet de la liste affichée
	loaded  bool
	loading bool
	scrollY float64

	detail       *client.MailMessage
	report       json.RawMessage
	parsed       *domain.FleetCombatReport // report décodé (nil si illisible)
	detailScroll float64
	// covered : la fenêtre « Résultat du combat » est ouverte par-dessus.
	covered bool

	to, subject, body string
	focus             int

	busy bool
	err  string
	info string
}

// mailTyping : un champ de la messagerie reçoit le clavier.
func (g *Game) mailTyping() bool {
	return (g.mail.open && g.mail.view == mailViewCompose && g.mail.focus != mailFieldNone) || g.mailAdmin.focus != mailFieldNone
}

// ---------------------------------------------------------------------------
// Données

// updateMail : sondage des non lus (pastille du bouton Messages).
func (g *Game) updateMail() {
	if g.player == nil || g.state == StateLogin {
		return
	}
	m := &g.mail
	if m.playerID != g.player.ID {
		*m = mailUI{playerID: g.player.ID}
	}
	if m.polling || time.Since(m.lastPoll) < mailPollEvery {
		return
	}
	m.polling = true
	m.lastPoll = time.Now()
	go func() {
		defer func() { m.polling = false }()
		u, err := g.api.GetMailUnread()
		if err != nil {
			return // vieux serveur ou réseau : on réessaiera
		}
		if m.polled && u.Total > m.unread.Total {
			g.showToast("Nouveau message dans ta messagerie")
			if m.open && m.view == mailViewList {
				g.fetchMailList()
			}
		}
		m.unread = *u
		m.polled = true
	}()
}

func (g *Game) fetchMailList() {
	m := &g.mail
	tab := m.tab
	m.loading = true
	go func() {
		defer func() { m.loading = false }()
		res, err := g.api.GetMail(tab)
		if err != nil {
			m.err = friendlyError(err)
			return
		}
		if tab != m.tab {
			return // l'onglet a changé entre-temps
		}
		m.list = res.Messages
		m.listFor = tab
		m.loaded = true
		m.unread = res.Unread
	}()
}

// openMailUI ouvre la messagerie sur un onglet ("" = Tous).
func (g *Game) openMailUI(tab string) {
	g.closeMainPanels()
	m := &g.mail
	m.open = true
	m.err, m.info = "", ""
	m.focus = mailFieldNone
	g.setMailTab(tab)
}

func (g *Game) setMailTab(tab string) {
	m := &g.mail
	m.tab = tab
	m.view = mailViewList
	m.scrollY = 0
	if m.listFor != tab {
		m.loaded = false
		m.list = nil
	}
	g.fetchMailList()
}

func (g *Game) openMailMessage(msg client.MailMessage) {
	m := &g.mail
	cp := msg
	m.detail = &cp
	m.report = nil
	m.parsed = nil
	m.detailScroll = 0
	m.view = mailViewDetail
	m.err, m.info = "", ""
	if !msg.Read {
		g.markMailReadLocally(msg.ID, msg.Category)
	}
	id := msg.ID
	go func() {
		d, err := g.api.GetMailMessage(id)
		if err != nil {
			m.err = friendlyError(err)
			return
		}
		if m.detail != nil && m.detail.ID == id && len(d.Report) > 0 {
			var rep domain.FleetCombatReport
			if json.Unmarshal(d.Report, &rep) == nil && rep.Result != nil {
				m.parsed = &rep
			}
			m.report = d.Report
		}
	}()
}

// markMailReadLocally : met la liste et la pastille à jour sans attendre.
func (g *Game) markMailReadLocally(id, cat string) {
	m := &g.mail
	for i := range m.list {
		if m.list[i].ID == id {
			m.list[i].Read = true
		}
	}
	switch cat {
	case "combat":
		m.unread.Combat = max(0, m.unread.Combat-1)
	case "prive":
		m.unread.Prive = max(0, m.unread.Prive-1)
	case "annonce":
		m.unread.Annonce = max(0, m.unread.Annonce-1)
	}
	m.unread.Total = max(0, m.unread.Total-1)
}

func (g *Game) mailMarkAllRead() {
	m := &g.mail
	if m.busy {
		return
	}
	m.busy = true
	tab := m.tab
	go func() {
		defer func() { m.busy = false }()
		u, err := g.api.MarkMailRead(tab)
		if err != nil {
			m.err = friendlyError(err)
			return
		}
		m.unread = *u
		for i := range m.list {
			if tab == "" || m.list[i].Category == tab {
				m.list[i].Read = true
			}
		}
	}()
}

func (g *Game) mailDelete(id string) {
	m := &g.mail
	if m.busy {
		return
	}
	m.busy = true
	go func() {
		defer func() { m.busy = false }()
		u, err := g.api.DeleteMail([]string{id})
		if err != nil {
			m.err = friendlyError(err)
			return
		}
		m.unread = *u
		kept := m.list[:0:0]
		for _, x := range m.list {
			if x.ID != id {
				kept = append(kept, x)
			}
		}
		m.list = kept
		m.view = mailViewList
		m.detail = nil
		m.info = "Message supprimé."
	}()
}

func (g *Game) mailCompose(to, subject string) {
	m := &g.mail
	m.view = mailViewCompose
	m.to, m.subject, m.body = to, subject, ""
	m.err, m.info = "", ""
	m.focus = mailFieldTo
	if to != "" {
		m.focus = mailFieldBody
	}
}

func (g *Game) mailSend() {
	m := &g.mail
	if m.busy {
		return
	}
	to, subject, body := strings.TrimSpace(m.to), strings.TrimSpace(m.subject), strings.TrimSpace(m.body)
	switch {
	case to == "":
		m.err = "Indique le pseudo du destinataire."
		m.focus = mailFieldTo
		return
	case body == "":
		m.err = "Écris ton message."
		m.focus = mailFieldBody
		return
	}
	m.busy = true
	m.err = ""
	m.focus = mailFieldNone
	go func() {
		defer func() { m.busy = false }()
		who, err := g.api.SendMail(to, subject, body)
		if err != nil {
			m.err = friendlyError(err)
			return
		}
		g.showToast("Message envoyé à " + who)
		m.to, m.subject, m.body = "", "", ""
		m.listFor = "-"
		g.setMailTab("prive")
	}()
}

// showMailReport ouvre la fenêtre « Résultat du combat » avec le rapport du message.
func (g *Game) showMailReport() {
	m := &g.mail
	if m.detail == nil || len(m.report) == 0 {
		return
	}
	rep := m.parsed
	if rep == nil {
		m.err = "Ce rapport ne peut pas être affiché."
		return
	}
	res := *rep.Result
	if rep.Side == "defense" {
		res.ReasonMessage = m.detail.Body
	} else {
		res.ReasonMessage = combatReportText(rep)
	}
	g.ui.PveCombatResult = &res
	g.ui.PveBossReport = rep.Boss
	g.ui.PveResultReport = rep
	g.ui.PveResultDetail = false
	g.ui.PveResultScroll = 0
	g.ui.ShowPveResultUI = true
	m.covered = true
}

// ---------------------------------------------------------------------------
// Saisie clavier (PC). Sur téléphone, le clavier du navigateur remplit les
// champs directement (registerTextField).

// typeInto ajoute les caractères tapés à *s (max caractères) ; Retour arrière
// efface (et répète s'il est maintenu).
func typeInto(s *string, maxRunes int) {
	for _, r := range ebiten.AppendInputChars(nil) {
		if utf8.RuneCountInString(*s) < maxRunes {
			*s += string(r)
		}
	}
	d := inpututil.KeyPressDuration(ebiten.KeyBackspace)
	if isKeyJustPressed(ebiten.KeyBackspace) || (d > 30 && d%3 == 0) {
		if len(*s) > 0 {
			_, size := utf8.DecodeLastRuneInString(*s)
			*s = (*s)[:len(*s)-size]
		}
	}
}

func (g *Game) mailField(id int) (*string, int) {
	m := &g.mail
	switch id {
	case mailFieldTo:
		return &m.to, 20
	case mailFieldSubject:
		return &m.subject, mailMaxSubject
	case mailFieldBody:
		return &m.body, mailMaxBody
	}
	return nil, 0
}

func (g *Game) updateMailTyping() {
	m := &g.mail
	if m.view != mailViewCompose || m.focus == mailFieldNone {
		return
	}
	if s, n := g.mailField(m.focus); s != nil {
		typeInto(s, n)
	}
	if isKeyJustPressed(ebiten.KeyTab) {
		m.focus = m.focus%3 + 1
	}
	if isKeyJustPressed(ebiten.KeyEnter) {
		if m.focus == mailFieldBody {
			g.mailSend()
		} else {
			m.focus++
		}
	}
}

// ---------------------------------------------------------------------------
// Géométrie (partagée par l'affichage et les clics)

type mailRow struct {
	msg client.MailMessage
	r   hudRect
}

type mailLayout struct {
	win, close     hudRect
	tabs           []hudRect
	write, readAll hudRect
	area           hudRect // zone creusée sous les onglets
	rows           []mailRow
	contentH       float64

	back, del, report, reply hudRect
	text                     hudRect // texte défilant du message ouvert

	fTo, fSubject, fBody, send, cancel hudRect
}

const mailRowH, mailRowGap = 64.0, 6.0

func (g *Game) mailLayout() mailLayout {
	m := &g.mail
	w := minF(800, float64(g.screenWidth)-32)
	h := minF(610, float64(g.screenHeight)-32)
	L := mailLayout{win: hudRect{float64(g.screenWidth)/2 - w/2, float64(g.screenHeight)/2 - h/2, w, h}}
	x, y := L.win.x, L.win.y
	L.close = hudRect{x + w - 46, y + 11, 32, 32}

	// Onglets + boutons « Écrire » et « Tout lu ».
	ty, th := y+64, 36.0
	L.write = hudRect{x + w - 20 - 112, ty, 112, th}
	L.readAll = hudRect{L.write.x - 8 - 104, ty, 104, th}
	tabW := (L.readAll.x - 12 - (x + 20) - 3*6) / 4
	for i := range mailTabs {
		L.tabs = append(L.tabs, hudRect{x + 20 + float64(i)*(tabW+6), ty, tabW, th})
	}
	L.area = hudRect{x + 20, ty + th + 12, w - 40, y + h - 40 - (ty + th + 12)}
	a := L.area

	switch m.view {
	case mailViewList:
		cy := a.y + 8 - m.scrollY
		for _, msg := range m.list {
			L.rows = append(L.rows, mailRow{msg: msg, r: hudRect{a.x + 8, cy, a.w - 16, mailRowH}})
			cy += mailRowH + mailRowGap
		}
		L.contentH = cy + m.scrollY - a.y + 2
	case mailViewDetail:
		L.back = hudRect{a.x + 12, a.y + 12, 110, 32}
		L.del = hudRect{a.x + a.w - 12 - 120, a.y + 12, 120, 32}
		by := a.y + a.h - 12 - 38
		L.report = hudRect{a.x + 12, by, 260, 38}
		L.reply = hudRect{a.x + a.w - 12 - 160, by, 160, 38}
		L.text = hudRect{a.x + 12, a.y + 56, a.w - 24, by - 10 - (a.y + 56)}
	case mailViewCompose:
		fx, fw := a.x+130, a.w-130-16
		L.fTo = hudRect{fx, a.y + 16, minF(320, fw), 38}
		L.fSubject = hudRect{fx, a.y + 64, fw, 38}
		by := a.y + a.h - 12 - 38
		L.fBody = hudRect{fx, a.y + 112, fw, by - 14 - (a.y + 112)}
		L.send = hudRect{a.x + a.w - 16 - 150, by, 150, 38}
		L.cancel = hudRect{L.send.x - 10 - 120, by, 120, 38}
	}
	return L
}

func minF(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

// ---------------------------------------------------------------------------
// Clics

// UpdateMailUI : clics dans la messagerie. Renvoie true si l'entrée a été utilisée.
func (g *Game) UpdateMailUI() bool {
	m := &g.mail
	if !m.open {
		return false
	}
	if m.covered {
		// Le rapport détaillé est par-dessus : il prend les clics. On attend
		// une image de plus après sa fermeture (le clic qui l'a fermé ne doit
		// pas fermer la messagerie).
		if !g.ui.ShowPveResultUI {
			m.covered = false
		}
		return true
	}
	g.updateMailTyping()
	if isKeyJustPressed(ebiten.KeyEscape) {
		switch {
		case m.view != mailViewList:
			m.view = mailViewList
			m.focus = mailFieldNone
		default:
			m.open = false
		}
		return true
	}
	if !isMouseJustPressed(ebiten.MouseButtonLeft) {
		return true
	}
	L := g.mailLayout()
	mx, my := cursorPositionF()
	if L.close.has(mx, my) || !L.win.has(mx, my) {
		m.open = false
		m.focus = mailFieldNone
		return true
	}
	for i, r := range L.tabs {
		if r.has(mx, my) {
			m.focus = mailFieldNone
			g.setMailTab(mailTabs[i].cat)
			return true
		}
	}
	if L.write.has(mx, my) {
		g.mailCompose("", "")
		return true
	}
	if L.readAll.has(mx, my) && m.view == mailViewList {
		g.mailMarkAllRead()
		return true
	}

	switch m.view {
	case mailViewList:
		if !L.area.has(mx, my) {
			return true
		}
		for _, row := range L.rows {
			if row.r.has(mx, my) {
				g.openMailMessage(row.msg)
				return true
			}
		}
	case mailViewDetail:
		d := m.detail
		switch {
		case d == nil:
		case L.back.has(mx, my):
			m.view = mailViewList
		case L.del.has(mx, my):
			g.mailDelete(d.ID)
		case m.parsed != nil && L.report.has(mx, my):
			g.showMailReport()
		case d.Kind == "received" && L.reply.has(mx, my):
			subj := d.Subject
			if !strings.HasPrefix(strings.ToLower(subj), "re") {
				subj = "Re : " + subj
			}
			if utf8.RuneCountInString(subj) > mailMaxSubject {
				subj = string([]rune(subj)[:mailMaxSubject])
			}
			g.mailCompose(d.FromName, subj)
		}
	case mailViewCompose:
		switch {
		case L.fTo.has(mx, my):
			m.focus = mailFieldTo
		case L.fSubject.has(mx, my):
			m.focus = mailFieldSubject
		case L.fBody.has(mx, my):
			m.focus = mailFieldBody
		case L.send.has(mx, my):
			g.mailSend()
		case L.cancel.has(mx, my):
			m.view = mailViewList
			m.focus = mailFieldNone
		default:
			m.focus = mailFieldNone
		}
	}
	return true
}

// ---------------------------------------------------------------------------
// Affichage

func (m *mailUI) tabUnread(cat string) int {
	switch cat {
	case "combat":
		return m.unread.Combat
	case "prive":
		return m.unread.Prive
	case "annonce":
		return m.unread.Annonce
	}
	return m.unread.Total
}

func (g *Game) drawMailUI(screen *ebiten.Image) {
	m := &g.mail
	if !m.open {
		return
	}
	L := g.mailLayout()
	drawDimBackground(screen, 150)
	drawWindowFrame(screen, L.win.x, L.win.y, L.win.w, L.win.h, "Messages")
	drawCloseButton(screen, L.close.x+16, L.close.y+16, 16)

	for i, t := range mailTabs {
		r := L.tabs[i]
		drawTab(screen, r.x, r.y, r.w, r.h, t.label, m.tab == t.cat && m.view != mailViewCompose)
		drawBadge(screen, r.x+r.w-4, r.y+2, m.tabUnread(t.cat))
	}
	readKind := btnSecondary
	if m.view != mailViewList || m.busy || m.tabUnread(m.tab) == 0 {
		readKind = btnDisabled
	}
	drawButton(screen, L.readAll.x, L.readAll.y, L.readAll.w, L.readAll.h, "Tout lu", readKind)
	drawButton(screen, L.write.x, L.write.y, L.write.w, L.write.h, "Écrire", btnPrimary)
	drawInset(screen, L.area.x, L.area.y, L.area.w, L.area.h)

	switch m.view {
	case mailViewList:
		g.drawMailList(screen, L)
	case mailViewDetail:
		g.drawMailDetail(screen, L)
	case mailViewCompose:
		g.drawMailCompose(screen, L)
	}

	// Pied : erreur, info ou aide.
	foot, clr, bold := "", color.Color(themeMuted), false
	switch {
	case m.err != "":
		foot, clr, bold = m.err, themeOrange, true
	case m.busy:
		foot = "Envoi au serveur…"
	case m.info != "":
		foot = m.info
	case m.view == mailViewList:
		foot = "Les messages sont gardés 30 jours."
	}
	f := bodyFace(13, bold)
	drawText(screen, ellipsize(foot, f, L.area.w), f, L.win.x+L.win.w/2, L.win.y+L.win.h-30, clr, alignCenter)
}

func (g *Game) drawMailList(screen *ebiten.Image, L mailLayout) {
	m := &g.mail
	a := L.area
	switch {
	case !m.loaded && (m.loading || m.err == ""):
		drawText(screen, "Ouverture de la messagerie…", bodyFace(15, false), a.x+a.w/2, a.y+40, themeMuted, alignCenter)
		return
	case len(m.list) == 0:
		empty := map[string]string{
			"":        "Aucun message pour l'instant.",
			"combat":  "Aucun combat. Tes rapports d'attaque et de défense arriveront ici.",
			"prive":   "Aucun message privé. Touche « Écrire » pour écrire à un joueur.",
			"annonce": "Aucune annonce pour l'instant.",
		}[m.tab]
		for i, line := range wrapText(empty, bodyFace(15, false), a.w-60) {
			drawText(screen, line, bodyFace(15, false), a.x+a.w/2, a.y+40+float64(i)*22, themeMuted, alignCenter)
		}
		return
	}
	view := clipTo(screen, a.x, a.y+2, a.w, a.h-4)
	for _, row := range L.rows {
		if row.r.y+row.r.h < a.y || row.r.y > a.y+a.h {
			continue
		}
		g.drawMailRow(view, row)
	}
	scrollRegion(screen, &m.scrollY, a.x, a.y, a.w, a.h, L.contentH)
}

// mailIcon : icône et couleur d'un message dans la liste.
func mailIcon(msg client.MailMessage) (string, color.Color) {
	switch msg.Category {
	case "combat":
		switch {
		case msg.Kind == "pvp_defense":
			return "shield", themeOrange
		case strings.HasPrefix(msg.Subject, "Défaite"):
			return "anchor", color.RGBA{232, 96, 80, 255}
		}
		return "anchor", themeGreen
	case "prive":
		if msg.Kind == "sent" {
			return "send", themeMuted
		}
		return "letter", themeGold
	}
	return "scroll", themeGold
}

// mailWho : « De X » / « À X » / « Admin X ».
func mailWho(msg client.MailMessage) string {
	switch {
	case msg.Kind == "sent":
		return "À " + msg.FromName
	case msg.Kind == "admin":
		return "Admin · " + msg.FromName
	case msg.Kind == "pvp_defense":
		return "Attaque de " + msg.FromName
	case msg.Category == "combat" && msg.FromName != "":
		return "Contre " + msg.FromName
	case msg.FromName != "":
		return "De " + msg.FromName
	}
	return ""
}

func (g *Game) drawMailRow(screen *ebiten.Image, row mailRow) {
	msg, r := row.msg, row.r
	drawCard(screen, r.x, r.y, r.w, r.h, !msg.Read)
	icon, clr := mailIcon(msg)
	drawIcon(screen, icon, r.x+30, r.y+r.h/2, 28, clr)
	if !msg.Read {
		fillRoundRect(screen, r.x+6, r.y+r.h/2-4, 8, 8, 4, themeGold)
	}
	tx := r.x + 56
	when := mailWhen(msg.CreatedAt)
	fWhen := bodyFace(12, false)
	ww := textWidth(when, fWhen)
	drawText(screen, when, fWhen, r.x+r.w-12, r.y+10, themeMuted, alignRight)

	fSub := bodyFace(15, !msg.Read)
	subClr := color.Color(themeText)
	if !msg.Read {
		subClr = themeGold
	}
	drawText(screen, ellipsize(msg.Subject, fSub, r.w-56-ww-24), fSub, tx, r.y+9, subClr, alignLeft)

	fBody := bodyFace(13, false)
	line := msg.Body
	if who := mailWho(msg); who != "" && msg.Category != "combat" {
		line = who + " : " + line
	}
	line = strings.ReplaceAll(line, "\n", " ")
	drawText(screen, ellipsize(line, fBody, r.w-56-16), fBody, tx, r.y+36, themeMuted, alignLeft)
}

// mailWhen : « à l'instant », « il y a 5 min », « hier 18h20 », « 28/11 ».
func mailWhen(t time.Time) string {
	d := time.Since(t)
	lt := t.Local()
	now := time.Now()
	switch {
	case d < time.Minute:
		return "à l'instant"
	case d < time.Hour:
		return fmt.Sprintf("il y a %d min", int(d.Minutes()))
	case lt.YearDay() == now.YearDay() && lt.Year() == now.Year():
		return lt.Format("15h04")
	case d < 48*time.Hour && lt.YearDay() == now.AddDate(0, 0, -1).YearDay():
		return "hier " + lt.Format("15h04")
	}
	return lt.Format("02/01")
}

func (g *Game) drawMailDetail(screen *ebiten.Image, L mailLayout) {
	m := &g.mail
	d := m.detail
	if d == nil {
		return
	}
	drawButton(screen, L.back.x, L.back.y, L.back.w, L.back.h, "Retour", btnSecondary)
	delKind := btnDanger
	if m.busy {
		delKind = btnDisabled
	}
	drawButton(screen, L.del.x, L.del.y, L.del.w, L.del.h, "Supprimer", delKind)

	t := L.text
	fTitle := titleFace(22)
	fMeta := bodyFace(13, false)
	fBody := bodyFace(15, false)
	titleLines := wrapText(d.Subject, fTitle, t.w-20)
	meta := d.CreatedAt.Local().Format("02/01/2006 à 15h04")
	if who := mailWho(*d); who != "" {
		meta = who + " · " + meta
	}
	var bodyLines []string
	for _, para := range strings.Split(d.Body, "\n") {
		bodyLines = append(bodyLines, wrapText(para, fBody, t.w-20)...)
	}
	// Combat : le résumé chiffré (le détail des manches est dans le rapport).
	if r := m.parsed; r != nil {
		mine, theirs := "Tes navires coulés", "Navires ennemis coulés"
		bodyLines = append(bodyLines, "",
			fmt.Sprintf("Manches jouées : %d", len(r.Result.Rounds)),
			fmt.Sprintf("%s : %d", mine, len(r.Result.ShipsDestroyedA)),
			fmt.Sprintf("%s : %d", theirs, len(r.Result.ShipsDestroyedB)))
		if r.MilitiaLost > 0 {
			bodyLines = append(bodyLines, fmt.Sprintf("Matelots perdus : %d", r.MilitiaLost))
		}
	}
	contentH := float64(len(titleLines))*30 + 30 + float64(len(bodyLines))*lineH(22) + 16

	view := clipTo(screen, t.x, t.y, t.w, t.h)
	y := t.y + 4 - m.detailScroll
	for _, l := range titleLines {
		drawText(view, l, fTitle, t.x+4, y, themeGold, alignLeft)
		y += 30
	}
	drawText(view, meta, fMeta, t.x+4, y+2, themeMuted, alignLeft)
	y += 30
	for _, l := range bodyLines {
		drawText(view, l, fBody, t.x+4, y, themeText, alignLeft)
		y += lineH(22)
	}
	scrollRegion(screen, &m.detailScroll, t.x, t.y, t.w, t.h, contentH)

	if d.Category == "combat" {
		kind := btnPrimary
		label := "Voir le rapport détaillé"
		switch {
		case m.parsed != nil:
		case len(m.report) > 0:
			kind, label = btnDisabled, "Rapport indisponible"
		default:
			kind, label = btnDisabled, "Chargement du rapport…"
		}
		drawButton(screen, L.report.x, L.report.y, L.report.w, L.report.h, label, kind)
	}
	if d.Kind == "received" {
		drawButton(screen, L.reply.x, L.reply.y, L.reply.w, L.reply.h, "Répondre", btnPrimary)
	}
}

func (g *Game) drawMailCompose(screen *ebiten.Image, L mailLayout) {
	m := &g.mail
	a := L.area
	fLabel := bodyFace(14, true)
	label := func(s string, r hudRect) {
		drawText(screen, s, fLabel, a.x+16, r.y+10, themeGold, alignLeft)
	}

	label("À", L.fTo)
	registerTextField(textField{id: "mail-to", x: L.fTo.x, y: L.fTo.y, w: L.fTo.w, h: L.fTo.h,
		value: &m.to, focused: m.focus == mailFieldTo, label: "Pseudo du joueur", next: "mail-subject"})
	drawInputField(screen, L.fTo.x, L.fTo.y, L.fTo.w, L.fTo.h, m.to, "Pseudo du joueur", m.focus == mailFieldTo)

	label("Objet", L.fSubject)
	registerTextField(textField{id: "mail-subject", x: L.fSubject.x, y: L.fSubject.y, w: L.fSubject.w, h: L.fSubject.h,
		value: &m.subject, focused: m.focus == mailFieldSubject, label: "Objet (facultatif)", next: "mail-body"})
	drawInputField(screen, L.fSubject.x, L.fSubject.y, L.fSubject.w, L.fSubject.h, m.subject, "Facultatif", m.focus == mailFieldSubject)

	label("Message", L.fBody)
	b := L.fBody
	registerTextField(textField{id: "mail-body", x: b.x, y: b.y, w: b.w, h: b.h,
		value: &m.body, focused: m.focus == mailFieldBody, label: "Message"})
	g.drawTextArea(screen, b, m.body, "Écris ton message…", m.focus == mailFieldBody)
	n := utf8.RuneCountInString(m.body)
	cntClr := color.Color(themeMuted)
	if n >= mailMaxBody {
		cntClr = themeOrange
	}
	drawText(screen, fmt.Sprintf("%d / %d", n, mailMaxBody), bodyFace(12, false), a.x+16, b.y+b.h-18, cntClr, alignLeft)

	sendKind := btnPrimary
	if m.busy {
		sendKind = btnDisabled
	}
	drawButton(screen, L.cancel.x, L.cancel.y, L.cancel.w, L.cancel.h, "Annuler", btnSecondary)
	drawButton(screen, L.send.x, L.send.y, L.send.w, L.send.h, "Envoyer", sendKind)
}

// drawTextArea : champ de saisie sur plusieurs lignes (le texte revient à la
// ligne ; si tout ne tient pas, on montre la fin, là où l'on écrit).
func (g *Game) drawTextArea(screen *ebiten.Image, r hudRect, value, placeholder string, focused bool) {
	fillRoundRect(screen, r.x, r.y, r.w, r.h, 8, color.NRGBA{0, 0, 0, 120})
	border := color.Color(color.NRGBA{224, 176, 74, 70})
	if focused {
		border = themeGold
	}
	strokeRoundRect(screen, r.x, r.y, r.w, r.h, 8, 1.5, border)
	f := bodyFace(14, false)
	if value == "" && !focused {
		drawText(screen, placeholder, f, r.x+12, r.y+10, themeMuted, alignLeft)
		return
	}
	var lines []string
	for _, para := range strings.Split(value, "\n") {
		w := wrapText(para, f, r.w-24)
		if len(w) == 0 {
			w = []string{""}
		}
		lines = append(lines, w...)
	}
	lh := lineH(20)
	maxLines := int((r.h - 16) / lh)
	if maxLines < 1 {
		maxLines = 1
	}
	if len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	for i, l := range lines {
		drawText(screen, l, f, r.x+12, r.y+8+float64(i)*lh, themeText, alignLeft)
	}
	if focused && (time.Now().UnixMilli()/500)%2 == 0 {
		last := lines[len(lines)-1]
		cx := r.x + 13 + textWidth(last, f)
		cy := r.y + 8 + float64(len(lines)-1)*lh
		fillRoundRect(screen, cx, cy+1, 1.5, 17, 0, themeGold)
	}
}
