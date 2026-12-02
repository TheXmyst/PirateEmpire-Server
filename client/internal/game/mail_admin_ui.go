package game

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/hajimehoshi/ebiten/v2"
)

// =============================================================================
//  MENU DEV : ANNONCE AUX JOUEURS  (mail_admin_ui.go)
// =============================================================================
//
// Écrit un message dans l'onglet « Annonces » de la messagerie, pour un joueur
// (pseudo) ou pour tout le monde (pseudo vide). Réservé aux admins : le
// serveur vérifie (POST /admin/mail/announce).
// =============================================================================

type mailAdminUI struct {
	open              bool
	to, subject, body string
	focus             int // mailFieldTo / Subject / Body
	busy              bool
	result, err       string
	confirmAll        bool // 2e clic demandé pour une annonce à tout le monde
}

const mailAdminMaxBody = 2000

func (g *Game) mailAdminField(id int) (*string, int) {
	a := &g.mailAdmin
	switch id {
	case mailFieldTo:
		return &a.to, 20
	case mailFieldSubject:
		return &a.subject, mailMaxSubject
	case mailFieldBody:
		return &a.body, mailAdminMaxBody
	}
	return nil, 0
}

// updateMailAdminInput : saisie clavier (PC) dans la vue « Annonce ».
func (g *Game) updateMailAdminInput() {
	a := &g.mailAdmin
	if !g.showDevMenu || !a.open {
		a.focus = mailFieldNone
		return
	}
	if a.focus == mailFieldNone {
		return
	}
	if s, n := g.mailAdminField(a.focus); s != nil {
		before := *s
		typeInto(s, n)
		if *s != before {
			a.confirmAll = false
		}
	}
	if isKeyJustPressed(ebiten.KeyTab) || (isKeyJustPressed(ebiten.KeyEnter) && a.focus != mailFieldBody) {
		a.focus = a.focus%3 + 1
	}
}

func (g *Game) mailAdminSend() {
	a := &g.mailAdmin
	if a.busy {
		return
	}
	to, subject, body := strings.TrimSpace(a.to), strings.TrimSpace(a.subject), strings.TrimSpace(a.body)
	if subject == "" || body == "" {
		a.err = "Il faut un titre et un message."
		return
	}
	if to == "" && !a.confirmAll {
		a.confirmAll = true
		a.err = ""
		return
	}
	a.busy = true
	a.err, a.result = "", ""
	a.focus = mailFieldNone
	go func() {
		defer func() { a.busy = false; a.confirmAll = false }()
		n, err := g.api.AdminAnnounce(to, subject, body)
		if err != nil {
			a.err = err.Error()
			if strings.Contains(a.err, "404") {
				a.err += " (serveur pas encore à jour ?)"
			}
			return
		}
		a.result = fmt.Sprintf("Annonce envoyée à %d joueur(s).", n)
		a.subject, a.body = "", ""
		g.addDevLog("Annonce envoyée : " + subject)
		g.mail.lastPoll = g.mail.lastPoll.Add(-mailPollEvery) // pastille à jour tout de suite
	}()
}

// drawMailAdmin dessine la vue « Annonce » dans le panneau du menu dev.
func (g *Game) drawMailAdmin(screen *ebiten.Image, panelX, panelY, panelW, panelH float64,
	btn func(x, y, bw, bh float64, label string, kind buttonKind) bool) {
	a := &g.mailAdmin
	x0 := panelX + 20
	w := panelW - 40
	y := panelY + 80

	uiSubtitle(screen, "Annonce aux joueurs", int(x0), int(y))
	if btn(panelX+panelW-20-110, y-4, 110, 28, "Retour", btnSecondary) {
		a.open = false
		a.focus = mailFieldNone
		return
	}
	y += 30
	drawText(screen, "Arrive dans l'onglet Annonces de la messagerie. Pseudo vide = tous les joueurs.",
		bodyFace(12, false), x0, y, themeMuted, alignLeft)
	y += 26

	click := isMouseJustPressed(ebiten.MouseButtonLeft)
	field := func(id int, fid, placeholder, next string, h float64) {
		s, _ := g.mailAdminField(id)
		registerTextField(textField{id: fid, x: x0, y: y, w: w, h: h, value: s, focused: a.focus == id, label: placeholder, next: next})
		if h > 40 {
			g.drawTextArea(screen, hudRect{x0, y, w, h}, *s, placeholder, a.focus == id)
		} else {
			drawInputField(screen, x0, y, w, h, *s, placeholder, a.focus == id)
		}
		if click && isHovered(x0, y, w, h) {
			a.focus = id
		}
		y += h + 10
	}
	if click && isHovered(panelX, panelY, panelW, panelH) {
		a.focus = mailFieldNone // un clic ailleurs dans le panneau retire le curseur
	}
	field(mailFieldTo, "admin-mail-to", "Pseudo du joueur (vide = tous)", "admin-mail-subject", 34)
	field(mailFieldSubject, "admin-mail-subject", "Titre de l'annonce", "admin-mail-body", 34)
	field(mailFieldBody, "admin-mail-body", "Message", "", 200)
	drawText(screen, fmt.Sprintf("%d / %d", utf8.RuneCountInString(a.body), mailAdminMaxBody),
		bodyFace(12, false), x0+w, y-8, themeMuted, alignRight)
	y += 10

	label, kind := "Envoyer", btnPrimary
	switch {
	case strings.TrimSpace(a.to) == "" && a.confirmAll:
		label, kind = "Confirmer : envoyer à TOUS les joueurs", btnDanger
	case strings.TrimSpace(a.to) == "":
		label = "Envoyer à tous les joueurs"
	default:
		label = "Envoyer à " + strings.TrimSpace(a.to)
	}
	if a.busy {
		kind = btnDisabled
	}
	if btn(x0, y, w, 36, ellipsize(label, bodyFace(14, true), w-20), kind) {
		g.mailAdminSend()
	}
	y += 48
	msg, clr := a.result, themeGreen
	if a.err != "" {
		msg, clr = "Échec : "+a.err, themeOrange
	} else if a.busy {
		msg, clr = "Envoi au serveur…", themeOrange
	}
	if msg != "" {
		for i, l := range wrapText(msg, bodyFace(13, true), w) {
			drawText(screen, l, bodyFace(13, true), x0, y+float64(i)*18, clr, alignLeft)
		}
	}
}
