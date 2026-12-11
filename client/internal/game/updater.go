//go:build !js && !android

package game

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/TheXmyst/Sea-Dogs/client/internal/client"
)

// Mises à jour automatiques du client PC (Windows).
//
// Au lancement, le jeu demande /version au serveur. Si la version publiée
// est différente de la sienne, la fenêtre « Mise à jour disponible »
// s'affiche. Le clic télécharge le nouveau .exe à côté de l'ancien, vérifie
// son empreinte SHA-256, prend la place de l'ancien et relance le jeu.

// versionPath : où le client PC demande la dernière version.
const versionPath = "/version"

// updateMandatory : sur PC, on peut répondre « Plus tard ».
const updateMandatory = false

// updatesEnabled : seulement les .exe Windows publiés (pas un build de dev).
var updatesEnabled = func() bool {
	return runtime.GOOS == "windows" && ClientVersion != "dev" && ClientVersion != ""
}

// PerformUpdate télécharge la nouvelle version, la vérifie, remplace le jeu
// et le relance. progress reçoit l'avancement (0 à 1) si la taille est connue.
func PerformUpdate(info UpdateInfo, progress func(float64)) error {
	// On télécharge un programme qui sera ensuite lancé : HTTPS obligatoire
	// (sauf serveur local), et l'empreinte doit correspondre.
	if err := client.CheckSecureURL(info.URL); err != nil {
		return fmt.Errorf("mise à jour refusée: %w", err)
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	dir := filepath.Dir(exe)
	newExe := filepath.Join(dir, "SeaDogs_update.exe.tmp")
	oldExe := exe + ".old"

	if err := downloadVerified(info, newExe, progress); err != nil {
		return err
	}

	// Windows interdit de supprimer un programme en cours, mais permet de le
	// renommer : l'ancien devient .old (effacé au prochain lancement).
	os.Remove(oldExe)
	if err := os.Rename(exe, oldExe); err != nil {
		os.Remove(newExe)
		return err
	}
	if err := os.Rename(newExe, exe); err != nil {
		os.Rename(oldExe, exe) // on remet l'ancien
		os.Remove(newExe)
		return err
	}

	cmd := exec.Command(exe)
	cmd.Dir, _ = os.Getwd()
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("mise à jour installée, relance le jeu à la main (%v)", err)
	}
	os.Exit(0)
	return nil
}

// CleanupOldUpdate efface l'ancien .exe laissé par la dernière mise à jour.
func CleanupOldUpdate() {
	if exe, err := os.Executable(); err == nil {
		if resolved, err := filepath.EvalSymlinks(exe); err == nil {
			exe = resolved
		}
		os.Remove(exe + ".old")
	}
}

// updateInstallerOpened : sert seulement sur Android.
var updateInstallerOpened bool
