package fantasy

import (
	"strings"
	"testing"

	"github.com/amoore877/public-projects/campaign-weather/internal/model"
)

func TestHeadlines(t *testing.T) {
	cases := []struct {
		d        model.Day
		prevWet  bool
		headline string
		pace     Pace
		effect   string
	}{
		{model.Day{TMax: -5, TMin: -12, Precip: 15, Kind: model.KindSnow, Snowfall: 150, HighWind: true}, false, cBlizzard, PaceHalt, "Whiteout"},
		{model.Day{TMax: -2, TMin: -8, Precip: 12, Kind: model.KindSnow, Snowfall: 120}, false, cHeavySnow, PaceHalf, "difficult terrain"},
		{model.Day{TMax: -1, TMin: -6, Precip: 3, Kind: model.KindSnow, Snowfall: 30}, false, cSnow, PaceSlow, "tracks fill"},
		{model.Day{TMax: -1, TMin: -6, Precip: 1, Kind: model.KindSnow, Snowfall: 10}, false, cFlurries, PaceNormal, ""},
		{model.Day{TMax: 2, TMin: -1, Precip: 6, Kind: model.KindSleet, Snowfall: 20}, false, cSleet, PaceSlow, "slick"},
		{model.Day{TMax: 22, TMin: 15, Precip: 20, Kind: model.KindRain, Thunder: true}, false, cThunder, PaceSlow, "Lightning"},
		{model.Day{TMax: 14, TMin: 9, Precip: 45, Kind: model.KindRain}, false, cDownpour, PaceHalf, "fords"},
		{model.Day{TMax: 14, TMin: 9, Precip: 15, Kind: model.KindRain}, false, cHeavyRain, PaceSlow, "tracks wash away"},
		{model.Day{TMax: 14, TMin: 9, Precip: 5, Kind: model.KindRain}, false, cRain, PaceNormal, ""},
		{model.Day{TMax: 14, TMin: 9, Precip: 1, Kind: model.KindRain}, false, cDrizzle, PaceNormal, ""},
		{model.Day{TMax: 38, TMin: 27, Dust: true, HighWind: true}, false, cDustStorm, PaceHalf, "Dust storm"},
		{model.Day{TMax: 36, TMin: 25, Thunder: true}, false, cDryThunder, PaceNormal, "wildfire"},
		{model.Day{TMax: 10, TMin: 6, Fog: true}, false, cFog, PaceSlow, "60 ft"},
		{model.Day{TMax: 10, TMin: 6, HighWind: true}, false, cGale, PaceSlow, "ranged attacks"},
		{model.Day{TMax: 30, TMin: 20, Dust: true}, false, cHaze, PaceNormal, ""},
		{model.Day{TMax: 20, TMin: 10}, true, cCloud, PaceNormal, ""},
		{model.Day{TMax: 20, TMin: 10}, false, cClear, PaceNormal, ""},
	}
	for _, c := range cases {
		r := Describe(c.d, 1, c.prevWet)
		if r.Headline != c.headline || r.Pace != c.pace {
			t.Errorf("%+v: got %s at %v, want %s at %v", c.d, r.Headline, r.Pace, c.headline, c.pace)
		}
		if c.effect != "" && !strings.Contains(strings.Join(r.Effects, " "), c.effect) {
			t.Errorf("%s: effects %q lack %q", c.headline, r.Effects, c.effect)
		}
		if r.Flavour == "" || r.Icon == 0 {
			t.Errorf("%s: no flavour or icon", c.headline)
		}
	}
}

func TestExtras(t *testing.T) {
	has := func(r Report, s string) bool { return strings.Contains(strings.Join(r.Effects, "|"), s) }
	r := Describe(model.Day{TMax: 10, TMin: 2, Precip: 5, Kind: model.KindRain, Hail: true, Fog: true, HighWind: true}, 1, false)
	if !has(r, "Hail") || !has(r, "Patches of fog") || !has(r, "Strong wind") {
		t.Errorf("extras: %q", r.Effects)
	}
	if r := Describe(model.Day{TMax: -3, TMin: -6, SnowDepth: 400}, 1, false); !has(r, "Deep snow") || r.Pace != PaceHalf {
		t.Errorf("deep snow: %q %v", r.Effects, r.Pace)
	}
	if r := Describe(model.Day{TMax: -3, TMin: -6, SnowDepth: 150}, 1, false); !has(r, "Snow cover") || r.Pace != PaceSlow {
		t.Errorf("snow cover: %q", r.Effects)
	}
	if r := Describe(model.Day{TMax: 44, TMin: 30}, 1, false); !has(r, "Extreme heat") || r.Temp != "scorching" {
		t.Errorf("heat: %q %s", r.Effects, r.Temp)
	}
	if r := Describe(model.Day{TMax: 36, TMin: 25}, 1, false); !has(r, "Heat:") || r.Temp != "hot" {
		t.Errorf("hot: %q", r.Effects)
	}
	if r := Describe(model.Day{TMax: -15, TMin: -25}, 1, false); !has(r, "Extreme cold") || r.Temp != "bitter" {
		t.Errorf("cold: %q %s", r.Effects, r.Temp)
	}
	if r := Describe(model.Day{TMax: -1, TMin: -3, Precip: 4, Kind: model.KindRain}, 1, false); !has(r, "Freezing rain") {
		t.Errorf("freezing rain: %q", r.Effects)
	}
	if r := Describe(model.Day{TMax: 6, TMin: -1, Precip: 4, Kind: model.KindRain}, 1, false); !has(r, "Night frost") || r.Temp != "cool, frosty dawn" {
		t.Errorf("frost: %q %s", r.Effects, r.Temp)
	}
	if r := Describe(model.Day{TMax: 22, TMin: 15, Precip: 45, Kind: model.KindRain, Thunder: true}, 1, false); r.Headline != cThunder || r.Pace != PaceHalf || !has(r, "Lightning") || !has(r, "Streams flood") {
		t.Errorf("torrential thunderstorm: %s %v %q", r.Headline, r.Pace, r.Effects)
	}
	if r := Describe(model.Day{TMax: 22, TMin: 15, Precip: 20, Kind: model.KindRain, Thunder: true}, 1, false); r.Headline != cThunder || r.Pace != PaceSlow || !has(r, "Lightning") || !has(r, "Heavy rain") {
		t.Errorf("heavy-rain thunderstorm: %s %v %q", r.Headline, r.Pace, r.Effects)
	}
}

func TestTempBands(t *testing.T) {
	for _, c := range []struct {
		hi, lo float64
		want   string
	}{{26, 15, "warm"}, {15, 8, "mild"}, {15, -1, "mild, frosty dawn"}, {8, 2, "cool"}, {3, -2, "cold"}, {-3, -9, "freezing"}} {
		if got := tempBand(model.Day{TMax: c.hi, TMin: c.lo}); got != c.want {
			t.Errorf("%v/%v: %s, want %s", c.hi, c.lo, got, c.want)
		}
	}
}

func TestPaceAndText(t *testing.T) {
	for p, want := range map[Pace]string{PaceNormal: "normal pace", PaceSlow: "slowed (3/4 pace)", PaceHalf: "half pace", PaceHalt: "shelter: no safe travel"} {
		if p.String() != want {
			t.Errorf("%v: %q", float64(p), p.String())
		}
	}
	r := Describe(model.Day{N: 3, TMax: 20, TMin: 10}, 5, false)
	if r.Summary() != "Fair, mild · normal pace" || r.Title() != "Fair, mild" {
		t.Errorf("summary %q", r.Summary())
	}
	// Same seed and day, same line; the line comes from the right pool.
	if Describe(model.Day{N: 3, TMax: 20, TMin: 10}, 5, false).Flavour != r.Flavour {
		t.Error("flavour not deterministic")
	}
	seen := map[string]bool{}
	for n := range 40 {
		seen[Describe(model.Day{N: n, TMax: 20, TMin: 10}, 5, false).Flavour] = true
	}
	if len(seen) != len(flavour[cClear]) {
		t.Errorf("saw %d of %d clear-sky lines", len(seen), len(flavour[cClear]))
	}
	for k, lines := range flavour {
		if len(lines) < 3 {
			t.Errorf("%s has %d lines", k, len(lines))
		}
	}
}
