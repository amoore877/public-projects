package render

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/amoore877/public-projects/campaign-weather/internal/model"
)

func sampleDays() []model.Day {
	return []model.Day{
		{N: 1, Month: 12, Date: 30, TMax: 2, TMin: -3, Precip: 8, Kind: model.KindSnow, Snowfall: 60, SnowDepth: 60},
		{N: 2, Month: 12, Date: 31, TMax: 4, TMin: -1, SnowDepth: 40},
		{N: 3, Month: 1, Date: 1, TMax: 8, TMin: 3, Precip: 22, Kind: model.KindRain, HighWind: true},
		{N: 4, Month: 1, Date: 2, TMax: 6, TMin: 1, Fog: true},
	}
}

var hdr = Header{Title: "North coast", Lines: []string{"Climate of SITKA AP"}, Reproduce: "campaign-weather roll X --seed 1"}

func TestUnits(t *testing.T) {
	if Metric.Temp(20) != "20°C" || Imperial.Temp(20) != "68°F" {
		t.Error("temp")
	}
	if Metric.Precip(25.4) != "25.4 mm" || Imperial.Precip(25.4) != "1.00 in" {
		t.Error("precip")
	}
	if Metric.Depth(120) != "12 cm" || Imperial.Depth(254) != "10.0 in" {
		t.Error("depth")
	}
}

func TestBuildCalendar(t *testing.T) {
	var cal Calendar
	es := Build(sampleDays(), cal, 1)
	if es[0].Date != "30 December" || es[2].Date != "1 January" {
		t.Errorf("plain dates: %q %q", es[0].Date, es[2].Date)
	}
	cal.Year = 1492
	cal.Months[0], cal.Months[11] = "Hammer", "Nightal"
	es = Build(sampleDays(), cal, 1)
	if es[0].Date != "30 Nightal 1492" || es[2].Date != "1 Hammer 1493" {
		t.Errorf("in-world dates: %q %q", es[0].Date, es[2].Date)
	}
	if es[1].Report.Headline != "Broken cloud" {
		t.Errorf("day after snow: %s", es[1].Report.Headline)
	}
}

func TestMarkdownText(t *testing.T) {
	es := Build(sampleDays(), Calendar{}, 1)
	var b bytes.Buffer
	if err := Markdown(&b, hdr, es, Metric); err != nil {
		t.Fatal(err)
	}
	md := b.String()
	for _, want := range []string{"# North coast", "| 1 | 30 December | 2°C / -3°C | 8.0 mm (6 cm snow) | 6 cm |", "| 2 | 31 December | 4°C / -1°C | — |", "**Day 3, 1 January.**", "Roll again: `campaign-weather roll X --seed 1`"} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown lacks %q:\n%s", want, md)
		}
	}
	b.Reset()
	if err := Text(&b, hdr, es, Imperial); err != nil {
		t.Fatal(err)
	}
	txt := b.String()
	for _, want := range []string{"North coast\n  Climate of SITKA AP", "Day 1 · 30 December · 36°F/27°F · 0.31 in (2.4 in snow) · 2.4 in on the ground", "  - Strong wind", "campaign-weather roll X --seed 1\n"} {
		if !strings.Contains(txt, want) {
			t.Errorf("text lacks %q:\n%s", want, txt)
		}
	}
}

func TestJSON(t *testing.T) {
	var b bytes.Buffer
	if err := JSON(&b, hdr, Build(sampleDays(), Calendar{}, 1)); err != nil {
		t.Fatal(err)
	}
	var doc JSONDoc
	if err := json.Unmarshal(b.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Days) != 4 || doc.Days[0].Day.Snowfall != 60 || doc.Days[3].Report.Headline != "Fog" || doc.Reproduce == "" {
		t.Errorf("json %+v", doc)
	}
}

func TestSpark(t *testing.T) {
	var b bytes.Buffer
	if err := Spark(&b, hdr, Build(sampleDays(), Calendar{}, 1), Metric, false); err != nil {
		t.Fatal(err)
	}
	s := b.String()
	for _, want := range []string{"30 December → 2 January", "high   ", "sky    *o;=", "legend", "campaign-weather roll"} {
		if want == "legend" {
			want = "# heavy snow/blizzard"
		}
		if !strings.Contains(s, want) {
			t.Errorf("spark lacks %q:\n%s", want, s)
		}
	}
	if !strings.ContainsRune(s, '█') {
		t.Error("no block characters")
	}
	// ASCII, all dry, flat temperatures, wrapping past 60 days.
	var days []model.Day
	for i := range 70 {
		days = append(days, model.Day{N: i + 1, Month: 3, Date: i%31 + 1, TMax: 10, TMin: 10})
	}
	b.Reset()
	if err := Spark(&b, Header{Title: "t"}, Build(days, Calendar{}, 1), Metric, true); err != nil {
		t.Fatal(err)
	}
	s = b.String()
	if strings.ContainsRune(s, '█') || strings.Count(s, "  sky    ") != 2 {
		t.Errorf("ascii spark:\n%s", s)
	}
}

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }

func TestWriteErrors(t *testing.T) {
	es := Build(sampleDays(), Calendar{}, 1)
	for name, err := range map[string]error{
		"md":    Markdown(failWriter{}, hdr, es, Metric),
		"text":  Text(failWriter{}, hdr, es, Metric),
		"spark": Spark(failWriter{}, hdr, es, Metric, false),
		"json":  JSON(failWriter{}, hdr, es),
	} {
		if err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
