package economy

import (
	"sort"
	"testing"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
)

// TestPrerequisitesReachable rejoue toute la progression sans limite de
// ressources : chaque tour, on fait toutes les recherches permises, on monte
// chaque bâtiment d'un niveau si CheckPrerequisites l'accepte, et l'HdV en
// dernier. Le joueur construit tout le plus tôt possible (Entrepôt dès
// l'HdV 1 compris), le pire cas pour la règle « HdV N = tous à N-1 ».
// Si un prérequis crée une boucle (ex. Mine d'Or 4 -> HdV 5 -> Mine d'Or 4),
// la progression s'arrête avant l'HdV 30 et le test échoue.
func TestPrerequisitesReachable(t *testing.T) {
	if err := LoadConfig("../../configs/buildings.json"); err != nil {
		t.Fatal(err)
	}
	if err := LoadTechConfig("../../configs/tech.json"); err != nil {
		t.Fatal(err)
	}

	techMu.RLock()
	techs := make([]Technology, 0, len(techMap))
	for _, tc := range techMap {
		techs = append(techs, tc)
	}
	techMu.RUnlock()

	mu.RLock()
	types := make([]string, 0, len(config.Buildings))
	for name := range config.Buildings {
		types = append(types, name)
	}
	mu.RUnlock()
	sort.Strings(types)

	// Chaque prérequis de techno doit viser une techno qui existe.
	for _, name := range types {
		cfg, _ := GetBuildingConfig(name)
		for _, r := range cfg.Prerequisites {
			if r.ReqTech != "" {
				if _, err := GetTech(r.ReqTech); err != nil {
					t.Errorf("%s niveau %d : techno inconnue %q", name, r.Level, r.ReqTech)
				}
			}
		}
	}

	player := &domain.Player{UnlockedTechs: []string{}, Islands: []domain.Island{{}}}
	levelOf := func(name string) int {
		for _, b := range player.Islands[0].Buildings {
			if b.Type == name {
				return b.Level
			}
		}
		return 0
	}
	setLevel := func(name string, lvl int) {
		for i, b := range player.Islands[0].Buildings {
			if b.Type == name {
				player.Islands[0].Buildings[i].Level = lvl
				return
			}
		}
		player.Islands[0].Buildings = append(player.Islands[0].Buildings, domain.Building{Type: name, Level: lvl})
	}
	unlocked := map[string]bool{}

	for changed := true; changed; {
		changed = false
		for _, tc := range techs {
			if !unlocked[tc.ID] && levelOf("Hôtel de Ville") >= tc.ReqTH && levelOf("Académie") >= tc.ReqAcad {
				unlocked[tc.ID] = true
				player.UnlockedTechs = append(player.UnlockedTechs, tc.ID)
				changed = true
			}
		}
		for _, name := range types {
			if name == "Hôtel de Ville" {
				continue
			}
			cfg, _ := GetBuildingConfig(name)
			next := levelOf(name) + 1
			if next <= len(cfg.Levels) && CheckPrerequisites(player, name, next) == nil {
				setLevel(name, next)
				changed = true
			}
		}
		if !changed {
			next := levelOf("Hôtel de Ville") + 1
			if next <= 30 && CheckPrerequisites(player, "Hôtel de Ville", next) == nil {
				setLevel("Hôtel de Ville", next)
				changed = true
			}
		}
	}

	if th := levelOf("Hôtel de Ville"); th < 30 {
		for _, name := range types {
			cfg, _ := GetBuildingConfig(name)
			next := levelOf(name) + 1
			if next <= len(cfg.Levels) {
				t.Logf("%s bloqué au niveau %d : %v", name, next-1, CheckPrerequisites(player, name, next))
			}
		}
		t.Fatalf("progression bloquée à l'HdV %d : un prérequis crée une boucle", th)
	}
	for _, name := range types {
		cfg, _ := GetBuildingConfig(name)
		if lvl := levelOf(name); lvl != len(cfg.Levels) {
			t.Errorf("%s bloqué au niveau %d sur %d", name, lvl, len(cfg.Levels))
		}
	}
	if len(unlocked) != len(techs) {
		t.Errorf("%d recherches sur %d atteignables", len(unlocked), len(techs))
	}
}
