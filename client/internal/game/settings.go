package game

import (
	"encoding/json"
	"math"

	"github.com/hajimehoshi/ebiten/v2"
)

// settings.go : les réglages du joueur (roue crantée en haut à droite).
//   - luminosité de tout l'écran ;
//   - volume de la musique (île et mer) ;
//   - taille et police de tous les textes du jeu ;
//   - qualité graphique de la mer (voir sea_quality.go).
// Ils sont gardés sur l'appareil (fichier settings.json à côté du jeu sur PC,
// stockage du navigateur sur la version web) : on ne veut pas forcément la
// même chose sur un téléphone et sur un grand écran.
// La fenêtre elle-même est dans settings_ui.go.

const settingsFile = "settings.json"

// Polices proposées pour les textes.
const (
	fontInter    = "inter"    // Classique (celle du jeu)
	fontAtkinson = "atkinson" // Très lisible (Atkinson Hyperlegible)
	fontDyslexic = "dyslexic" // Dyslexie (OpenDyslexic)
)

// Tailles de texte proposées (1 = normal).
var textScaleChoices = []struct {
	label string
	scale float64
}{
	{"Petit", 0.9},
	{"Normal", 1.0},
	{"Grand", 1.15},
	{"Très grand", 1.3},
}

// Tailles de l'interface proposées (multiplie la taille automatique, choisie
// selon l'écran : voir autoUIScale).
var uiScaleChoices = []struct {
	label string
	scale float64
}{
	{"90 %", 0.9},
	{"Auto", 1.0},
	{"120 %", 1.2},
	{"140 %", 1.4},
}

// Qualité graphique de la mer.
const (
	qualityAuto = "auto" // Haute, puis allégée toute seule si le jeu rame
	qualityHigh = "high" // tous les effets
	qualityEco  = "eco"  // effets réduits (appareils modestes)
)

var qualityChoices = []struct {
	id, label string
}{
	{qualityAuto, "Auto"},
	{qualityHigh, "Haute"},
	{qualityEco, "Économie"},
}

var fontChoices = []struct {
	id, label string
}{
	{fontInter, "Classique"},
	{fontAtkinson, "Très lisible"},
	{fontDyslexic, "Dyslexie"},
}

type gameSettings struct {
	Brightness   float64 `json:"brightness"`     // 0.5 à 1.5 (1 = normal)
	Music        float64 `json:"music"`          // 0 à 1
	Muted        bool    `json:"muted"`          // son coupé
	UIScale      float64 `json:"ui_scale"`       // voir uiScaleChoices
	TextScale    float64 `json:"text_scale"`     // voir textScaleChoices
	Font         string  `json:"font"`           // voir fontChoices
	PirateTitles bool    `json:"pirate_titles"`  // titres en police pirate
	Quality      string  `json:"quality"`        // voir qualityChoices
	LowRes       bool    `json:"low_res"`        // mer dessinée à 75 % puis agrandie
	NoCombatAnim bool    `json:"no_combat_anim"` // résultat direct, sans le combat animé
	NotifAsked   bool    `json:"notif_asked"`    // fenêtre « Activer les notifications ? » déjà montrée
}

func defaultSettings() gameSettings {
	return gameSettings{
		Brightness:   1,
		Music:        1,
		UIScale:      1,
		TextScale:    1,
		Font:         fontInter,
		PirateTitles: true,
		Quality:      qualityAuto,
	}
}

// settings : les réglages en cours (lus au démarrage).
var settings = defaultSettings()

// clamp remet les valeurs dans les bornes (vieux fichier, fichier modifié à
// la main...).
func (s *gameSettings) clamp() {
	d := defaultSettings()
	if s.Brightness < 0.5 || s.Brightness > 1.5 || math.IsNaN(s.Brightness) {
		s.Brightness = d.Brightness
	}
	if s.Music < 0 || s.Music > 1 || math.IsNaN(s.Music) {
		s.Music = d.Music
	}
	ok := false
	for _, c := range uiScaleChoices {
		if math.Abs(c.scale-s.UIScale) < 0.001 {
			s.UIScale, ok = c.scale, true
		}
	}
	if !ok {
		s.UIScale = d.UIScale
	}
	ok = false
	for _, c := range textScaleChoices {
		if math.Abs(c.scale-s.TextScale) < 0.001 {
			s.TextScale, ok = c.scale, true
		}
	}
	if !ok {
		s.TextScale = d.TextScale
	}
	ok = false
	for _, c := range fontChoices {
		if c.id == s.Font {
			ok = true
		}
	}
	if !ok {
		s.Font = d.Font
	}
	ok = false
	for _, c := range qualityChoices {
		if c.id == s.Quality {
			ok = true
		}
	}
	if !ok {
		s.Quality = d.Quality
	}
}

// loadSettings lit les réglages gardés sur l'appareil.
func loadSettings() {
	s := defaultSettings()
	if data, err := readUserFile(settingsFile); err == nil {
		// Les champs absents gardent leur valeur par défaut.
		_ = json.Unmarshal(data, &s)
	}
	s.clamp()
	settings = s
	resetFaceCache()
}

// saveSettings garde les réglages sur l'appareil.
func saveSettings() {
	data, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return
	}
	_ = writeUserFile(settingsFile, data)
}

// musicVolume : volume à appliquer à la musique (0 à 1).
func musicVolume() float64 {
	if settings.Muted {
		return 0
	}
	return settings.Music
}

// ---------------------------------------------------------------------------
// Luminosité : appliquée sur l'image finale, après tout le reste.
//   - plus sombre : voile noir (l'écran est multiplié par la valeur) ;
//   - plus clair : l'écran est multiplié par la valeur (couleurs plus
//     vives, sans voile blanc qui délave).
// Une seule forme plein écran par image : ça ne coûte presque rien.

var (
	// brightenBlend : résultat = écran + écran x source (source = valeur-1).
	brightenBlend = ebiten.Blend{
		BlendFactorSourceRGB:        ebiten.BlendFactorDestinationColor,
		BlendFactorSourceAlpha:      ebiten.BlendFactorZero,
		BlendFactorDestinationRGB:   ebiten.BlendFactorOne,
		BlendFactorDestinationAlpha: ebiten.BlendFactorOne,
		BlendOperationRGB:           ebiten.BlendOperationAdd,
		BlendOperationAlpha:         ebiten.BlendOperationAdd,
	}
)

func drawBrightness(screen *ebiten.Image) {
	b := settings.Brightness
	if math.Abs(b-1) < 0.01 {
		return
	}
	sz := screen.Bounds()
	op := &ebiten.DrawImageOptions{}
	op.GeoM.Scale(float64(sz.Dx()), float64(sz.Dy()))
	if b < 1 {
		// Voile noir d'opacité 1-b.
		op.ColorScale.Scale(0, 0, 0, float32(1-b))
	} else {
		v := float32(b - 1)
		op.ColorScale.Scale(v, v, v, 1)
		op.Blend = brightenBlend
	}
	screen.DrawImage(whiteSrc(), op)
}

// lineH : écart entre deux lignes d'un texte sur plusieurs lignes, agrandi
// avec la taille du texte choisie (px = écart en taille normale).
func lineH(px float64) float64 { return px * settings.TextScale }

// titleLineH : pareil pour les titres (qui grossissent deux fois moins).
func titleLineH(px float64) float64 { return px * (1 + (settings.TextScale-1)/2) }
