//go:build js

package game

// Navigateur : une page ne peut pas fermer son propre onglet, pas de bouton.
func quitSupported() bool { return false }
func quitApp() error      { return nil }
