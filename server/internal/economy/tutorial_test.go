package economy

import (
	"testing"

	"github.com/TheXmyst/Sea-Dogs/server/internal/domain"
	"github.com/google/uuid"
)

func loadTutorialTestConfig(t *testing.T) {
	t.Helper()
	loadQuestTestConfig(t)
	if err := LoadShipConfig("../../configs/ships.json"); err != nil {
		t.Fatal(err)
	}
	if err := LoadTutorialConfig("../../configs/tutorial.json"); err != nil {
		t.Fatal(err)
	}
}

func newTutorialState() *TutorialPlayerState {
	return &TutorialPlayerState{QuestPlayerState: newQuestState(), Items: map[string]int{"chest_welcome": 1}}
}

func TestTutorialConfig(t *testing.T) {
	loadTutorialTestConfig(t)
	steps := TutorialSteps()
	if len(steps) < 15 {
		t.Fatalf("%d étapes seulement", len(steps))
	}
	last := steps[len(steps)-1]
	if !last.Manual() || last.Reward.Tickets != 1 {
		t.Errorf("la dernière étape se valide d'un bouton et donne un ticket : %+v", last)
	}
	ships := 0
	for _, s := range steps {
		if s.Text == "" || s.Phase < 1 || s.Phase > 2 {
			t.Errorf("étape %s : texte ou phase manquant", s.ID)
		}
		if s.Reward.Ship != "" {
			ships++
		}
	}
	if ships != 1 {
		t.Errorf("un seul navire offert attendu, obtenu %d", ships)
	}
	if TutorialGuide() != "Quartier-maître Barnaby" {
		t.Errorf("guide : %q", TutorialGuide())
	}
	if err := LoadTutorialConfigData([]byte(`{"steps":[{"id":"a","phase":1,"text":"x","objective":{"type":"nope"}}]}`)); err == nil {
		t.Error("un objectif inconnu doit être refusé")
	}
	loadTutorialTestConfig(t)
}

func TestTutorialAdvance(t *testing.T) {
	loadTutorialTestConfig(t)
	st := newTutorialState()

	// Nouveau joueur : rien de fait, on reste à la première étape.
	if i, passed := TutorialAdvance(0, st); i != 0 || len(passed) != 0 {
		t.Fatalf("nouveau joueur : étape %d, %d passées", i, len(passed))
	}
	// HdV en chantier : l'étape 1 passe, l'étape 2 (HdV 1 terminé) attend.
	st.Buildings = []domain.Building{{Type: "Hôtel de Ville", Level: 0, Constructing: true}}
	if i, passed := TutorialAdvance(0, st); i != 1 || len(passed) != 1 || passed[0].ID != "hdv_build" {
		t.Fatalf("HdV en chantier : étape %d, %v", i, passed)
	}
	// HdV 1 + Scierie 1 + une quête réclamée : plusieurs étapes d'un coup.
	st.Buildings = []domain.Building{{Type: "Hôtel de Ville", Level: 1}, {Type: "Scierie", Level: 1}}
	st.Claimed["story_first_building"] = true
	i, passed := TutorialAdvance(1, st)
	if got := TutorialSteps()[i].ID; got != "gold_mine" || len(passed) != 3 {
		t.Fatalf("attendu l'étape Mine d'Or après 3 étapes, obtenu %s (%d)", got, len(passed))
	}
	// Coffre de bienvenue : l'étape passe dès qu'il n'est plus dans le Sac.
	chest := stepByID(t, "welcome_chest")
	if TutorialStepDone(chest, st) {
		t.Error("le coffre n'est pas encore ouvert")
	}
	st.Items["chest_welcome"] = 0
	if !TutorialStepDone(chest, st) {
		t.Error("coffre ouvert : l'étape doit passer")
	}
	// Recherche lancée (pas encore terminée).
	st.Researching = "log_build_1"
	if !TutorialStepDone(stepByID(t, "research"), st) {
		t.Error("une recherche en cours valide l'étape")
	}
	// La dernière étape ne passe jamais toute seule.
	if TutorialStepDone(stepByID(t, "end"), st) {
		t.Error("l'étape finale attend le bouton")
	}
}

func TestTutorialFleetsHome(t *testing.T) {
	loadTutorialTestConfig(t)
	st := newTutorialState()
	home := stepByID(t, "back_home")
	sloop := domain.Ship{Type: "sloop", State: "Ready"}
	st.Fleets = []domain.Fleet{{State: domain.FleetStateReturningFromAttack, Ships: []domain.Ship{sloop}}}
	if TutorialStepDone(home, st) {
		t.Error("une flotte qui rentre n'est pas encore au port")
	}
	st.Fleets[0].State = domain.FleetStateIdle
	if !TutorialStepDone(home, st) {
		t.Error("flotte à quai : l'étape doit passer")
	}
	st.Fleets[0].State = domain.FleetStateSeaStationed
	st.Fleets[0].Ships[0].State = "Sunk"
	if !TutorialStepDone(home, st) {
		t.Error("une flotte coulée ne bloque pas le tuto")
	}
}

func stepByID(t *testing.T, id string) TutorialStep {
	t.Helper()
	for _, s := range TutorialSteps() {
		if s.ID == id {
			return s
		}
	}
	t.Fatalf("étape %s introuvable", id)
	return TutorialStep{}
}

// Le Navire perdu du tuto est toujours battu, même par un Sloop sans
// capitaine ni équipage.
func TestTutorialWreckAlwaysBeaten(t *testing.T) {
	if err := LoadShipConfig("../../configs/ships.json"); err != nil {
		t.Fatal(err)
	}
	pid := uuid.New()
	sea := uuid.New()
	GetSeaPveTargets(pid, sea, nil)
	EnsureTutorialWreck(pid, 100, 100)
	var wreck *PveTarget
	for _, tg := range GetSeaPveTargets(pid, sea, nil) {
		if tg.Wreck {
			tg := tg
			wreck = &tg
		}
	}
	if wreck == nil || wreck.Name != TutorialWreckName || wreck.Tier != 1 {
		t.Fatalf("Navire perdu absent : %+v", wreck)
	}
	EnsureTutorialWreck(pid, 100, 100) // une seule épave
	n := 0
	for _, tg := range GetSeaPveTargets(pid, sea, nil) {
		if tg.Wreck {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%d épaves, attendu 1", n)
	}

	for seed := int64(0); seed < 100; seed++ {
		a := GenerateNpcFleet(99, "p")
		a.Ships = a.Ships[:1]
		a.Ships[0].MilitiaWarriors, a.Ships[0].MilitiaArchers, a.Ships[0].MilitiaGunners = 0, 0, 0
		a.Ships[0].Health = a.Ships[0].MaxHealth // sloop neuf du joueur (le palier 1 PNJ a une coque réduite)
		m := DefaultFleetMorale
		a.MoraleCruise = &m
		b := NpcFleetForTarget(wreck)
		e := ComputeEngagementMorale(a, b, nil, &wreck.Captain)
		r, err := ExecuteNavalCombat(&a, &b, nil, &wreck.Captain, e, seed)
		if err != nil {
			t.Fatal(err)
		}
		if r.Winner != "fleet_a" {
			t.Fatalf("graine %d : le Navire perdu a gagné (%s)", seed, r.Winner)
		}
	}
}
