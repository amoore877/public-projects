package model

import (
	"os"
	"testing"

	"github.com/amoore877/public-projects/campaign-weather/internal/ghcn"
)

var fixtures = map[string]ghcn.Station{
	"USW00025333": {ID: "USW00025333", Name: "SITKA AP", State: "AK", Lat: 57.0475, Lon: -135.3669},
	"USW00023183": {ID: "USW00023183", Name: "PHOENIX AP", State: "AZ", Lat: 33.4278, Lon: -112.0036},
}

func loadObs(t testing.TB, id string) []ghcn.Obs {
	t.Helper()
	f, err := os.Open("../ghcn/testdata/" + id + ".csv.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	obs, err := ghcn.ParseDaily(f)
	if err != nil {
		t.Fatal(err)
	}
	return obs
}

func fitFixture(t testing.TB, id string) (*Model, []ghcn.Obs) {
	t.Helper()
	obs := loadObs(t, id)
	m, err := Fit(fixtures[id], obs, FitOptions{Years: 10})
	if err != nil {
		t.Fatal(err)
	}
	return m, obs
}

// TestValidate fits both fixture stations, rolls a century and checks the
// generated climate against the observed one month by month.
func TestValidate(t *testing.T) {
	for id := range fixtures {
		t.Run(id, func(t *testing.T) {
			m, obs := fitFixture(t, id)
			if m.FirstYear != 2015 || m.LastYear != 2024 {
				t.Fatalf("window %d–%d, want 2015–2024", m.FirstYear, m.LastYear)
			}
			days, err := m.Generate(Options{Seed: 7, StartMonth: 1, StartDay: 1, Days: 365 * 100})
			if err != nil {
				t.Fatal(err)
			}
			checks := Compare(m.Observed(obs), Simulated(days))
			bad := 0
			for _, c := range checks {
				if !c.OK {
					bad++
					t.Logf("%s %s %-15s obs %7.2f gen %7.2f tol %.2f", id, c.Period, c.Name, c.Observed, c.Generated, c.Tolerance)
				}
			}
			// A first-order chain can miss a few spell lengths; everything
			// else should be close.
			if bad > len(checks)/20 {
				t.Errorf("%d of %d checks out of tolerance", bad, len(checks))
			}
		})
	}
}
