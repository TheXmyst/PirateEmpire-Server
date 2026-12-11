//go:build !js && !android

package game

import "github.com/hajimehoshi/ebiten/v2"

// Sur PC il y a un vrai clavier : rien à faire.

func syncSoftKeyboard(g *Game) {}

func fullscreenAvailable() bool { return true }

func isFullscreenNow() bool { return ebiten.IsFullscreen() }

func showFPS() bool { return false }

func audioMuted() bool { return false }

func browserDiag() string { return "" }
