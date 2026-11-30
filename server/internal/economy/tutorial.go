package economy

import (
	"encoding/json"
	"fmt"
	"os"
	"sync"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/TheXmyst/Sea-Dogs/server/internal/logger"
)

// =====================================================================
// Tutoriel d'introduction (lot 2)
//
// configs/tutorial.json décrit les étapes, dans l'ordre. Comme pour les
// quêtes, l'avancement se calcule sur l'état réel du joueur : une étape ne
// peut pas être « ratée », et un joueur qui a déjà fait quelque chose passe
// l'étape tout de suite.
//
// Le serveur garde l'étape courante (players.tutorial_step) ; le client ne
// fait que dessiner la bulle du Quartier-maître et la cible qui brille.
// =====================================================================

// TutorialReward : récompense d'une étape. Ship : un navire offert, prêt à
// naviguer et rangé dans la Flotte 1.
type TutorialReward struct {
	QuestReward
	Ship string `json:"ship,omitempty"`
}

// Merge additionne deux récompenses (un seul navire offert au plus par type,
// le dernier non vide gagne : le tuto n'en offre qu'un).
func (r TutorialReward) Merge(o TutorialReward) TutorialReward {
	out := TutorialReward{QuestReward: r.QuestReward.Add(o.QuestReward), Ship: r.Ship}
	if o.Ship != "" {
		out.Ship = o.Ship
	}
	return out
}

// Empty : rien à donner.
func (r TutorialReward) Empty() bool {
	q := r.QuestReward
	return r.Ship == "" && q.Wood == 0 && q.Stone == 0 && q.Gold == 0 && q.Rum == 0 && q.Tickets == 0 && len(q.Items) == 0
}

// TutorialObjective : un objectif de quête, plus quelques types propres au tuto.
type TutorialObjective struct {
	QuestObjective
	Item string `json:"item,omitempty"`
}

// TutorialStep : une étape.
type TutorialStep struct {
	ID        string            `json:"id"`
	Phase     int               `json:"phase"`
	Text      string            `json:"text"`
	Targets   []string          `json:"targets"`
	Objective TutorialObjective `json:"objective"`
	Reward    TutorialReward    `json:"reward"`
}

// Manual : l'étape se valide d'un bouton (pas d'objectif de jeu).
func (s TutorialStep) Manual() bool { return s.Objective.Type == "manual" }

type tutorialFile struct {
	Guide string         `json:"guide"`
	Steps []TutorialStep `json:"steps"`
}

// Objectifs propres au tutoriel (les autres sont ceux des quêtes).
var tutorialObjectiveTypes = map[string]bool{
	"building_started": true, // building : chantier lancé ou déjà construit
	"quests_claimed":   true, // count quêtes réclamées
	"item_absent":      true, // item : l'objet n'est plus dans le Sac (coffre ouvert)
	"research_started": true, // une recherche en cours ou terminée
	"captain_assigned": true, // count capitaines affectés à un navire
	"fleets_home":      true, // aucune flotte en mer
	"manual":           true, // bouton « Terminer » du client
}

var (
	tutorialMu    sync.RWMutex
	tutorialSteps []TutorialStep
	tutorialGuide string
)

// LoadTutorialConfig lit configs/tutorial.json (après les objets : les
// récompenses sont vérifiées).
func LoadTutorialConfig(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("failed to read tutorial config: %w", err)
	}
	return LoadTutorialConfigData(data)
}

// LoadTutorialConfigData : comme LoadTutorialConfig, à partir du contenu.
func LoadTutorialConfigData(data []byte) error {
	var f tutorialFile
	if err := json.Unmarshal(data, &f); err != nil {
		return fmt.Errorf("failed to parse tutorial config: %w", err)
	}
	if len(f.Steps) == 0 {
		return fmt.Errorf("tutorial config: no steps")
	}
	seen := map[string]bool{}
	for _, s := range f.Steps {
		if s.ID == "" || seen[s.ID] {
			return fmt.Errorf("tutorial step: missing or duplicate id %q", s.ID)
		}
		seen[s.ID] = true
		o := s.Objective
		if !knownObjectiveTypes[o.Type] && !tutorialObjectiveTypes[o.Type] {
			return fmt.Errorf("tutorial step %q: unknown objective type %q", s.ID, o.Type)
		}
		if o.Type == "counter" && !knownQuestCounters[o.Counter] {
			return fmt.Errorf("tutorial step %q: unknown counter %q", s.ID, o.Counter)
		}
		for _, g := range s.Reward.Items {
			if _, ok := GetItemDef(g.Item); !ok {
				return fmt.Errorf("tutorial step %q: unknown item %q", s.ID, g.Item)
			}
		}
		if s.Reward.Ship != "" {
			if _, err := GetShipStats(s.Reward.Ship); err != nil {
				return fmt.Errorf("tutorial step %q: unknown ship %q", s.ID, s.Reward.Ship)
			}
		}
	}
	tutorialMu.Lock()
	tutorialSteps, tutorialGuide = f.Steps, f.Guide
	tutorialMu.Unlock()
	logger.Info("Tutorial: Config Loaded", "steps", len(f.Steps))
	return nil
}

// TutorialSteps renvoie les étapes (copie).
func TutorialSteps() []TutorialStep {
	tutorialMu.RLock()
	defer tutorialMu.RUnlock()
	return append([]TutorialStep(nil), tutorialSteps...)
}

// TutorialGuide : le nom du guide affiché dans la bulle.
func TutorialGuide() string {
	tutorialMu.RLock()
	defer tutorialMu.RUnlock()
	return tutorialGuide
}

// TutorialPlayerState : l'état des quêtes plus ce que seul le tuto regarde.
type TutorialPlayerState struct {
	*QuestPlayerState
	Items       map[string]int
	Researching string
}

// TutorialStepDone : l'objectif de l'étape est-il atteint ?
func TutorialStepDone(s TutorialStep, st *TutorialPlayerState) bool {
	o := s.Objective
	count := o.Count
	if count <= 0 {
		count = 1
	}
	switch o.Type {
	case "manual":
		return false
	case "building_started":
		for _, b := range st.Buildings {
			if b.Type == o.Building && (b.Level >= 1 || b.Constructing) {
				return true
			}
		}
		return false
	case "quests_claimed":
		return len(st.Claimed) >= count
	case "item_absent":
		return st.Items[o.Item] <= 0
	case "research_started":
		return st.Researching != "" || len(st.Techs) > 0
	case "captain_assigned":
		n := 0
		for _, c := range st.Captains {
			if c.AssignedShipID != nil {
				n++
			}
		}
		return n >= count
	case "fleets_home":
		for _, f := range st.Fleets {
			if !fleetAtHome(f) {
				return false
			}
		}
		return true
	}
	return QuestDone(QuestDef{Objective: o.QuestObjective}, st.QuestPlayerState)
}

// fleetAtHome : la flotte n'est ni en route ni arrêtée en pleine mer (une
// flotte postée sur un gisement compte comme rentrée), ou n'a plus de navire
// à flot.
func fleetAtHome(f domain.Fleet) bool {
	switch f.State {
	case "", domain.FleetStateIdle, domain.FleetStateStationed:
		return true
	}
	afloat := 0
	for _, sh := range f.Ships {
		if shipFinished(sh) {
			afloat++
		}
	}
	return afloat == 0
}

// TutorialAdvance fait avancer le tuto depuis l'étape step (index à partir
// de 0) tant que les objectifs sont atteints. Renvoie la nouvelle étape et
// les étapes passées (dans l'ordre). step == len(steps) : tuto terminé.
func TutorialAdvance(step int, st *TutorialPlayerState) (int, []TutorialStep) {
	steps := TutorialSteps()
	var passed []TutorialStep
	for step >= 0 && step < len(steps) && TutorialStepDone(steps[step], st) {
		passed = append(passed, steps[step])
		step++
	}
	return step, passed
}
