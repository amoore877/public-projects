package journey

import (
	"math"
	"os"
	"strings"
	"testing"
)

func read(t *testing.T, name string) []Weather {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	days, err := ParseCampaignWeather(data)
	if err != nil {
		t.Fatal(err)
	}
	return days
}

func near(p *float64, want float64) bool { return p != nil && math.Abs(*p-want) < 0.06 }

func TestParseMarkdown(t *testing.T) {
	days := read(t, "weather.md")
	if len(days) != 5 {
		t.Fatalf("%d days", len(days))
	}
	d := days[1]
	if d.Date != "10 November" || d.Headline != "Downpour" || d.Temp != "cool" || d.Pace != 0.5 ||
		!near(d.HighC, 8) || !near(d.LowC, 1) || len(d.Effects) != 2 || !strings.HasPrefix(d.Flavour, "Rain hammers") {
		t.Fatalf("day 2: %+v", d)
	}
	if days[2].Temp != "cool, frosty dawn" || days[2].Headline != "Broken cloud" {
		t.Fatalf("day 3: %+v", days[2])
	}
	if days[3].Pace != 0 || days[4].Pace != 0.75 || !near(days[3].HighC, -2) {
		t.Fatalf("paces %v %v", days[3].Pace, days[4].Pace)
	}
	if len(days[0].Effects) != 0 || days[0].Source != "campaign-weather" {
		t.Fatalf("day 1: %+v", days[0])
	}
}

func TestParseText(t *testing.T) {
	days := read(t, "weather.txt")
	if len(days) != 3 {
		t.Fatalf("%d days", len(days))
	}
	d := days[0]
	if d.Date != "1 July" || d.Headline != "Fair" || d.Temp != "scorching" || d.Pace != 1 || !near(d.HighC, 42.8) ||
		len(d.Effects) != 1 || !d.Hot() {
		t.Fatalf("day 1: %+v (high %v)", d, *d.HighC)
	}
	if days[1].Pace != 0.5 || len(days[1].Effects) != 2 || days[1].Flavour != "Lightning stalks the ridgelines." {
		t.Fatalf("day 2: %+v", days[1])
	}
	if days[2].Headline != "Dust storm" || len(days[2].Effects) != 0 {
		t.Fatalf("day 3: %+v", days[2])
	}
}

func TestParseJSON(t *testing.T) {
	days := read(t, "weather.json")
	if len(days) != 2 || days[0].Headline != "Heavy snow" || days[0].Pace != 0.5 || !near(days[0].LowC, -3.4) ||
		days[1].Pace != 1 || days[0].Effects[0] != "Deep snow: difficult terrain." {
		t.Fatalf("%+v", days)
	}
}

func TestParseRejects(t *testing.T) {
	for name, text := range map[string]string{
		"empty":    "",
		"prose":    "It rained a lot.",
		"spark":    "Weather\n\n1 January → 30 January\n  high   ▁▂▃\n",
		"bad pace": "| Day | Date | High / Low | Precip | Snow on ground | Weather | Travel |\n|---:|---|---|---|---|---|---|\n| 1 | 1 May | 9°C / 4°C | — | — | Fair, mild | teleport |\n",
		"bad json": `{"days": [{"report": {}}]}`,
		"no days":  `{"days": []}`,
	} {
		if _, err := ParseCampaignWeather([]byte(text)); err == nil {
			t.Errorf("%s: parsed", name)
		}
	}
}

func TestPaceText(t *testing.T) {
	for _, p := range []float64{1, 0.75, 0.5, 0} {
		back, err := paceFromText(PaceText(p))
		if err != nil || back != p {
			t.Errorf("pace %v -> %q -> %v %v", p, PaceText(p), back, err)
		}
	}
}

// The cw-* files are real campaign-weather v0.1.0 output (its own test
// fixtures, rolled offline) in each format it writes.
func TestParseRealCampaignWeather(t *testing.T) {
	md := read(t, "cw-sitka.md")
	if len(md) != 12 || md[0].Headline != "Downpour" || md[0].Pace != 0.5 || len(md[0].Effects) != 3 ||
		md[6].Pace != 0.75 || md[11].Date != "12 November" || md[11].Temp != "cold" {
		t.Fatalf("markdown: %d days, %+v", len(md), md[0])
	}
	txt := read(t, "cw-phoenix.txt")
	if len(txt) != 5 || txt[0].Temp != "hot" || !txt[0].Hot() || txt[1].Pace != 0.75 || !near(txt[0].HighC, 39.4) {
		t.Fatalf("text: %d days, %+v", len(txt), txt[0])
	}
	js := read(t, "cw-sitka.json")
	if len(js) != 3 || js[0].HighC == nil || js[0].Headline == "" {
		t.Fatalf("json: %+v", js)
	}
}

func TestWeatherParserEdgeCases(t *testing.T) {
	// Concatenated Markdown logs keep both tables and attach notes to their own section.
	md := `# Month 1
| Day | Date | High / Low | Precip | Snow on ground | Weather | Travel |
|---:|---|---|---|---|---|---|
| 1 | 1 May | 32°C / 20°C | — | — | Fair, warm | normal pace |

**Day 1, 1 May.** Month one flavour.
- Effect one.

# Month 2
| Day | Date | High / Low | Precip | Snow on ground | Weather | Travel |
|---:|---|---|---|---|---|---|
| 1 | 1 June | 35°C / 22°C | — | — | Fair, hot | normal pace |

**Day 1, 1 June.** Month two flavour.
- Effect two.
`
	days, err := ParseCampaignWeather([]byte(md))
	if err != nil || len(days) != 2 {
		t.Fatalf("concat markdown: %v %d", err, len(days))
	}
	if days[0].Flavour != "Month one flavour." || len(days[0].Effects) != 1 || days[0].Effects[0] != "Effect one." {
		t.Errorf("month 1 corrupted: %+v", days[0])
	}
	if days[1].Flavour != "Month two flavour." || len(days[1].Effects) != 1 || days[1].Effects[0] != "Effect two." {
		t.Errorf("month 2 missing notes: %+v", days[1])
	}
	// 31.6°C rounded to 32°C with Temp="warm" must not trigger Hot(); Temp="hot" does.
	if days[0].Hot() {
		t.Error("warm 32°C (rounded) should not trigger Hot()")
	}
	if !days[1].Hot() {
		t.Error("hot 35°C should trigger Hot()")
	}
	// Plain text log whose title begins with '{' must parse as text, not JSON.
	txt := "{Act 1} Winter\n\nDay 1 · 1 January · 2°C/-3°C\n  Fair, cold · normal pace\n  Crisp air.\n"
	tdays, err := ParseCampaignWeather([]byte(txt))
	if err != nil || len(tdays) != 1 || tdays[0].Headline != "Fair" {
		t.Fatalf("brace-title text log: %v %+v", err, tdays)
	}
}
