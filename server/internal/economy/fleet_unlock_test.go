package economy

import "testing"

func TestGetMaxFleetsFromTechs(t *testing.T) {
	cases := []struct {
		techs []string
		want  int
	}{
		{nil, 1},
		{[]string{"nav_speed_1"}, 1},
		{[]string{"nav_fleet_1"}, 2},
		{[]string{"nav_fleet_1", "nav_fleet_2"}, 3},
	}
	for _, c := range cases {
		if got := GetMaxFleets(c.techs); got != c.want {
			t.Errorf("GetMaxFleets(%v) = %d, want %d", c.techs, got, c.want)
		}
	}
}

// Les technos qui débloquent les flottes doivent exister dans tech.json.
func TestFleetUnlockTechsExist(t *testing.T) {
	if err := LoadTechConfig("../../configs/tech.json"); err != nil {
		t.Fatal(err)
	}
	for n := 2; n <= 3; n++ {
		id, name := FleetUnlockTech(n)
		tech, err := GetTech(id)
		if err != nil {
			t.Errorf("flotte %d : techno %s absente de tech.json", n, id)
			continue
		}
		if tech.Name != name {
			t.Errorf("flotte %d : nom %q dans tech.json, %q attendu", n, tech.Name, name)
		}
	}
}
