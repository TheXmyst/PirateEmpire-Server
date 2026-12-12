package game

import (
	"math"
	"time"

	"github.com/TheXmyst/Sea-Dogs/client/internal/client"
	"github.com/google/uuid"
	"github.com/hajimehoshi/ebiten/v2"
)

// push_ui.go : les notifications de l'appli Android.
//
//   - au lancement, le jeu demande au serveur si Firebase est prêt
//     (/push/config), le démarre côté Java, puis envoie le jeton du
//     téléphone au serveur (/push/register) : c'est le serveur qui décide
//     quand envoyer chaque notification (voir server/internal/push) ;
//   - une fois le tutoriel fini, une fenêtre propose d'activer les
//     notifications (une seule fois), puis Android pose sa question ;
//   - Réglages > Notifications : un interrupteur par famille.
//
// Sur PC et dans le navigateur, rien de tout ça n'apparaît.

type pushUIState struct {
	playerID uuid.UUID

	cfg       *client.PushConfig
	cfgBusy   bool
	cfgAfter  time.Time // prochain essai si le serveur n'a pas répondu
	inited    bool
	sentToken string // jeton déjà envoyé au serveur
	regBusy   bool
	regAfter  time.Time

	prompt bool // fenêtre « Activer les notifications ? »

	open     bool // fenêtre Réglages > Notifications
	prefs    *client.PushSettings
	prefsErr string
	busy     bool
}

// Familles affichées (dans l'ordre), avec leur explication.
var pushFamilies = []struct {
	label, hint string
	get         func(*client.PushSettings) *bool
}{
	{"Chantiers et recherches", "Bâtiment, recherche ou navire terminé", func(s *client.PushSettings) *bool { return &s.Builds }},
	{"Flottes", "Une flotte rentre au port", func(s *client.PushSettings) *bool { return &s.Fleets }},
	{"Attaques", "Flotte ennemie en approche, île attaquée", func(s *client.PushSettings) *bool { return &s.PvP }},
	{"Amis et guilde", "Demandes d'ami, invitations de guilde", func(s *client.PushSettings) *bool { return &s.Social }},
	{"Messages", "Messages privés, cadeaux, annonces", func(s *client.PushSettings) *bool { return &s.Messages }},
	{"Rappel du jour", "À 19 h, si la récompense n'est pas prise", func(s *client.PushSettings) *bool { return &s.Daily }},
	{"Nuit calme", "Rien de 23 h à 8 h (sauf les attaques)", func(s *client.PushSettings) *bool { return &s.QuietNight }},
}

// pushReady : Firebase est prêt sur le serveur et on est sur Android.
func (g *Game) pushReady() bool {
	return pushPlatformSupported() && g.push.cfg != nil && g.push.cfg.Enabled
}

// updatePush : à chaque image, une fois connecté.
func (g *Game) updatePush() {
	if !pushPlatformSupported() || g.player == nil || g.api == nil || g.state == StateLogin {
		return
	}
	p := &g.push
	if p.playerID != g.player.ID {
		*p = pushUIState{playerID: g.player.ID, cfg: p.cfg, inited: p.inited}
	}
	now := time.Now()
	// 1. Configuration Firebase du serveur.
	if p.cfg == nil {
		if !p.cfgBusy && now.After(p.cfgAfter) {
			p.cfgBusy = true
			api := g.api
			go func() {
				cfg, err := api.GetPushConfig()
				if err != nil {
					p.cfgAfter = time.Now().Add(time.Minute)
				} else {
					p.cfg = cfg
				}
				p.cfgBusy = false
			}()
		}
		return
	}
	if !p.cfg.Enabled {
		return
	}
	// 2. Démarrer Firebase côté Java (une fois par lancement).
	if !p.inited {
		p.inited = true
		f := p.cfg.Firebase
		pushInit(f.APIKey, f.AppID, f.ProjectID, f.SenderID)
	}
	// 3. Envoyer le jeton du téléphone au serveur.
	if tok := pushToken(); tok != "" && tok != p.sentToken && !p.regBusy && now.After(p.regAfter) {
		p.regBusy = true
		api := g.api
		go func() {
			if err := api.RegisterPushToken(tok); err == nil {
				p.sentToken = tok
			} else {
				p.regAfter = time.Now().Add(time.Minute)
			}
			p.regBusy = false
		}()
	}
	// 4. Proposer d'activer les notifications, une fois le tutoriel fini.
	if !settings.NotifAsked && g.tut.data != nil && g.tut.data.Done && !g.settingsUI.open {
		settings.NotifAsked = true
		saveSettings()
		if !notificationsAllowed() {
			p.prompt = true
		}
	}
}

// --- Fenêtre « Activer les notifications ? » ------------------------------

func (g *Game) pushPromptLayout() (x, y, w, h float64, yes, no uiBox) {
	w, h = 560, 300
	x = math.Round(float64(g.screenWidth)/2 - w/2)
	y = math.Round(float64(g.screenHeight)/2 - h/2)
	no = uiBox{x + 30, y + h - 70, 220, 46}
	yes = uiBox{x + w - 30 - 220, y + h - 70, 220, 46}
	return
}

// updatePushPrompt : renvoie true si la fenêtre est ouverte (elle prend le
// pointeur).
func (g *Game) updatePushPrompt() bool {
	p := &g.push
	if !p.prompt {
		return false
	}
	if consumeEscape() {
		p.prompt = false
		return true
	}
	if !isMouseJustPressed(ebiten.MouseButtonLeft) {
		return true
	}
	mx, my := cursorPositionF()
	_, _, _, _, yes, no := g.pushPromptLayout()
	switch {
	case yes.has(mx, my):
		p.prompt = false
		requestNotificationPermission()
	case no.has(mx, my):
		p.prompt = false
	}
	return true
}

func (g *Game) drawPushPrompt(screen *ebiten.Image) {
	if !g.push.prompt {
		return
	}
	x, y, w, h, yes, no := g.pushPromptLayout()
	drawDimBackground(screen, 150)
	drawWindowFrame(screen, x, y, w, h, "Notifications")
	f := bodyFace(16, false)
	msg := "Veux-tu être prévenu quand un chantier se termine, quand une flotte rentre au port, " +
		"quand un ennemi fait voile vers ton île ou quand tu reçois un message ?\n" +
		"Tu pourras choisir ce que tu reçois dans Réglages > Notifications."
	ly := y + 70
	for _, line := range wrapText(msg, f, w-60) {
		drawText(screen, line, f, x+30, ly, themeText, alignLeft)
		ly += lineH(24)
	}
	drawButton(screen, no.x, no.y, no.w, no.h, "Plus tard", btnSecondary)
	drawButton(screen, yes.x, yes.y, yes.w, yes.h, "Activer", btnPrimary)
}

// --- Réglages > Notifications ----------------------------------------------

type pushSettingsLayout struct {
	x, y, w, h       float64
	closeCX, closeCY float64
	allow            uiBox
	rows             []uiBox // boutons Oui/Non
	rowY             []float64
	done             uiBox
}

func (g *Game) pushSettingsLayout() pushSettingsLayout {
	const pad, gap, col = 30.0, 36.0, 400.0
	L := pushSettingsLayout{w: 2*pad + gap + 2*col, h: 470}
	L.x = math.Round(float64(g.screenWidth)/2 - L.w/2)
	L.y = math.Max(8, math.Round(float64(g.screenHeight)/2-L.h/2))
	L.closeCX, L.closeCY = L.x+L.w-30, L.y+30
	L.allow = uiBox{L.x + L.w - pad - 200, L.y + 66, 200, 40}
	for i := range pushFamilies {
		c, r := i%2, i/2
		left := L.x + pad + float64(c)*(col+gap)
		top := L.y + 132 + float64(r)*72
		L.rowY = append(L.rowY, top)
		L.rows = append(L.rows, uiBox{left + col - 110, top, 110, 36})
	}
	L.done = uiBox{L.x + L.w - pad - 190, L.y + L.h - 62, 190, 44}
	return L
}

func (g *Game) openPushSettings() {
	p := &g.push
	p.open = true
	p.prefsErr = ""
	if p.busy || g.api == nil {
		return
	}
	p.busy = true
	api := g.api
	go func() {
		s, err := api.GetPushSettings()
		if err != nil {
			p.prefsErr = "Impossible de lire tes réglages. Réessaie plus tard."
		} else {
			p.prefs = s
		}
		p.busy = false
	}()
}

func (g *Game) savePushSettings(s client.PushSettings) {
	p := &g.push
	api := g.api
	if api == nil {
		return
	}
	go func() {
		if _, err := api.SetPushSettings(s); err != nil {
			p.prefsErr = "Réglage non enregistré (connexion ?). Réessaie."
		}
	}()
}

// updatePushSettings : appelé par updateSettingsUI quand la fenêtre est ouverte.
func (g *Game) updatePushSettings() {
	p := &g.push
	if consumeEscape() {
		p.open = false
		return
	}
	if !isMouseJustPressed(ebiten.MouseButtonLeft) {
		return
	}
	mx, my := cursorPositionF()
	L := g.pushSettingsLayout()
	switch {
	case math.Hypot(mx-L.closeCX, my-L.closeCY) <= 22,
		!(uiBox{L.x, L.y, L.w, L.h}).has(mx, my),
		L.done.has(mx, my):
		p.open = false
		return
	case L.allow.has(mx, my) && !notificationsAllowed():
		requestNotificationPermission()
		return
	}
	if p.prefs == nil || p.busy {
		return
	}
	for i, b := range L.rows {
		if b.has(mx, my) {
			v := pushFamilies[i].get(p.prefs)
			*v = !*v
			p.prefsErr = ""
			g.savePushSettings(*p.prefs)
		}
	}
}

func (g *Game) drawPushSettings(screen *ebiten.Image) {
	p := &g.push
	L := g.pushSettingsLayout()
	drawDimBackground(screen, 150)
	drawWindowFrame(screen, L.x, L.y, L.w, L.h, "Notifications")
	drawCloseButton(screen, L.closeCX, L.closeCY, 18)

	// Autorisation du téléphone.
	if notificationsAllowed() {
		drawLabel(screen, "Notifications autorisées sur ce téléphone.", L.x+30, L.y+76, 16, true, themeGreen)
	} else {
		drawLabel(screen, "Les notifications sont bloquées sur ce téléphone.", L.x+30, L.y+76, 16, true, themeRed)
		drawButton(screen, L.allow.x, L.allow.y, L.allow.w, L.allow.h, "Autoriser", btnPrimary)
	}

	if p.prefs == nil {
		msg := "Chargement..."
		if p.prefsErr != "" {
			msg = p.prefsErr
		}
		drawLabel(screen, msg, L.x+30, L.y+140, 15, false, themeMuted)
	} else {
		for i, fam := range pushFamilies {
			b := L.rows[i]
			left := L.x + 30 + float64(i%2)*(400+36)
			drawLabel(screen, fam.label, left, L.rowY[i]-2, 16, true, themeGold)
			hint := ellipsize(fam.hint, bodyFace(13, false), 400-125)
			drawLabel(screen, hint, left, L.rowY[i]+22, 13, false, themeMuted)
			if *fam.get(p.prefs) {
				drawButton(screen, b.x, b.y, b.w, b.h, "Oui", btnPrimary)
			} else {
				drawButton(screen, b.x, b.y, b.w, b.h, "Non", btnSecondary)
			}
		}
		if p.prefsErr != "" {
			drawLabel(screen, p.prefsErr, L.x+30, L.y+L.h-50, 14, false, themeRed)
		}
	}
	drawButton(screen, L.done.x, L.done.y, L.done.w, L.done.h, "Fermer", btnPrimary)
}
