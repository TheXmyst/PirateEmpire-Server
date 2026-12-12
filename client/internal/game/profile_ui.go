package game

// =============================================================================
//  FENÊTRE PROFIL  (profile_ui.go)
// =============================================================================
//
// Demande de Kevin (11/12/2026) : un clic sur le cadre pseudo / île / niveau
// en haut à gauche ouvre le profil :
//   - pseudo : changeable UNE seule fois (ensuite définitif) ;
//   - nom de l'île : une fois tous les 30 jours ;
//   - avatar : le visage d'un capitaine débloqué (les autres sont grisés).
// Le serveur vérifie tout (handlers_profile.go).
//
// Comme les Réglages, la fenêtre lit le pointeur en premier et le garde pour
// elle (capturePointer) : rien ne passe au jeu en dessous.
// =============================================================================

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/TheXmyst/Sea-Dogs/client/internal/client"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
)

const (
	profFocusNone = iota
	profFocusName
	profFocusIsland
)

const (
	profNameMax   = 20
	profIslandMax = 24
)

type profileUIState struct {
	open    bool
	focus   int
	name    string // saisie du pseudo
	island  string // saisie du nom de l'île
	confirm bool   // « Changer ton pseudo ? C'est définitif » affiché

	info    *client.ProfileInfo
	loading bool
	busy    bool
	msg     string
	msgErr  bool
	scroll  float64 // défilement de la grille des avatars
}

// Positions (calculées depuis la taille de l'écran, partagées dessin / clics).
type profileLayout struct {
	win                  uiBox
	closeCX, closeCY     float64
	avCX, avCY, avR      float64
	nameField, nameBtn   uiBox
	islField, islBtn     uiBox
	grid                 uiBox // zone qui défile
	cell                 float64
	cols                 int
	confirmBox           uiBox
	confirmNo, confirmOK uiBox
	leftX, leftW         float64
}

func (g *Game) profileLayout() profileLayout {
	const w, h, pad, colW = 880.0, 520.0, 28.0, 330.0
	L := profileLayout{}
	x := math.Round(float64(g.screenWidth)/2 - w/2)
	y := math.Round(math.Max(8, float64(g.screenHeight)/2-h/2))
	L.win = uiBox{x, y, w, h}
	L.closeCX, L.closeCY = x+w-34, y+32
	L.leftX, L.leftW = x+pad, colW

	L.avR = 56
	L.avCX, L.avCY = L.leftX+L.avR+4, y+72+L.avR

	bw := 118.0
	fw := colW - bw - 10
	L.nameField = uiBox{L.leftX, y + 238, fw, 38}
	L.nameBtn = uiBox{L.leftX + fw + 10, y + 238, bw, 38}
	L.islField = uiBox{L.leftX, y + 344, fw, 38}
	L.islBtn = uiBox{L.leftX + fw + 10, y + 344, bw, 38}

	rx := L.leftX + colW + 32
	rw := x + w - pad - rx
	L.cell = 92
	L.cols = int((rw + 4) / L.cell)
	gw := float64(L.cols) * L.cell
	L.grid = uiBox{rx + (rw-gw)/2, y + 118, gw, y + h - 22 - (y + 118)}

	cw, ch := 520.0, 210.0
	L.confirmBox = uiBox{x + w/2 - cw/2, y + h/2 - ch/2, cw, ch}
	L.confirmNo = uiBox{L.confirmBox.x + 24, L.confirmBox.y + ch - 64, 180, 42}
	L.confirmOK = uiBox{L.confirmBox.x + cw - 24 - 220, L.confirmBox.y + ch - 64, 220, 42}
	return L
}

// avatarCellAt : index de l'avatar sous (mx, my) dans la grille, ou -1.
func (L profileLayout) avatarCellAt(mx, my, scroll float64, n int) int {
	if !L.grid.has(mx, my) {
		return -1
	}
	col := int((mx - L.grid.x) / L.cell)
	row := int((my - L.grid.y + scroll) / L.cell)
	if col < 0 || col >= L.cols {
		return -1
	}
	i := row*L.cols + col
	if i < 0 || i >= n {
		return -1
	}
	return i
}

func (g *Game) islandName() string {
	if g.player == nil || len(g.player.Islands) == 0 {
		return ""
	}
	return g.player.Islands[0].Name
}

// openProfile : ouvre la fenêtre et charge les avatars.
func (g *Game) openProfile() {
	if g.player == nil {
		return
	}
	p := &g.profile
	p.open = true
	p.focus = profFocusNone
	p.confirm = false
	p.msg, p.msgErr = "", false
	// Champs vides : sur téléphone, pas besoin d'effacer l'ancien nom.
	p.name, p.island = "", ""
	p.scroll = 0
	pointer.clickForDraw = false // le clic qui ouvre ne clique pas dedans
	if p.loading {
		return
	}
	p.loading = true
	go func() {
		defer func() { p.loading = false }()
		info, err := g.api.GetProfile()
		if err != nil {
			p.msg, p.msgErr = friendlyError(err), true
			return
		}
		p.info = info
		if g.player != nil {
			g.player.Avatar = info.Avatar
		}
	}()
}

func (g *Game) closeProfile() {
	g.profile.open = false
	g.profile.focus = profFocusNone
	g.profile.confirm = false
}

// profileTyping : un champ du profil a le clavier.
func (g *Game) profileTyping() bool { return g.profile.open && g.profile.focus != profFocusNone }

func (g *Game) usernameLocked() bool {
	if g.player == nil {
		return true
	}
	return g.player.UsernameChanged || (g.profile.info != nil && g.profile.info.UsernameChanged)
}

// islandWait : date du prochain renommage possible ("" = maintenant).
func (g *Game) islandWait() string {
	if info := g.profile.info; info != nil && info.IslandNextAt != nil {
		return info.IslandNextAt.Local().Format("02/01/2006")
	}
	return ""
}

func (p *profileUIState) say(msg string, isErr bool) { p.msg, p.msgErr = msg, isErr }

// askUsername : vérifie la saisie puis montre la confirmation.
func (g *Game) askUsername() {
	p := &g.profile
	name := strings.TrimSpace(p.name)
	switch {
	case g.usernameLocked():
		p.say("Ton pseudo a déjà été changé, il est définitif.", true)
	case name == "" || name == g.player.Username:
		p.say("Écris ton nouveau pseudo dans la case.", true)
	case !validUsernameClient(name):
		p.say("Pseudo : 3 à 20 caractères, lettres, chiffres, _ ou -", true)
	default:
		p.name = name
		p.focus = profFocusNone
		p.confirm = true
		p.msg = ""
	}
}

func validUsernameClient(s string) bool {
	n := utf8.RuneCountInString(s)
	if n < 3 || n > 20 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

func (g *Game) changeUsername() {
	p := &g.profile
	if p.busy {
		return
	}
	p.busy, p.confirm = true, false
	name := p.name
	go func() {
		defer func() { p.busy = false }()
		res, err := g.api.ChangeUsername(name)
		if err != nil {
			p.say(friendlyError(err), true)
			return
		}
		old := g.player.Username
		g.player.Username = res.Username
		g.player.UsernameChanged = true
		if p.info != nil {
			p.info.UsernameChanged = true
		}
		// « Se souvenir de moi » : même jeton, nouveau pseudo.
		if g.ui.SavedToken != "" && strings.EqualFold(g.ui.SavedUser, old) {
			g.saveSession(res.Username, g.ui.SavedToken)
		}
		g.ui.Username = res.Username
		g.chatLayout = nil
		p.say("C'est fait ! Tu t'appelles maintenant "+res.Username+". Connecte-toi avec ce pseudo.", false)
		g.refreshStatusAfterDevAction()
	}()
}

func (g *Game) renameIsland() {
	p := &g.profile
	if p.busy {
		return
	}
	name := strings.Join(strings.Fields(p.island), " ")
	switch {
	case g.islandWait() != "":
		p.say("Tu pourras renommer ton île le "+g.islandWait()+".", true)
		return
	case name == "" || name == g.islandName():
		p.say("Écris le nouveau nom de ton île dans la case.", true)
		return
	case utf8.RuneCountInString(name) < 3:
		p.say("Le nom de l'île doit faire au moins 3 caractères.", true)
		return
	}
	p.busy = true
	p.focus = profFocusNone
	go func() {
		defer func() { p.busy = false }()
		res, err := g.api.RenameIsland(name)
		if err != nil {
			p.say(friendlyError(err), true)
			return
		}
		if len(g.player.Islands) > 0 {
			g.player.Islands[0].Name = res.Name
		}
		p.island = res.Name
		if p.info != nil {
			p.info.IslandNextAt = res.NextAt
		}
		p.say("Ton île s'appelle maintenant "+res.Name+" !", false)
		g.refreshStatusAfterDevAction()
	}()
}

func (g *Game) pickAvatar(a client.ProfileAvatar) {
	p := &g.profile
	if p.busy || p.info == nil {
		return
	}
	if !a.Unlocked {
		p.say(a.Name+" : pas encore débloqué. Recrute-le à la Taverne !", true)
		return
	}
	if a.TemplateID == p.info.Avatar {
		return
	}
	prev := p.info.Avatar
	p.info.Avatar = a.TemplateID // tout de suite à l'écran
	g.player.Avatar = a.TemplateID
	p.busy = true
	go func() {
		defer func() { p.busy = false }()
		if _, err := g.api.SetAvatar(a.TemplateID); err != nil {
			p.info.Avatar = prev
			g.player.Avatar = prev
			p.say(friendlyError(err), true)
			return
		}
		g.chatLayout = nil
		p.say("Nouvel avatar : "+a.Name+".", false)
	}()
}

// updateProfileUI : appelé au début de chaque Update (après le défilement).
// Quand la fenêtre est ouverte, elle garde le pointeur et le clavier.
func (g *Game) updateProfileUI() {
	p := &g.profile
	if !p.open {
		return
	}
	if g.state != StatePlaying && g.state != StateWorldMap {
		g.closeProfile()
		return
	}
	if g.settingsUI.open {
		return
	}
	defer capturePointer()

	// Clavier.
	switch p.focus {
	case profFocusName:
		typeInto(&p.name, profNameMax)
		if isKeyJustPressed(ebiten.KeyEnter) {
			g.askUsername()
		}
	case profFocusIsland:
		typeInto(&p.island, profIslandMax)
		if isKeyJustPressed(ebiten.KeyEnter) {
			g.renameIsland()
		}
	}
	if isKeyJustPressed(ebiten.KeyTab) && !p.confirm {
		switch p.focus {
		case profFocusName:
			p.focus = profFocusIsland
		default:
			if !g.usernameLocked() {
				p.focus = profFocusName
			} else {
				p.focus = profFocusIsland
			}
		}
	}
	if consumeEscape() {
		switch {
		case p.confirm:
			p.confirm = false
		case p.focus != profFocusNone:
			p.focus = profFocusNone
		default:
			g.closeProfile()
		}
		return
	}

	if !isMouseJustPressed(ebiten.MouseButtonLeft) {
		return
	}
	L := g.profileLayout()
	mx, my := cursorPositionF()

	if p.confirm {
		switch {
		case L.confirmOK.has(mx, my):
			g.changeUsername()
		case L.confirmNo.has(mx, my), !L.confirmBox.has(mx, my):
			p.confirm = false
		}
		return
	}

	switch {
	case math.Hypot(mx-L.closeCX, my-L.closeCY) <= 22, !L.win.has(mx, my):
		g.closeProfile()
	case L.nameField.has(mx, my):
		if !g.usernameLocked() {
			p.focus = profFocusName
		}
	case L.nameBtn.has(mx, my):
		g.askUsername()
	case L.islField.has(mx, my):
		if g.islandWait() == "" {
			p.focus = profFocusIsland
		}
	case L.islBtn.has(mx, my):
		g.renameIsland()
	default:
		p.focus = profFocusNone
		if p.info != nil {
			if i := L.avatarCellAt(mx, my, p.scroll, len(p.info.Avatars)); i >= 0 {
				g.pickAvatar(p.info.Avatars[i])
			}
		}
	}
}

// ---------------------------------------------------------------------------
// Dessin

func (g *Game) drawProfileUI(screen *ebiten.Image) {
	p := &g.profile
	if !p.open || g.player == nil {
		return
	}
	captureOwner = true
	defer func() { captureOwner = false }()

	L := g.profileLayout()
	drawDimBackground(screen, 150)
	drawWindowFrame(screen, L.win.x, L.win.y, L.win.w, L.win.h, "Profil du capitaine")
	drawCloseButton(screen, L.closeCX, L.closeCY, 18)

	// --- Colonne de gauche : aperçu, pseudo, île.
	avatarID := g.player.Avatar
	if p.info != nil {
		avatarID = p.info.Avatar
	}
	drawAvatar(screen, avatarID, g.player.Username, L.avCX, L.avCY, L.avR, themeGold)
	tx := L.avCX + L.avR + 16
	tw := L.leftX + L.leftW - tx
	drawText(screen, ellipsize(g.player.Username, titleFace(26), tw), titleFace(26), tx, L.avCY-44, themeGold, alignLeft)
	drawText(screen, ellipsize(g.captainCardSubtitle(), bodyFace(14, false), tw), bodyFace(14, false), tx, L.avCY-8, themeText, alignLeft)
	if name := g.avatarName(avatarID); name != "" {
		drawText(screen, ellipsize("Avatar : "+name, bodyFace(12, false), tw), bodyFace(12, false), tx, L.avCY+16, themeMuted, alignLeft)
	}

	busy := p.busy
	// Pseudo.
	uiSubtitle(screen, "Pseudo", int(L.leftX), int(L.nameField.y-26))
	locked := g.usernameLocked()
	if !locked {
		registerTextField(textField{id: "profile-name", x: L.nameField.x, y: L.nameField.y, w: L.nameField.w, h: L.nameField.h,
			value: &p.name, focused: p.focus == profFocusName, label: "Nouveau pseudo"})
	}
	drawInputField(screen, L.nameField.x, L.nameField.y, L.nameField.w, L.nameField.h, p.name, "Nouveau pseudo", p.focus == profFocusName)
	kind := btnPrimary
	if locked || busy {
		kind = btnDisabled
	}
	drawButton(screen, L.nameBtn.x, L.nameBtn.y, L.nameBtn.w, L.nameBtn.h, "Changer", kind)
	note, noteClr := "Une seule fois : ensuite il est définitif.", color.Color(themeMuted)
	if locked {
		note, noteClr = "Pseudo définitif (déjà changé une fois).", themeGoldDim
	}
	drawText(screen, note, bodyFace(12, false), L.leftX, L.nameField.y+L.nameField.h+6, noteClr, alignLeft)

	// Nom de l'île.
	uiSubtitle(screen, "Nom de l'île", int(L.leftX), int(L.islField.y-26))
	wait := g.islandWait()
	if wait == "" {
		registerTextField(textField{id: "profile-island", x: L.islField.x, y: L.islField.y, w: L.islField.w, h: L.islField.h,
			value: &p.island, focused: p.focus == profFocusIsland, label: "Nouveau nom de l'île"})
	}
	drawInputField(screen, L.islField.x, L.islField.y, L.islField.w, L.islField.h, p.island, "Nouveau nom de l'île", p.focus == profFocusIsland)
	kind = btnPrimary
	if wait != "" || busy {
		kind = btnDisabled
	}
	drawButton(screen, L.islBtn.x, L.islBtn.y, L.islBtn.w, L.islBtn.h, "Renommer", kind)
	note, noteClr = "Un changement tous les 30 jours.", themeMuted
	if wait != "" {
		note, noteClr = "Prochain changement possible le "+wait+".", themeGoldDim
	}
	drawText(screen, note, bodyFace(12, false), L.leftX, L.islField.y+L.islField.h+6, noteClr, alignLeft)

	// Message (réussite / erreur).
	if p.msg != "" {
		clr := color.Color(themeGreen)
		if p.msgErr {
			clr = themeOrange
		}
		my := L.islField.y + L.islField.h + 36
		for i, ln := range wrapText(p.msg, bodyFace(13, true), L.leftW) {
			if i >= 3 {
				break
			}
			drawText(screen, ln, bodyFace(13, true), L.leftX, my+float64(i)*18, clr, alignLeft)
		}
	} else if busy {
		drawText(screen, "Envoi au serveur…", bodyFace(13, true), L.leftX, L.islField.y+L.islField.h+36, themeOrange, alignLeft)
	}

	// --- Colonne de droite : la grille des avatars.
	rx := L.leftX + L.leftW + 32
	uiSubtitle(screen, "Choisis ton avatar", int(rx), int(L.win.y+72))
	if p.info != nil {
		n := 0
		for _, a := range p.info.Avatars {
			if a.Unlocked {
				n++
			}
		}
		drawText(screen, fmt.Sprintf("%d / %d capitaines débloqués", n, len(p.info.Avatars)), bodyFace(12, false),
			L.win.x+L.win.w-28, L.win.y+72, themeMuted, alignRight)
	}
	g.drawAvatarGrid(screen, L)

	if p.confirm {
		g.drawUsernameConfirm(screen, L)
	}
}

func (g *Game) avatarName(id string) string {
	if g.profile.info == nil || id == "" {
		return ""
	}
	for _, a := range g.profile.info.Avatars {
		if a.TemplateID == id {
			return a.Name
		}
	}
	return ""
}

func (g *Game) drawAvatarGrid(screen *ebiten.Image, L profileLayout) {
	p := &g.profile
	gr := L.grid
	drawInset(screen, gr.x-8, gr.y-8, gr.w+16, gr.h+16)
	if p.info == nil {
		msg := "Chargement des capitaines…"
		if !p.loading && p.msgErr {
			msg = "Impossible de charger les avatars."
		}
		drawText(screen, msg, bodyFace(13, false), gr.x+gr.w/2, gr.y+gr.h/2-10, themeMuted, alignCenter)
		return
	}
	avs := p.info.Avatars
	rows := (len(avs) + L.cols - 1) / L.cols
	contentH := float64(rows) * L.cell
	scrollRegion(screen, &p.scroll, gr.x, gr.y, gr.w, gr.h, contentH)

	sub := screen.SubImage(image.Rect(int(gr.x), int(gr.y), int(gr.x+gr.w), int(gr.y+gr.h))).(*ebiten.Image)
	mx, my := cursorPositionF()
	hover := -1
	if !p.confirm {
		hover = L.avatarCellAt(mx, my, p.scroll, len(avs))
	}
	r := 34.0
	for i, a := range avs {
		col, row := i%L.cols, i/L.cols
		cx := gr.x + float64(col)*L.cell + L.cell/2
		cy := gr.y + float64(row)*L.cell - p.scroll + r + 6
		if cy+r+20 < gr.y || cy-r > gr.y+gr.h {
			continue
		}
		border := rarityColor(a.Rarity)
		selected := a.TemplateID == p.info.Avatar
		if selected {
			fillRoundRect(sub, cx-L.cell/2+3, cy-r-5, L.cell-6, L.cell-4, 12, color.NRGBA{224, 176, 74, 60})
		} else if i == hover {
			fillRoundRect(sub, cx-L.cell/2+3, cy-r-5, L.cell-6, L.cell-4, 12, color.NRGBA{255, 255, 255, 22})
		}
		drawAvatar(sub, a.TemplateID, a.Name, cx, cy, r, border)
		if !a.Unlocked {
			// Grisé + cadenas.
			vector.DrawFilledCircle(sub, float32(cx), float32(cy), float32(r), color.NRGBA{20, 12, 6, 170}, vecAA)
			drawIcon(sub, "lock", cx, cy, 24, themeMuted)
		}
		if selected {
			vector.StrokeCircle(sub, float32(cx), float32(cy), float32(r+3), 3, themeGold, vecAA)
		}
		clr := color.Color(themeText)
		if !a.Unlocked {
			clr = themeMuted
		}
		drawText(sub, ellipsize(a.Name, bodyFace(11, selected), L.cell-6), bodyFace(11, selected), cx, cy+r+4, clr, alignCenter)
	}
}

func (g *Game) drawUsernameConfirm(screen *ebiten.Image, L profileLayout) {
	b := L.confirmBox
	fillRoundRect(screen, L.win.x, L.win.y, L.win.w, L.win.h, 18, color.NRGBA{0, 0, 0, 120})
	drawThemePanel(screen, b.x, b.y, b.w, b.h, 16)
	drawText(screen, "Changer ton pseudo ?", titleFace(24), b.x+24, b.y+16, themeGold, alignLeft)
	f := bodyFace(14, false)
	y := b.y + 58
	drawText(screen, ellipsize("Nouveau pseudo : "+g.profile.name, bodyFace(15, true), b.w-48), bodyFace(15, true), b.x+24, y, themeText, alignLeft)
	y += 28
	drawText(screen, "C'est définitif : tu ne pourras plus le modifier.", f, b.x+24, y, themeOrange, alignLeft)
	y += 22
	drawText(screen, "Tu te connecteras ensuite avec ce nouveau pseudo.", f, b.x+24, y, themeMuted, alignLeft)
	drawButton(screen, L.confirmNo.x, L.confirmNo.y, L.confirmNo.w, L.confirmNo.h, "Annuler", btnSecondary)
	drawButton(screen, L.confirmOK.x, L.confirmOK.y, L.confirmOK.w, L.confirmOK.h, "Oui, c'est définitif", btnPrimary)
}
