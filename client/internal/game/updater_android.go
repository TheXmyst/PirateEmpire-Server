//go:build android

package game

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/TheXmyst/Sea-Dogs/client/internal/client"
)

// Mises à jour automatiques de l'appli Android.
//
// Comme sur PC : au lancement, avant l'écran de connexion, le jeu demande
// /version?platform=android au serveur. Si une autre version est publiée, la
// fenêtre « Mise à jour disponible » s'affiche (sans « Plus tard » : on ne
// joue pas avec une vieille version). Le jeu télécharge le nouvel APK,
// vérifie son empreinte, puis ouvre l'installeur d'Android : le joueur
// appuie sur « Mettre à jour » et l'appli redémarre, données conservées.
//
// Android interdit à une appli installée hors Play Store de se remplacer
// sans cet appui de confirmation : c'est une sécurité du système.

const versionPath = "/version?platform=android"

// updateMandatory : sur Android, pas de bouton « Plus tard ».
const updateMandatory = true

// androidCacheDir : dossier temporaire de l'appli (donné par le Java).
var androidCacheDir string

// updatesEnabled : seulement les APK publiés (pas un build de dev).
var updatesEnabled = func() bool {
	return ClientVersion != "dev" && ClientVersion != "" && androidHost != nil
}

// updateInstallerOpened : l'installeur Android a été ouvert au moins une
// fois (la fenêtre explique alors quoi faire).
var updateInstallerOpened bool

// PerformUpdate télécharge l'APK, le vérifie et ouvre l'installeur.
func PerformUpdate(info UpdateInfo, progress func(float64)) error {
	if err := client.CheckSecureURL(info.URL); err != nil {
		return fmt.Errorf("mise à jour refusée: %w", err)
	}
	if androidHost == nil || androidCacheDir == "" {
		return errors.New("mise à jour impossible (appli mal lancée)")
	}
	dir := filepath.Join(androidCacheDir, "updates")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	apk := filepath.Join(dir, "SeaDogs.apk")
	// Déjà téléchargé et intact (le joueur a annulé l'installeur puis
	// réessaie) : pas besoin de tout retélécharger.
	if !fileHasSHA256(apk, info.SHA256) {
		if err := downloadVerified(info, apk, progress); err != nil {
			return err
		}
	}
	if progress != nil {
		progress(1)
	}
	if msg := androidHost.InstallAPK(apk); msg != "" {
		return errors.New(msg)
	}
	updateInstallerOpened = true
	return nil
}

// CleanupOldUpdate efface l'APK téléchargé la dernière fois (s'il reste).
func CleanupOldUpdate() {
	if androidCacheDir != "" {
		os.RemoveAll(filepath.Join(androidCacheDir, "updates"))
	}
}
