//go:build android

package game

import (
	"sync"

	"github.com/hajimehoshi/ebiten/v2"
)

// android_host.go : le lien entre le jeu (Go) et l'appli Android (Java).
//
// L'appli Android (client/android) est une petite coquille Java qui affiche
// le jeu. Certaines choses ne peuvent se faire qu'en Java : ouvrir le
// clavier du téléphone, lancer l'installeur d'une mise à jour. Le Java
// donne donc au jeu un « hôte » (AndroidHost) que le jeu appelle, et le
// Java prévient le jeu de ce qui se passe (texte tapé, bouton retour...)
// avec les fonctions Android... ci-dessous.

// AndroidHost : ce que le Java sait faire pour le jeu.
type AndroidHost interface {
	// ShowKeyboard affiche la barre de saisie en haut de l'écran et ouvre
	// le clavier du téléphone. hasNext : la touche Entrée passe au champ
	// suivant (pseudo -> mot de passe) au lieu de valider.
	ShowKeyboard(label, value string, password, numeric, hasNext bool)
	// SetKeyboardText remplace le texte de la barre (le jeu l'a changé).
	SetKeyboardText(value string)
	// HideKeyboard ferme la barre et le clavier.
	HideKeyboard()
	// InstallAPK ouvre l'installeur Android sur le fichier téléchargé.
	// Renvoie "" si l'installeur s'est ouvert, sinon un message pour le
	// joueur (par exemple : autorisation à donner).
	InstallAPK(path string) string
	// InitPush démarre Firebase avec la configuration du serveur, puis
	// donne le jeton du téléphone au jeu (AndroidPushToken).
	InitPush(apiKey, appID, projectID, senderID string)
	// NotificationsAllowed : le joueur a-t-il autorisé les notifications ?
	NotificationsAllowed() bool
	// RequestNotificationPermission : demande d'Android 13+ (ou, si le
	// joueur a déjà refusé, ouvre les réglages de notifications de l'appli).
	RequestNotificationPermission()
	// QuitApp ferme l'appli (bouton « Quitter le jeu » des Réglages).
	QuitApp()
}

var androidHost AndroidHost

// SetAndroidHost est appelé par l'appli au démarrage, avant que le jeu ne
// démarre : filesDir = dossier privé de l'appli (sauvegardes du joueur),
// cacheDir = dossier temporaire (téléchargement des mises à jour).
func SetAndroidHost(h AndroidHost, filesDir, cacheDir string) {
	androidHost = h
	userDataDir = filesDir
	androidCacheDir = cacheDir
}

// Les messages du Java arrivent sur un autre fil d'exécution que le jeu :
// on les range ici, et syncSoftKeyboard les applique au début de l'Update.
var androidEvents struct {
	sync.Mutex
	text    string
	hasText bool
	enter   bool
	closed  bool
	back    bool
}

// AndroidKeyboardText : le joueur a modifié le texte de la barre.
func AndroidKeyboardText(v string) {
	androidEvents.Lock()
	androidEvents.text, androidEvents.hasText = v, true
	androidEvents.Unlock()
}

// AndroidKeyboardEnter : touche Entrée (ou « Suivant ») du clavier.
func AndroidKeyboardEnter() {
	androidEvents.Lock()
	androidEvents.enter = true
	androidEvents.Unlock()
}

// AndroidKeyboardClosed : le joueur a fermé la barre (bouton OK).
func AndroidKeyboardClosed() {
	androidEvents.Lock()
	androidEvents.closed = true
	androidEvents.Unlock()
}

// AndroidBack : bouton (ou geste) retour d'Android = touche Échap, qui
// ferme la fenêtre ouverte.
func AndroidBack() {
	androidEvents.Lock()
	androidEvents.back = true
	androidEvents.Unlock()
}

// État du clavier côté jeu (même logique que softkeyboard_js.go).
var kbd struct {
	active   bool
	id       string
	lastHost string // dernier texte connu de la barre Java
	frames   int
}

func openKeyboard(f textField) {
	if androidHost == nil {
		return
	}
	kbd.active = true
	kbd.id = f.id
	kbd.frames = 0
	v := ""
	if f.value != nil {
		v = *f.value
	}
	kbd.lastHost = v
	androidHost.ShowKeyboard(f.label, v, f.password, f.numeric, f.next != "")
}

func closeKeyboard() {
	if !kbd.active {
		return
	}
	kbd.active = false
	if androidHost != nil {
		androidHost.HideKeyboard()
	}
}

// applyHostText recopie le texte tapé dans le champ du jeu, ou l'inverse
// si c'est le jeu qui a changé le champ (ex. chat vidé après envoi).
func applyHostText(text string, hasText bool) {
	f, ok := textFieldByID(kbd.id)
	if !ok || f.value == nil {
		return
	}
	if hasText && text != kbd.lastHost {
		*f.value = text
		kbd.lastHost = text
		if f.onChange != nil {
			f.onChange(text)
		}
		return
	}
	if *f.value != kbd.lastHost && androidHost != nil {
		kbd.lastHost = *f.value
		androidHost.SetKeyboardText(*f.value)
	}
}

// syncSoftKeyboard est appelé au début de chaque Update.
func syncSoftKeyboard(g *Game) {
	androidEvents.Lock()
	ev := androidEvents
	androidEvents.text, androidEvents.hasText = "", false
	androidEvents.enter, androidEvents.closed, androidEvents.back = false, false, false
	androidEvents.Unlock()

	if ev.back {
		if kbd.active {
			closeKeyboard()
		} else {
			pressVirtualKey(ebiten.KeyEscape)
		}
	}

	// Un doigt qui touche un champ de texte ouvre le clavier.
	if pointer.justPressed && pointer.usingTouch {
		if f, ok := textFieldAt(float64(pointer.x), float64(pointer.y)); ok {
			openKeyboard(f)
		} else if kbd.active {
			closeKeyboard()
		}
	}

	if !kbd.active {
		return
	}
	applyHostText(ev.text, ev.hasText)

	if ev.enter {
		if cur, ok := textFieldByID(kbd.id); ok && cur.next != "" {
			if next, ok := textFieldByID(cur.next); ok {
				pressVirtualKey(ebiten.KeyTab)
				openKeyboard(next)
				return
			}
		}
		pressVirtualKey(ebiten.KeyEnter)
		closeKeyboard()
		return
	}
	if ev.closed {
		kbd.active = false // la barre est déjà fermée côté Java
		return
	}
	// Le champ a disparu (fenêtre fermée) : on range le clavier.
	kbd.frames++
	if kbd.frames > 20 {
		if f, ok := textFieldByID(kbd.id); !ok || !f.focused {
			closeKeyboard()
		}
	}
}

// Sur Android, le jeu est toujours en plein écran.
func fullscreenAvailable() bool { return false }

func isFullscreenNow() bool { return true }

// showFPS : compteur d'images, seulement dans l'appli de test (SEADOGS_TEST).
func showFPS() bool { return ClientVersion == "dev" }

func audioMuted() bool { return false }

func browserDiag() string { return "" }
