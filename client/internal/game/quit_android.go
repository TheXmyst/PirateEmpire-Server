//go:build android

package game

// Appli Android : le Java ferme l'appli (et la retire des applis récentes).
func quitSupported() bool { return androidHost != nil }

func quitApp() error {
	if androidHost != nil {
		androidHost.QuitApp()
	}
	return nil
}
