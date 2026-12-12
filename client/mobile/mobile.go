//go:build android

// Package mobile : le point d'entrée de l'appli Android.
//
// ebitenmobile (l'outil officiel d'Ebiten) transforme ce paquet en
// bibliothèque Android (seadogs.aar). Le projet Android (client/android)
// l'utilise : la classe Java com.seadogs.mobile.Mobile contient les
// fonctions ci-dessous, et com.seadogs.mobile.EbitenView affiche le jeu.
//
// Compilation : voir client/android/build.sh.
package mobile

import (
	"sync"

	"github.com/TheXmyst/Sea-Dogs/client/internal/game"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/mobile"
)

// Host : ce que l'appli Java fait pour le jeu (clavier, installeur).
// Voir game.AndroidHost pour le détail de chaque fonction.
type Host interface {
	ShowKeyboard(label, value string, password, numeric, hasNext bool)
	SetKeyboardText(value string)
	HideKeyboard()
	InstallAPK(path string) string
	InitPush(apiKey, appID, projectID, senderID string)
	NotificationsAllowed() bool
	RequestNotificationPermission()
	QuitApp()
}

var (
	mu      sync.Mutex
	started bool
)

// Start est appelé par l'appli au démarrage (MainActivity.onCreate), avant
// que le jeu ne tourne : il donne l'hôte Java et les dossiers de l'appli.
func Start(host Host, filesDir, cacheDir string) {
	mu.Lock()
	defer mu.Unlock()
	game.SetAndroidHost(host, filesDir, cacheDir)
	started = true
}

// Version : version du jeu (affichée par l'appli en cas d'erreur).
func Version() string { return game.ClientVersion }

// KeyboardText, KeyboardEnter, KeyboardClosed, Back : messages de l'appli
// vers le jeu (texte tapé, touche Entrée, barre fermée, bouton retour).
func KeyboardText(v string) { game.AndroidKeyboardText(v) }
func KeyboardEnter()        { game.AndroidKeyboardEnter() }
func KeyboardClosed()       { game.AndroidKeyboardClosed() }
func Back()                 { game.AndroidBack() }

// PushToken : jeton Firebase du téléphone (notifications), donné par l'appli.
func PushToken(token string) { game.AndroidPushToken(token) }

// lazyGame : le vrai jeu n'est créé qu'à la première image, une fois que
// Start a donné les dossiers de l'appli (sinon la session mémorisée et les
// réglages ne seraient pas retrouvés).
type lazyGame struct {
	g            *game.Game
	lastW, lastH int
}

func (l *lazyGame) ready() bool {
	if l.g != nil {
		return true
	}
	mu.Lock()
	ok := started
	mu.Unlock()
	if ok {
		l.g = game.NewGame()
	}
	return l.g != nil
}

func (l *lazyGame) Update() error {
	if !l.ready() {
		return nil
	}
	return l.g.Update()
}

func (l *lazyGame) Draw(screen *ebiten.Image) {
	if l.g == nil {
		return // écran noir pendant la fraction de seconde du démarrage
	}
	l.g.Draw(screen)
}

func (l *lazyGame) Layout(w, h int) (int, int) {
	// Au tout premier instant, Android peut annoncer un écran de taille 0
	// (vue pas encore placée) ou infinie (densité d'écran inconnue) : Ebiten
	// planterait en créant l'image de l'écran. On garde alors la dernière vraie taille (ou 1280x720).
	if w <= 0 || h <= 0 || w > 100000 || h > 100000 {
		if l.lastW > 0 && l.lastH > 0 {
			return l.lastW, l.lastH
		}
		return 1280, 720
	}
	if l.g == nil {
		return w, h
	}
	lw, lh := l.g.Layout(w, h)
	if lw <= 0 || lh <= 0 {
		lw, lh = w, h
	}
	l.lastW, l.lastH = lw, lh
	return lw, lh
}

func init() {
	mobile.SetGame(&lazyGame{})
}
