package game

import (
	"image/color"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/TheXmyst/Sea-Dogs/client/internal/domain"
	"github.com/google/uuid"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
)

// updateChatInput handles toggle, typing, and sending chat messages.
// Local-only for now; messages stay client-side but shared across both views.
func (g *Game) updateChatInput() {
	if g.state == StateLogin {
		return
	}

	g.updateChatSlide()
	g.ui.ChatMinimized = false
	if g.profile.open {
		return // la fenêtre Profil a le clavier et le pointeur
	}

	if isMouseJustPressed(ebiten.MouseButtonLeft) {
		mx, my := cursorPosition()
		fx, fy := float64(mx), float64(my)
		px, py, pw, ph, bx, by, bw, bh := g.chatGeometry()
		bubble := hudRect{float64(bx), float64(by), float64(bw), float64(bh)}
		switch {
		case bubble.has(fx, fy) || (!g.ui.ShowChat && g.chatPreviewRect().has(fx, fy)):
			if g.ui.ShowChat {
				g.closeChat()
			} else {
				g.openChat()
			}
		case g.ui.ShowChat && g.chatCloseRect().has(fx, fy):
			g.closeChat()
		case g.ui.ShowChat && g.chatSendRect().has(fx, fy):
			g.sendChatInput()
		case g.ui.ShowChat && g.chatInputRect().has(fx, fy):
			// Tap / clic dans la zone de saisie : on écrit.
			g.ui.ChatInputFocus = true
			g.chatScroll = 0
		case g.ui.ShowChat && hudRect{float64(px), float64(py), float64(pw), float64(ph)}.has(fx, fy):
			// clic dans le chat : rien de plus
		default:
			if g.ui.ShowChat {
				g.ui.ChatInputFocus = false
			}
		}
	}

	// Mouse wheel scrolls chat history when open
	if g.ui.ShowChat && !g.ui.ChatMinimized {
		_, dy := wheelDelta()
		if dy != 0 {
			// Molette vers le haut (ou doigt qui descend) : on remonte dans
			// l'historique. chatScroll compte depuis le bas.
			g.chatScroll += int(dy * chatWheelLines)
			g.clampChatScroll(g.visibleChatLines())
			// If scrolled to the top, try to load older messages
			if dy > 0 {
				if g.chatScroll >= g.maxChatScroll(g.visibleChatLines())-1 {
					g.fetchOlderChat()
				}
			}
		}
	}

	// C ouvre / ferme le chat (sauf pendant qu'on écrit dedans).
	if !g.ui.ChatInputFocus && !g.mailTyping() && !g.ui.DevTechFocus && !g.socialTyping() && !g.shopTyping() &&
		isKeyJustPressed(ebiten.KeyC) {
		if g.ui.ShowChat {
			g.closeChat()
		} else {
			g.openChat()
		}
	}

	if !g.ui.ShowChat {
		return
	}
	g.ui.ChatInput = capChatInput(g.ui.ChatInput, g.chatInputLimit())

	// Focus chat with Enter when visible
	if isKeyJustPressed(ebiten.KeyEnter) {
		if g.ui.ChatInputFocus {
			g.sendChatInput()
		} else {
			g.ui.ChatInputFocus = true
		}
		return
	}

	// Blur chat with Escape
	if isKeyJustPressed(ebiten.KeyEscape) {
		g.ui.ChatInputFocus = false
		return
	}

	if !g.ui.ChatInputFocus {
		return
	}

	// Typing handling
	for _, r := range ebiten.AppendInputChars(nil) {
		g.ui.ChatInput += string(r)
	}
	g.ui.ChatInput = capChatInput(g.ui.ChatInput, g.chatInputLimit())

	// Backspace (single step)
	if isKeyJustPressed(ebiten.KeyBackspace) {
		if len(g.ui.ChatInput) > 0 {
			_, size := utf8.DecodeLastRuneInString(g.ui.ChatInput)
			g.ui.ChatInput = g.ui.ChatInput[:len(g.ui.ChatInput)-size]
		}
	}
}

func (g *Game) openChat() {
	g.ui.ShowChat = true
	g.ui.ChatMinimized = false
	g.ui.ChatInputFocus = false // n'entre pas en saisie (évite d'écrire le « c »)
	g.ui.ChatSlideTarget = 1
	g.chatScroll = 0
	g.chatUnread = 0
	g.chatPreviewUntil = time.Time{}
	g.ensureChatLoaded()
}

func (g *Game) closeChat() {
	g.ui.ShowChat = false
	g.ui.ChatInputFocus = false
	g.ui.ChatSlideTarget = 0
}

// sendChatInput envoie le message en cours de saisie.
func (g *Game) sendChatInput() {
	txt := strings.TrimSpace(g.ui.ChatInput)
	if txt != "" {
		// Auto-prefix with username: message
		prefix := "Moi"
		if g.player != nil {
			prefix = g.player.Username
		}
		lower := strings.ToLower(txt)
		expected := strings.ToLower(prefix + ":")
		if !strings.HasPrefix(lower, expected) {
			txt = prefix + ": " + txt
		}
		if g.api != nil {
			if sent, err := g.api.SendChat(txt); err != nil {
				g.addIncomingChat(domain.ChatMessage{ID: uuid.New(), Author: "Système", Text: "Envoi échoué : " + friendlyError(err), Timestamp: time.Now()})
			} else if sent != nil {
				// Même id que sur le serveur : le fil ne le rajoutera pas.
				g.addIncomingChat(*sent)
			} else {
				g.addIncomingChat(domain.ChatMessage{ID: uuid.New(), Author: prefix, Text: txt, Timestamp: time.Now()})
			}
		} else {
			// Pas d'API (mode déconnecté) : on l'affiche quand même localement.
			g.addIncomingChat(domain.ChatMessage{ID: uuid.New(), Author: prefix, Text: txt, Timestamp: time.Now()})
		}
	}
	g.ui.ChatInput = ""
	g.ui.ChatInputFocus = false
	g.chatScroll = 0
}

// noteNewChatMessage : un message d'un autre joueur vient d'arriver.
func (g *Game) noteNewChatMessage(m domain.ChatMessage) {
	if g.player != nil && strings.EqualFold(m.Author, g.player.Username) {
		return
	}
	if !g.ui.ShowChat {
		g.chatUnread++
		g.chatPreviewUntil = time.Now().Add(8 * time.Second)
	}
}

// chatParts sépare « Auteur: texte » en auteur et texte.
func chatParts(m domain.ChatMessage) (string, string) {
	t := m.Text
	if p := m.Author + ":"; strings.HasPrefix(strings.ToLower(t), strings.ToLower(p)) {
		t = strings.TrimSpace(t[len(p):])
	}
	return m.Author, t
}

const (
	chatPanelW    = 340.0
	chatBubbleR   = 32.0
	chatLineH     = 20.0
	chatHeaderH   = 44.0
	chatInputH    = 38.0
	chatPreviewMx = 260.0

	chatTextPad    = 14.0 // marge gauche et droite des messages
	chatTimeW      = 38.0 // place de l'heure « 15:04 »
	chatAuthorMaxW = 110.0
	chatAvatarW    = 24.0 // petit médaillon de l'avatar avant le pseudo
	chatWheelLines = 2    // lignes défilées par cran de molette
	chatServerMax  = 256  // limite du serveur, en octets, pseudo compris
)

// chatLine : une ligne affichée du chat. Un long message en donne plusieurs ;
// seule la première porte l'heure et le pseudo.
type chatLine struct {
	msg   int     // index dans g.chatMessages
	first bool    // première ligne du message
	textX float64 // décalage du texte depuis le bord gauche du panneau
	text  string
}

// chatLayoutKey : ce qui, en changeant, oblige à recouper les messages.
type chatLayoutKey struct {
	n             int
	firstID, last uuid.UUID
	firstT, lastT time.Time
}

func (g *Game) chatKey() chatLayoutKey {
	k := chatLayoutKey{n: len(g.chatMessages)}
	if k.n > 0 {
		a, b := g.chatMessages[0], g.chatMessages[k.n-1]
		k.firstID, k.last, k.firstT, k.lastT = a.ID, b.ID, a.Timestamp, b.Timestamp
	}
	return k
}

// chatLines : tous les messages coupés en lignes qui tiennent dans le
// panneau. Le résultat est gardé tant que la liste des messages ne change pas.
func (g *Game) chatLines() []chatLine {
	key := g.chatKey()
	if g.chatLayout != nil && g.chatLayoutKey == key {
		return g.chatLayout
	}
	fAuthor, fMsg := bodyFace(13, true), bodyFace(13, false)
	lines := make([]chatLine, 0, len(g.chatMessages))
	for i, msg := range g.chatMessages {
		author, body := chatParts(msg)
		x := chatTextPad + chatTimeW
		if msg.Avatar != "" {
			x += chatAvatarW
		}
		if msg.Vip {
			x += 17
		}
		x += textWidth(ellipsize(author, fAuthor, chatAuthorMaxW), fAuthor) + 6
		for j, t := range chatWrap(body, fMsg, chatPanelW-chatTextPad-x) {
			lines = append(lines, chatLine{msg: i, first: j == 0, textX: x, text: t})
		}
	}
	g.chatLayout, g.chatLayoutKey = lines, key
	return lines
}

// chatWrap coupe le texte aux espaces, et coupe aussi en plein milieu les
// mots trop longs pour une ligne (liens, « hahahaha… »).
func chatWrap(s string, face text.Face, maxW float64) []string {
	var out []string
	for _, l := range wrapText(s, face, maxW) {
		for textWidth(l, face) > maxW {
			r := []rune(l)
			n := 1
			for n < len(r) && textWidth(string(r[:n+1]), face) <= maxW {
				n++
			}
			out = append(out, string(r[:n]))
			l = string(r[n:])
		}
		out = append(out, l)
	}
	return out
}

// chatInputLimit : nombre d'octets qu'on peut taper, le serveur comptant
// aussi le « Pseudo: » ajouté devant.
func (g *Game) chatInputLimit() int {
	prefix := "Moi"
	if g.player != nil {
		prefix = g.player.Username
	}
	return chatServerMax - len(prefix) - 2
}

// capChatInput coupe la saisie à la limite, sans casser une lettre accentuée.
func capChatInput(s string, limit int) string {
	if limit < 0 {
		limit = 0
	}
	if len(s) <= limit {
		return s
	}
	s = s[:limit]
	for len(s) > 0 && !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}

// chatGeometry : le panneau du chat (x, y, largeur, hauteur) puis la bulle
// qui l'ouvre (carré autour du rond).
func (g *Game) chatGeometry() (x, y, width, height, tabX, tabY, tabW, tabH float32) {
	bx := hudMargin
	by := float64(g.screenHeight) - hudMargin - 2*chatBubbleR
	h := chatHeaderH + float64(g.visibleChatLines())*chatLineH + 10 + chatInputH + 12
	return float32(hudMargin), float32(by - 10 - h), float32(chatPanelW), float32(h),
		float32(bx), float32(by), float32(2 * chatBubbleR), float32(2 * chatBubbleR)
}

func (g *Game) chatPanelRect() hudRect {
	x, y, w, h, _, _, _, _ := g.chatGeometry()
	return hudRect{float64(x), float64(y), float64(w), float64(h)}
}

func (g *Game) chatCloseRect() hudRect {
	p := g.chatPanelRect()
	return hudRect{p.x + p.w - 44, p.y + 6, 36, 36}
}

func (g *Game) chatInputRect() hudRect {
	p := g.chatPanelRect()
	return hudRect{p.x + 10, p.y + p.h - chatInputH - 12, p.w - 20 - chatInputH - 8, chatInputH}
}

func (g *Game) chatSendRect() hudRect {
	in := g.chatInputRect()
	return hudRect{in.x + in.w + 8, in.y, chatInputH, chatInputH}
}

// chatPreviewRect : l'aperçu du dernier message, à côté de la bulle.
func (g *Game) chatPreviewRect() hudRect {
	if g.ui.ShowChat || len(g.chatMessages) == 0 || time.Now().After(g.chatPreviewUntil) {
		return hudRect{}
	}
	_, _, _, _, bx, by, bw, bh := g.chatGeometry()
	return hudRect{float64(bx+bw) + 10, float64(by+bh/2) - 18, chatPreviewMx, 36}
}

// chatHit : le point tombe-t-il sur le chat (bulle, aperçu ou panneau) ?
func (g *Game) chatHit(x, y float64) bool {
	if g.state == StateLogin {
		return false
	}
	_, _, _, _, bx, by, bw, bh := g.chatGeometry()
	if (hudRect{float64(bx), float64(by), float64(bw), float64(bh)}).has(x, y) {
		return true
	}
	if g.chatPreviewRect().has(x, y) {
		return true
	}
	return g.ui.ShowChat && g.chatPanelRect().has(x, y)
}

// DrawChat : la bulle du chat en bas à gauche, et le panneau quand il est ouvert.
func (g *Game) DrawChat(screen *ebiten.Image) {
	_, _, _, _, bx, by, bw, _ := g.chatGeometry()
	cx, cy := float64(bx+bw/2), float64(by+bw/2)
	mx, my := cursorPosition()
	hover := math.Hypot(float64(mx)-cx, float64(my)-cy) <= chatBubbleR
	drawRoundButton(screen, cx, cy, chatBubbleR, "chat", hover || g.ui.ShowChat)
	if g.ui.ShowChat {
		vector.StrokeCircle(screen, float32(cx), float32(cy), chatBubbleR, 2, themeGold, vecAA)
	}
	drawBadge(screen, cx+chatBubbleR-6, cy-chatBubbleR+6, g.chatUnread)

	if !g.ui.ShowChat {
		g.drawChatPreview(screen)
		return
	}

	p := g.chatPanelRect()
	drawThemePanel(screen, p.x, p.y, p.w, p.h, 16)
	drawText(screen, "Chat", titleFace(24), p.x+14, p.y+8, themeGold, alignLeft)
	if g.chatScroll > 0 {
		drawText(screen, "Historique", bodyFace(11, false), p.x+70, p.y+18, themeMuted, alignLeft)
	}
	cr := g.chatCloseRect()
	closeHover := cr.has(float64(mx), float64(my))
	drawRoundButton(screen, cr.x+cr.w/2, cr.y+cr.h/2, 16, "close", closeHover)

	// Messages (défilement à la molette ou au doigt), coupés en lignes.
	visibleLines := g.visibleChatLines()
	all := g.chatLines()
	start := len(all) - visibleLines - g.chatScroll
	if start < 0 {
		start = 0
	}
	end := start + visibleLines
	if end > len(all) {
		end = len(all)
	}
	if start > end {
		start = end
	}
	lines := all[start:end]
	// Les messages se collent en bas, au-dessus de la saisie.
	lineY := p.y + chatHeaderH + float64(visibleLines-len(lines))*chatLineH
	if len(lines) == 0 {
		drawText(screen, "Aucun message pour l'instant.", bodyFace(13, false), p.x+p.w/2, p.y+p.h/2-20, themeMuted, alignCenter)
	}
	fTime, fAuthor, fMsg := bodyFace(11, false), bodyFace(13, true), bodyFace(13, false)
	for i, ln := range lines {
		msg := g.chatMessages[ln.msg]
		// La première ligne visible d'un message coupé par le haut rappelle
		// quand même qui parle.
		if ln.first || i == 0 {
			x := p.x + chatTextPad
			if ln.first {
				drawText(screen, msg.Timestamp.Format("15:04"), fTime, x, lineY+3, themeMuted, alignLeft)
			}
			x += chatTimeW
			author, _ := chatParts(msg)
			authorClr := color.Color(themeGold)
			if author == "Système" {
				authorClr = themeOrange
			}
			if !ln.first {
				authorClr = themeGoldDim
			}
			if msg.Avatar != "" {
				drawAvatar(screen, msg.Avatar, author, x+11, lineY+9, 9, themeGoldDim)
				x += chatAvatarW
			}
			if msg.Vip {
				drawIcon(screen, "crown", x+7, lineY+8, 14, themeGold)
				x += 17
			}
			drawText(screen, ellipsize(author, fAuthor, chatAuthorMaxW), fAuthor, x, lineY, authorClr, alignLeft)
		}
		drawText(screen, ln.text, fMsg, p.x+ln.textX, lineY, themeText, alignLeft)
		lineY += chatLineH
	}

	// Zone de saisie + bouton envoyer
	in := g.chatInputRect()
	fillRoundRect(screen, in.x, in.y, in.w, in.h, 10, color.RGBA{0, 0, 0, 120})
	border := color.Color(themeGoldDim)
	if g.ui.ChatInputFocus {
		border = themeGold
	}
	strokeRoundRect(screen, in.x, in.y, in.w, in.h, 10, 1.5, border)
	registerTextField(textField{id: "chat", x: in.x, y: in.y, w: in.w, h: in.h,
		value: &g.ui.ChatInput, focused: g.ui.ChatInputFocus, label: "Message"})
	fIn := bodyFace(14, false)
	if g.ui.ChatInput == "" && !g.ui.ChatInputFocus {
		drawText(screen, "Écrire un message…", fIn, in.x+12, in.y+10, themeMuted, alignLeft)
	} else {
		// Compteur des caractères restants quand on approche de la limite.
		room := in.w - 28
		left := g.chatInputLimit() - len(g.ui.ChatInput)
		if left <= 40 {
			fC := bodyFace(11, true)
			lbl := strconv.Itoa(left)
			clr := color.Color(themeMuted)
			if left <= 10 {
				clr = themeOrange
			}
			cw := textWidth(lbl, fC)
			drawText(screen, lbl, fC, in.x+in.w-10-cw, in.y+12, clr, alignLeft)
			room -= cw + 8
		}
		shown := g.ui.ChatInput
		for textWidth(shown, fIn) > room && len(shown) > 0 {
			_, size := utf8.DecodeRuneInString(shown)
			shown = shown[size:]
		}
		drawText(screen, shown, fIn, in.x+12, in.y+10, themeText, alignLeft)
		if g.ui.ChatInputFocus && (g.ui.CaretTimer/30)%2 == 0 {
			cx := in.x + 13 + textWidth(shown, fIn)
			vector.StrokeLine(screen, float32(cx), float32(in.y+9), float32(cx), float32(in.y+in.h-9), 1.5, themeText, vecAA)
		}
	}
	sr := g.chatSendRect()
	sendHover := sr.has(float64(mx), float64(my))
	fillRoundRect(screen, sr.x, sr.y, sr.w, sr.h, 10, themeGold)
	if sendHover {
		fillRoundRect(screen, sr.x, sr.y, sr.w, sr.h, 10, color.NRGBA{255, 255, 255, 40})
	}
	drawIcon(screen, "send", sr.x+sr.w/2, sr.y+sr.h/2, 22, themeInk)
}

func (g *Game) drawChatPreview(screen *ebiten.Image) {
	r := g.chatPreviewRect()
	if r.w == 0 {
		return
	}
	author, body := chatParts(g.chatMessages[len(g.chatMessages)-1])
	fA, fB := bodyFace(13, true), bodyFace(13, false)
	author += " :"
	line := ellipsize(body, fB, r.w-24-textWidth(author, fA)-6)
	w := 24 + textWidth(author, fA) + 6 + textWidth(line, fB)
	fillRoundRect(screen, r.x, r.y, w, r.h, 12, color.RGBA{20, 13, 7, 190})
	drawText(screen, author, fA, r.x+12, r.y+9, themeGold, alignLeft)
	drawText(screen, line, fB, r.x+12+textWidth(author, fA)+6, r.y+9, themeText, alignLeft)
}

func (g *Game) updateChatSlide() {
	speed := 0.2
	delta := g.ui.ChatSlideTarget - g.ui.ChatSlideProgress
	if delta > 0.001 {
		g.ui.ChatSlideProgress += delta * speed
		if g.ui.ChatSlideProgress > 1 {
			g.ui.ChatSlideProgress = 1
		}
		return
	}
	if delta < -0.001 {
		g.ui.ChatSlideProgress += delta * speed
		if g.ui.ChatSlideProgress < 0 {
			g.ui.ChatSlideProgress = 0
		}
		return
	}
	g.ui.ChatSlideProgress = g.ui.ChatSlideTarget
}

// alpha creates a color.RGBA shortcut.
func alpha(r, gC, b, a uint8) color.RGBA {
	return color.RGBA{r, gC, b, a}
}

func (g *Game) clampChatScroll(visible int) {
	maxScroll := g.maxChatScroll(visible)
	if g.chatScroll < 0 {
		g.chatScroll = 0
	}
	if g.chatScroll > maxScroll {
		g.chatScroll = maxScroll
	}
}

func (g *Game) visibleChatLines() int {
	return 10
}
