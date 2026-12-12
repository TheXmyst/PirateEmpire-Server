//go:build !js && !android

package game

import "github.com/hajimehoshi/ebiten/v2"

// PC : renvoyer ebiten.Termination ferme la fenêtre proprement, comme la croix.
func quitSupported() bool { return true }
func quitApp() error      { return ebiten.Termination }
