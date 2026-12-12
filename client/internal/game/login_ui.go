package game

import (
	"encoding/json"
	"errors"
	"fmt"
	"image/color"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/TheXmyst/Sea-Dogs/client/internal/client"
	"github.com/TheXmyst/Sea-Dogs/client/internal/domain"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
)

// login_ui.go contains all login-related UI and logic.
// This file was extracted from main.go during Phase 1.5 refactoring to reduce file size.
// No logic or behavior changes were made - only code organization.

func (g *Game) UpdateLogin() error {
	mx, my := cursorPosition()
	cmx, cmy := float64(mx), float64(my)

	lay := g.loginLayout()

	// Mise à jour disponible : la fenêtre passe devant l'écran de connexion.
	if g.ui.ShowUpdateModal {
		install, later := g.updateModalButtons()
		g.ui.HoverUpdateBtn = install.has(cmx, cmy)
		if isMouseJustPressed(ebiten.MouseButtonLeft) && !g.ui.UpdateInProgress {
			switch {
			case install.has(cmx, cmy):
				g.ui.UpdateInProgress = true
				g.ui.UpdateError = ""
				g.ui.UpdateProgress = 0
				info := g.ui.UpdateInfo
				go func() {
					err := PerformUpdate(info, func(p float64) { g.ui.UpdateProgress = p })
					if err != nil {
						g.ui.UpdateError = err.Error()
					}
					// PC : le jeu a redémarré avant d'arriver ici. Android :
					// l'installeur est ouvert ; si le joueur l'annule, le
					// bouton permet de le rouvrir.
					g.ui.UpdateInProgress = false
				}()
			case later.has(cmx, cmy) && !updateMandatory:
				g.ui.ShowUpdateModal = false
			}
		}
		return nil // Block other inputs
	}

	clicked := isMouseJustPressed(ebiten.MouseButtonLeft)

	// Survol du bouton principal (le clic est traité juste en dessous).
	g.ui.HoverButton = lay.main.has(cmx, cmy)

	if clicked && lay.main.has(cmx, cmy) {
		if g.ui.IsRegisterMode {
			g.attemptRegister()
		} else {
			g.attemptLogin()
		}
	}

	if clicked && lay.toggle.has(cmx, cmy) {
		g.ui.IsRegisterMode = !g.ui.IsRegisterMode
		g.ui.LoginError = "" // Clear errors when switching
		g.ui.PasswordConfirm = ""
		if g.ui.IsTypingConfirm {
			g.setLoginFocus(loginFocusPass)
		}
	}

	// Focus des champs.
	if clicked {
		switch {
		case lay.user.has(cmx, cmy):
			g.setLoginFocus(loginFocusUser)
		case lay.pass.has(cmx, cmy):
			g.setLoginFocus(loginFocusPass)
		case g.ui.IsRegisterMode && lay.confirm.has(cmx, cmy):
			g.setLoginFocus(loginFocusConfirm)
		default:
			g.setLoginFocus(loginFocusNone)
		}
	}

	// Case « Se souvenir de moi » : toute la ligne (case + texte) est cliquable.
	if clicked && lay.remember.has(cmx, cmy) {
		g.ui.RememberMe = !g.ui.RememberMe
		if !g.ui.RememberMe {
			g.forgetSession()
		}
	}

	if isKeyJustPressed(ebiten.KeyEnter) || isKeyJustPressed(ebiten.KeyKPEnter) {
		if g.ui.IsRegisterMode {
			g.attemptRegister()
		} else {
			g.attemptLogin()
		}
	}
	if isKeyJustPressed(ebiten.KeyTab) {
		// Pseudo -> mot de passe (-> confirmation en inscription) -> pseudo.
		switch {
		case g.ui.IsTypingUser:
			g.setLoginFocus(loginFocusPass)
		case g.ui.IsTypingPass && g.ui.IsRegisterMode:
			g.setLoginFocus(loginFocusConfirm)
		default:
			g.setLoginFocus(loginFocusUser)
		}
	}

	g.handleTextInput()
	// Confirmation corrigée : le message d'erreur n'a plus lieu d'être.
	if g.ui.LoginError == loginMismatchMsg && g.ui.PasswordConfirm == g.ui.Password {
		g.ui.LoginError = ""
	}
	return nil
}

// loginErrorText : message d'erreur court, avec une majuscule.
func loginErrorText(err error) string {
	msg := err.Error()
	// « serveur injoignable (adresse) : détail technique » -> sans le détail.
	if i := strings.Index(msg, ") : "); strings.HasPrefix(msg, "serveur injoignable") && i > 0 {
		msg = msg[:i+1]
	}
	if r := []rune(msg); len(r) > 0 {
		msg = strings.ToUpper(string(r[0])) + string(r[1:])
	}
	return msg
}

const loginMismatchMsg = "Les mots de passe ne correspondent pas"

// Champ actif de l'écran de connexion.
const (
	loginFocusNone = iota
	loginFocusUser
	loginFocusPass
	loginFocusConfirm
)

func (g *Game) setLoginFocus(f int) {
	g.ui.IsTypingUser = f == loginFocusUser
	g.ui.IsTypingPass = f == loginFocusPass
	g.ui.IsTypingConfirm = f == loginFocusConfirm
}

// loginLayout : position de chaque élément de l'écran de connexion. Le dessin
// (DrawLogin) et les clics (UpdateLogin) lisent les mêmes rectangles, ils ne
// peuvent plus se décaler.
type loginRects struct {
	panel, user, pass, remember, main, toggle hudRect
	// confirm : « Confirmer le mot de passe », en inscription seulement
	// (vide en mode connexion).
	confirm hudRect
}

const (
	loginPanelW = 340.0
	loginPanelH = 386.0
	loginFieldW = 284.0
	loginFieldH = 46.0
)

func (g *Game) loginLayout() loginRects {
	w, h := float64(g.screenWidth), float64(g.screenHeight)

	// Le logo est peint dans le haut de l'affiche (environ 20 % de sa
	// hauteur). Le panneau se place juste dessous, entre les capitaines
	// (remonté si l'écran est trop court pour le pied de page).
	top := 150.0
	if g.loginBG != nil {
		b := g.loginBG.Bounds()
		scale := math.Max(w/float64(b.Dx()), h/float64(b.Dy()))
		top = 0.205*float64(b.Dy())*scale + 10
	}
	bottom := h - 46
	px := w/2 - loginPanelW/2
	fx := w/2 - loginFieldW/2
	var r loginRects

	// Inscription : un champ de plus (confirmation du mot de passe), le
	// panneau s'allonge.
	if g.ui.IsRegisterMode {
		const regH = loginPanelH + 76
		if bottom-top-6 < regH {
			// Écran court : champs un peu moins hauts et plus serrés.
			const ph = 368.0
			py := math.Max(8, math.Min(top+2, bottom-ph))
			r.panel = hudRect{px, py, loginPanelW, ph}
			r.user = hudRect{fx, py + 58, loginFieldW, 40}
			r.pass = hudRect{fx, py + 120, loginFieldW, 40}
			r.confirm = hudRect{fx, py + 182, loginFieldW, 40}
			r.remember = hudRect{fx, py + 228, loginFieldW, 24}
			r.main = hudRect{fx, py + 258, loginFieldW, 44}
			r.toggle = hudRect{fx, py + 320, loginFieldW, 36}
			return r
		}
		py := math.Max(8, math.Min(top+6, bottom-regH))
		r.panel = hudRect{px, py, loginPanelW, regH}
		r.user = hudRect{fx, py + 70, loginFieldW, loginFieldH}
		r.pass = hudRect{fx, py + 146, loginFieldW, loginFieldH}
		r.confirm = hudRect{fx, py + 222, loginFieldW, loginFieldH}
		r.remember = hudRect{fx, py + 280, loginFieldW, 26}
		r.main = hudRect{fx, py + 322, loginFieldW, 52}
		r.toggle = hudRect{fx, py + 400, loginFieldW, 42}
		return r
	}

	// Écran court (téléphone en paysage) : panneau plus serré, pour rester
	// sous le logo au lieu de passer dessus.
	if bottom-top-6 < loginPanelH {
		const ph = 330.0
		py := math.Max(8, math.Min(top+2, bottom-ph))
		r.panel = hudRect{px, py, loginPanelW, ph}
		r.user = hudRect{fx, py + 60, loginFieldW, 44}
		r.pass = hudRect{fx, py + 126, loginFieldW, 44}
		r.remember = hudRect{fx, py + 178, loginFieldW, 26}
		r.main = hudRect{fx, py + 212, loginFieldW, 46}
		r.toggle = hudRect{fx, py + 280, loginFieldW, 38}
		return r
	}
	py := math.Max(8, math.Min(top+6, bottom-loginPanelH))
	r.panel = hudRect{px, py, loginPanelW, loginPanelH}
	r.user = hudRect{fx, py + 70, loginFieldW, loginFieldH}
	r.pass = hudRect{fx, py + 146, loginFieldW, loginFieldH}
	r.remember = hudRect{fx, py + 204, loginFieldW, 26}
	r.main = hudRect{fx, py + 246, loginFieldW, 52}
	r.toggle = hudRect{fx, py + 324, loginFieldW, 42}
	return r
}

// canResumeSession : « SET SAIL » peut reprendre la session mémorisée (même
// pseudo, mot de passe pas retapé).
func (g *Game) canResumeSession() bool {
	return g.ui.SavedToken != "" && g.ui.Password == "" &&
		strings.EqualFold(strings.TrimSpace(g.ui.Username), g.ui.SavedUser)
}

func (g *Game) attemptLogin() {
	if g.ui.LoginBusy || waitingForUpdateCheck(g) {
		return
	}
	resume := g.canResumeSession()
	if g.ui.Username == "" || (g.ui.Password == "" && !resume) {
		g.ui.LoginError = "Champs vides"
		return
	}

	g.ui.LoginError = "Connexion..."
	g.ui.LoginBusy = true
	username, password, remember, token := g.ui.Username, g.ui.Password, g.ui.RememberMe, g.ui.SavedToken

	go func() {
		defer func() { g.ui.LoginBusy = false }()
		var resp *client.LoginResponse
		var err error
		if resume {
			resp, err = g.api.ResumeSession(token)
			if errors.Is(err, client.ErrSessionExpired) {
				g.forgetSession()
				g.ui.RememberMe = remember
				g.ui.IsTypingUser = false
				g.ui.IsTypingPass = true
			}
		} else {
			resp, err = g.api.Login(username, password, remember)
		}
		if err != nil {
			g.ui.LoginError = loginErrorText(err)
			g.Log("Login Failed: %v", err)
			return
		}
		if resume {
			// Le pseudo exact (majuscules) vient de la session mémorisée.
			username = g.ui.SavedUser
		}

		if g.player == nil {
			g.player = &domain.Player{}
		}

		g.player.ID = resp.PlayerID
		g.player.Username = username
		g.player.IsAdmin = resp.IsAdmin
		g.player.IsDev = resp.IsDev
		if resp.Role != "" {
			g.player.Role = resp.Role
		}

		// Token is already stored in g.api.Token by the Login method
		g.ui.LoginError = "Success!"
		// Trigger Polling
		g.startPolling()
		g.state = StatePlaying

		if remember && resp.Token != "" {
			g.saveSession(username, resp.Token)
		} else {
			g.forgetSession()
		}
		g.ui.Password = "" // inutile de le garder en mémoire une fois connecté
	}()
}

// saveSession garde le pseudo et le jeton de 30 jours (jamais le mot de passe).
func (g *Game) saveSession(username, token string) {
	g.ui.SavedUser, g.ui.SavedToken = username, token
	data, err := json.Marshal(Credentials{Username: username, Token: token})
	if err != nil {
		return
	}
	if err := writeUserFile("credentials.json", data); err != nil {
		g.Log("[LOGIN] Impossible de mémoriser la session: %v", err)
	}
}

// forgetSession efface la session mémorisée (case décochée, jeton expiré).
func (g *Game) forgetSession() {
	g.ui.SavedUser, g.ui.SavedToken = "", ""
	_ = removeUserFile("credentials.json")
}

func (g *Game) attemptRegister() {
	if waitingForUpdateCheck(g) {
		return
	}
	if g.ui.Username == "" || g.ui.Password == "" || g.ui.PasswordConfirm == "" {
		g.ui.LoginError = "Champs vides"
		return
	}
	if g.ui.Password != g.ui.PasswordConfirm {
		// Faute de frappe : rien n'est envoyé, on fait retaper la confirmation.
		g.ui.LoginError = loginMismatchMsg
		g.ui.PasswordConfirm = ""
		g.setLoginFocus(loginFocusConfirm)
		return
	}

	g.ui.LoginError = "Creation..."

	go func() {
		err := g.api.Register(g.ui.Username, g.ui.Password)
		if err != nil {
			g.ui.LoginError = loginErrorText(err)
			g.Log("Register Failed: %v", err)
			return
		}

		// Auto Login after Register
		g.ui.PasswordConfirm = ""
		g.attemptLogin()
	}()
}

func (g *Game) startPolling() {
	go func() {
		ticker := time.NewTicker(1 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			if g.player != nil && g.state == StatePlaying {
				p, err := g.api.GetStatus()
				if err == nil {
					g.updateChan <- p
					// Also refresh captains periodically
					captains, err := g.api.GetCaptains()
					if err == nil {
						g.captains = captains
						// Le serveur répond de nouveau : on efface une erreur
						// réseau restée affichée dans la fenêtre Capitaines.
						if g.ui.CaptainUIError != "" && !g.ui.CaptainUIBusy {
							g.ui.CaptainUIError = ""
						}
					}
				}
			}
		}
	}()
}

func (g *Game) handleTextInput() {
	chars := ebiten.InputChars()
	if len(chars) > 0 {
		if g.ui.IsTypingUser {
			g.ui.Username += string(chars)
		} else if g.ui.IsTypingPass {
			g.ui.Password += string(chars)
		} else if g.ui.IsTypingConfirm {
			g.ui.PasswordConfirm += string(chars)
		}
	}

	if isKeyJustPressed(ebiten.KeyBackspace) {
		// On retire une lettre entière (é, ç... prennent plusieurs octets).
		if g.ui.IsTypingUser {
			g.ui.Username = dropLastRune(g.ui.Username)
		} else if g.ui.IsTypingPass {
			g.ui.Password = dropLastRune(g.ui.Password)
		} else if g.ui.IsTypingConfirm {
			g.ui.PasswordConfirm = dropLastRune(g.ui.PasswordConfirm)
		}
	}
}

func dropLastRune(s string) string {
	if s == "" {
		return s
	}
	_, size := utf8.DecodeLastRuneInString(s)
	return s[:len(s)-size]
}

func (g *Game) DrawLogin(screen *ebiten.Image) {
	w, h := float64(g.screenWidth), float64(g.screenHeight)

	if g.loginBG != nil {
		bounds := g.loginBG.Bounds()
		iw, ih := bounds.Dx(), bounds.Dy()
		op := &ebiten.DrawImageOptions{}
		op.Filter = ebiten.FilterLinear
		scaleX := w / float64(iw)
		scaleY := h / float64(ih)
		scale := scaleX
		if scaleY > scale {
			scale = scaleY
		}
		op.GeoM.Scale(scale, scale)
		// Centré en largeur, mais calé en haut : sur un écran plus large que
		// l'image (téléphone en paysage), on rogne le bas (le trésor) plutôt
		// que le logo SeaDogs peint en haut de l'affiche.
		op.GeoM.Translate(w/2-float64(iw)*scale/2, 0)
		screen.DrawImage(g.loginBG, op)
	} else {
		screen.Fill(color.Black)
	}

	// Pas de logo dessiné par-dessus : il fait déjà partie de l'image de fond.
	lay := g.loginLayout()
	cx := w / 2
	p := lay.panel

	// Panneau bois & or, avec un double filet doré.
	drawThemePanel(screen, p.x, p.y, p.w, p.h, 16)
	strokeRoundRect(screen, p.x+5, p.y+5, p.w-10, p.h-10, 12, 1, themeGoldDim)

	title := "CONNEXION"
	if g.ui.IsRegisterMode {
		title = "NOUVEAU CAPITAINE"
	}
	drawText(screen, title, titleFace(22), cx, p.y+14, themeGold, alignCenter)

	labelF := bodyFace(13, true)
	drawText(screen, "Nom du capitaine", labelF, lay.user.x+2, lay.user.y-20, themeMuted, alignLeft)
	drawText(screen, "Mot de passe", labelF, lay.pass.x+2, lay.pass.y-20, themeMuted, alignLeft)

	registerTextField(textField{id: "login-user", x: lay.user.x, y: lay.user.y, w: lay.user.w, h: lay.user.h,
		value: &g.ui.Username, focused: g.ui.IsTypingUser, label: "Nom du capitaine", next: "login-pass"})
	passNext := ""
	if g.ui.IsRegisterMode {
		passNext = "login-confirm"
	}
	registerTextField(textField{id: "login-pass", x: lay.pass.x, y: lay.pass.y, w: lay.pass.w, h: lay.pass.h,
		value: &g.ui.Password, focused: g.ui.IsTypingPass, label: "Mot de passe", password: true, next: passNext})
	if g.ui.IsRegisterMode {
		c := lay.confirm
		drawText(screen, "Confirmer le mot de passe", labelF, c.x+2, c.y-20, themeMuted, alignLeft)
		registerTextField(textField{id: "login-confirm", x: c.x, y: c.y, w: c.w, h: c.h,
			value: &g.ui.PasswordConfirm, focused: g.ui.IsTypingConfirm, label: "Confirmer le mot de passe", password: true})
	}

	drawLoginField(screen, lay.user, g.ui.IsTypingUser)
	utxt := g.ui.Username
	if g.ui.IsTypingUser && (g.ui.CaretTimer/30)%2 == 0 {
		utxt += "|"
	}
	drawText(screen, utxt, bodyFace(15, false), lay.user.x+14, lay.user.y+lay.user.h/2-10, themeText, alignLeft)

	drawLoginField(screen, lay.pass, g.ui.IsTypingPass)
	g.drawPasswordDots(screen, g.ui.Password, g.ui.IsTypingPass, lay.pass.x+14, lay.pass.y, lay.pass.w-28, lay.pass.h)

	if g.ui.IsRegisterMode {
		c := lay.confirm
		drawLoginField(screen, c, g.ui.IsTypingConfirm)
		// Place à droite pour la coche / la croix.
		g.drawPasswordDots(screen, g.ui.PasswordConfirm, g.ui.IsTypingConfirm, c.x+14, c.y, c.w-28-24, c.h)
		if g.ui.PasswordConfirm != "" {
			drawConfirmMark(screen, c.x+c.w-24, c.y+c.h/2, g.ui.PasswordConfirm == g.ui.Password)
		}
	}

	// Se souvenir de moi : case dorée + texte, la ligne entière est cliquable.
	rb := lay.remember
	boxS := 20.0
	bx, by := rb.x+2, rb.y+(rb.h-boxS)/2
	hoverRem := isHovered(rb.x, rb.y, rb.w, rb.h)
	fillRoundRect(screen, bx, by, boxS, boxS, 4, color.NRGBA{0, 0, 0, 140})
	boxBorder := color.Color(themeGoldDim)
	if hoverRem || g.ui.RememberMe {
		boxBorder = themeGold
	}
	strokeRoundRect(screen, bx, by, boxS, boxS, 4, 1.5, boxBorder)
	if g.ui.RememberMe {
		// Coche dorée.
		vector.StrokeLine(screen, float32(bx+4.5), float32(by+10.5), float32(bx+8.5), float32(by+14.5), 2.5, themeGold, true)
		vector.StrokeLine(screen, float32(bx+8.5), float32(by+14.5), float32(bx+15.5), float32(by+5.5), 2.5, themeGold, true)
	}
	remCol := color.Color(themeMuted)
	if hoverRem || g.ui.RememberMe {
		remCol = themeText
	}
	drawText(screen, "Se souvenir de moi", bodyFace(14, false), bx+boxS+10, rb.y+rb.h/2-9, remCol, alignLeft)

	// Bouton principal doré.
	mainLabel := "SET SAIL"
	if g.ui.IsRegisterMode {
		mainLabel = "SIGN UP"
	}
	if g.ui.LoginBusy {
		mainLabel = "..."
	}
	drawButton(screen, lay.main.x, lay.main.y, lay.main.w, lay.main.h, mainLabel, btnPrimary)

	// Séparateur « ou » puis bouton secondaire bien visible.
	sepY := lay.main.y + lay.main.h + 13
	orF := bodyFace(12, false)
	vector.StrokeLine(screen, float32(p.x+30), float32(sepY), float32(cx-18), float32(sepY), 1, themeGoldDim, true)
	vector.StrokeLine(screen, float32(cx+18), float32(sepY), float32(p.x+p.w-30), float32(sepY), 1, themeGoldDim, true)
	drawText(screen, "ou", orF, cx, sepY-8, themeMuted, alignCenter)

	toggleLabel := "CREATE ACCOUNT"
	if g.ui.IsRegisterMode {
		toggleLabel = "BACK TO LOGIN"
	}
	drawButton(screen, lay.toggle.x, lay.toggle.y, lay.toggle.w, lay.toggle.h, toggleLabel, btnSecondary)

	versionLabel := "v0.9.0-alpha"
	if ClientVersion != "dev" && ClientVersion != "" {
		versionLabel += " (" + ClientVersion + ")"
	}
	uiPrint(screen, versionLabel, 10, int(h)-40)
	uiPrint(screen, "Developed by Masterkey Technologic", 10, int(h)-20)

	if g.ui.LoginError != "" {
		f := bodyFace(14, true)
		tw := textWidth(g.ui.LoginError, f)
		ey := p.y + p.h + 10
		fillRoundRect(screen, cx-tw/2-12, ey, tw+24, 26, 13, color.RGBA{20, 13, 7, 220})
		drawText(screen, g.ui.LoginError, f, cx, ey+4, themeOrange, alignCenter)
	}

	if g.ui.ShowUpdateModal {
		g.drawUpdateModal(screen)
	}
}

// drawLoginField : champ de saisie creusé, cadre doré (plus vif quand actif).
func drawLoginField(screen *ebiten.Image, r hudRect, focused bool) {
	fillRoundRect(screen, r.x, r.y, r.w, r.h, 9, color.NRGBA{8, 5, 2, 200})
	fillRoundRect(screen, r.x+2, r.y+2, r.w-4, 6, 4, color.NRGBA{0, 0, 0, 90}) // ombre intérieure
	if focused {
		strokeRoundRect(screen, r.x-2, r.y-2, r.w+4, r.h+4, 11, 3, color.NRGBA{224, 176, 74, 60})
		strokeRoundRect(screen, r.x, r.y, r.w, r.h, 9, 1.8, themeGold)
	} else {
		strokeRoundRect(screen, r.x, r.y, r.w, r.h, 9, 1.4, themeGoldDark)
	}
}

// drawConfirmMark : coche verte si les deux mots de passe sont identiques,
// croix orange sinon (centrée en cx, cy).
func drawConfirmMark(screen *ebiten.Image, cx, cy float64, ok bool) {
	x, y := float32(cx), float32(cy)
	if ok {
		green := color.NRGBA{110, 200, 90, 255}
		vector.StrokeLine(screen, x-7, y, x-2, y+5, 2.8, green, true)
		vector.StrokeLine(screen, x-2, y+5, x+7, y-6, 2.8, green, true)
		return
	}
	vector.StrokeLine(screen, x-6, y-6, x+6, y+6, 2.8, themeOrange, true)
	vector.StrokeLine(screen, x+6, y-6, x-6, y+6, 2.8, themeOrange, true)
}

// updateModalButtons : boutons « Installer » et « Plus tard ».
func (g *Game) updateModalButtons() (install, later hudRect) {
	cx, cy := float64(g.screenWidth)/2, float64(g.screenHeight)/2
	install = hudRect{cx - 110, cy + 30, 220, 52}
	later = hudRect{cx - 80, cy + 92, 160, 32}
	return
}

func (g *Game) drawUpdateModal(screen *ebiten.Image) {
	w, h := float64(g.screenWidth), float64(g.screenHeight)
	uiFillRect(screen, 0, 0, float32(w), float32(h), color.RGBA{0, 0, 0, 180}, vecAA)
	cx, cy := w/2, h/2
	bw, bh := 480.0, 270.0
	drawThemePanel(screen, cx-bw/2, cy-bh/2, bw, bh, 18)
	drawText(screen, "Mise à jour disponible", titleFace(34), cx, cy-bh/2+22, themeGold, alignCenter)
	drawText(screen, "Une nouvelle version de SeaDogs est prête.", bodyFace(15, false), cx, cy-50, themeText, alignCenter)
	if updateInstallerOpened && g.ui.UpdateError == "" && !g.ui.UpdateInProgress {
		drawText(screen, "Appuie sur « Mettre à jour » dans la fenêtre d'Android.", bodyFace(13, false), cx, cy-20, themeGold, alignCenter)
	}
	if g.ui.UpdateError != "" {
		drawText(screen, ellipsize(g.ui.UpdateError, bodyFace(13, false), bw-40), bodyFace(13, false), cx, cy-20, themeOrange, alignCenter)
	}

	install, later := g.updateModalButtons()
	if g.ui.UpdateInProgress {
		bar := hudRect{cx - 170, install.y + 14, 340, 14}
		fillRoundRect(screen, bar.x, bar.y, bar.w, bar.h, 7, color.NRGBA{255, 255, 255, 30})
		if p := g.ui.UpdateProgress; p > 0 {
			fillRoundRect(screen, bar.x, bar.y, math.Max(14, bar.w*math.Min(p, 1)), bar.h, 7, themeGold)
		}
		label := "Téléchargement…"
		if p := g.ui.UpdateProgress; p > 0 {
			label = fmt.Sprintf("Téléchargement… %d %%", int(math.Min(p, 1)*100))
			if p >= 1 {
				label = "Installation, le jeu va redémarrer…"
			}
		}
		drawText(screen, label, bodyFace(14, false), cx, bar.y+26, themeText, alignCenter)
		return
	}

	top := themeGold
	if g.ui.HoverUpdateBtn {
		top = color.RGBA{243, 207, 122, 255}
	}
	fillRoundRect(screen, install.x, install.y, install.w, install.h, 14, themeGoldDark)
	fillRoundRect(screen, install.x, install.y, install.w, install.h-6, 14, top)
	label := "Installer"
	if g.ui.UpdateError != "" {
		label = "Réessayer"
	}
	drawText(screen, label, titleFace(26), cx, install.y+9, themeInk, alignCenter)
	if !updateMandatory {
		drawText(screen, "Plus tard", bodyFace(14, false), cx, later.y+7, themeMuted, alignCenter)
	}
}

// waitingForUpdateCheck : sur Android la mise à jour est obligatoire, donc
// on attend la réponse du serveur avant de laisser se connecter.
func waitingForUpdateCheck(g *Game) bool {
	if !updateMandatory || !updatesEnabled() || updateCheckDone.Load() {
		return false
	}
	g.ui.LoginError = "Recherche de mise à jour, un instant…"
	return true
}

// Mot de passe masqué : des points dessinés un par un, tous identiques.
// (Avant, une ligne d'astérisques : la police en décalait certains en hauteur
// selon leurs voisins, et au-delà de ~40 caractères ils sortaient du cadre.)
const (
	passDotGap    = 10.0 // distance entre deux points
	passDotRadius = 3.2
)

// drawPasswordDots dessine le contenu du champ mot de passe (x, w : zone de
// texte à l'intérieur du cadre ; y, h : le cadre).
func (g *Game) drawPasswordDots(screen *ebiten.Image, value string, focused bool, x, y, w, h float64) {
	midY := y + h/2
	caretOn := focused && (g.ui.CaretTimer/30)%2 == 0
	n := utf8.RuneCountInString(value)

	if n == 0 && !g.ui.IsRegisterMode && g.canResumeSession() {
		// Session mémorisée : pas besoin de retaper le mot de passe.
		f := bodyFace(uiTextSize, false)
		drawText(screen, "Mot de passe mémorisé", f, x, midY-8, color.RGBA{200, 185, 150, 170}, alignLeft)
		if caretOn {
			uiFillRect(screen, float32(x+textWidth("Mot de passe mémorisé", f)+4), float32(midY-8), 1.5, 16, themeText, vecAA)
		}
		return
	}

	// Mot de passe long : on montre les derniers points, comme un vrai champ
	// qui défile.
	maxDots := int((w - 12) / passDotGap)
	shown := n
	if shown > maxDots {
		shown = maxDots
	}
	for i := 0; i < shown; i++ {
		dx := x + passDotRadius + float64(i)*passDotGap
		vector.DrawFilledCircle(screen, float32(dx), float32(midY), passDotRadius, themeText, vecAA)
	}
	if caretOn {
		caretX := x + float64(shown)*passDotGap
		if shown == 0 {
			caretX = x
		}
		uiFillRect(screen, float32(caretX), float32(midY-8), 1.5, 16, themeText, vecAA)
	}
}
