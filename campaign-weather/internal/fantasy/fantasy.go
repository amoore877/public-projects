// Package fantasy turns a generated day into short, table-ready flavour:
// a headline, a line to read out, light rules effects and a travel pace.
// Effects are written loosely for d20-style games and are suggestions for
// the GM, not rules text.
package fantasy

import (
	"math/rand/v2"
	"strings"

	"github.com/amoore877/public-projects/campaign-weather/internal/model"
)

// Pace is the share of normal overland travel.
type Pace float64

// Travel paces.
const (
	PaceNormal Pace = 1
	PaceSlow   Pace = 0.75
	PaceHalf   Pace = 0.5
	PaceHalt   Pace = 0
)

// String describes a pace for the log.
func (p Pace) String() string {
	switch {
	case p >= 1:
		return "normal pace"
	case p >= 0.75:
		return "slowed (3/4 pace)"
	case p >= 0.5:
		return "half pace"
	default:
		return "shelter: no safe travel"
	}
}

// Report is the fantasy reading of one day.
type Report struct {
	Headline string   `json:"headline"`
	Temp     string   `json:"temperature"`
	Flavour  string   `json:"flavour"`
	Effects  []string `json:"effects,omitempty"`
	Pace     Pace     `json:"pace"`
	Icon     byte     `json:"-"`
}

// Title is "Headline, temperature".
func (r Report) Title() string { return r.Headline + ", " + r.Temp }

// Temperature bands by the day's high (°C), with frost noted from the low.
func tempBand(d model.Day) string {
	switch {
	case d.TMax >= 40:
		return "scorching"
	case d.TMax >= 32:
		return "hot"
	case d.TMax >= 24:
		return "warm"
	case d.TMax >= 13:
		if d.TMin <= 0 {
			return "mild, frosty dawn"
		}
		return "mild"
	case d.TMax >= 5:
		if d.TMin <= 0 {
			return "cool, frosty dawn"
		}
		return "cool"
	case d.TMax > 0:
		return "cold"
	case d.TMax > -12 && d.TMin > -20:
		return "freezing"
	default:
		return "bitter"
	}
}

// Condition keys, most dramatic first. Each has flavour lines.
const (
	cBlizzard   = "Blizzard"
	cHeavySnow  = "Heavy snow"
	cSnow       = "Snow"
	cFlurries   = "Flurries"
	cSleet      = "Sleet"
	cDownpour   = "Downpour"
	cThunder    = "Thunderstorm"
	cHeavyRain  = "Heavy rain"
	cRain       = "Rain"
	cDrizzle    = "Drizzle"
	cDustStorm  = "Dust storm"
	cDryThunder = "Dry thunder"
	cFog        = "Fog"
	cGale       = "Gale"
	cHaze       = "Dusty haze"
	cClear      = "Fair"
	cCloud      = "Broken cloud"
)

var flavour = map[string][]string{
	cBlizzard: {
		"The world shrinks to a white roar; the rope between you is the only road.",
		"Snow comes sideways and the wind screams through every seam of cloak and tent.",
		"Even the crows have gone to ground. Nothing moves that has any sense.",
	},
	cHeavySnow: {
		"Fat flakes fall without pause, softening every sound and burying the trail.",
		"Snow piles on hat brims and pack straps faster than it can be shaken off.",
		"By noon the road is a guess between two lines of white-capped stones.",
	},
	cSnow: {
		"A steady snow sifts down, and footprints fill within the hour.",
		"Grey sky, white ground, and the hush that comes with falling snow.",
		"Snow settles on the hedges like flour on a baker's sleeve.",
	},
	cFlurries: {
		"A few stray flakes wander down, never quite committing to a storm.",
		"Flurries come and go on the wind, dusting the tops of walls.",
		"Small dry flakes sting the cheeks, then the sky changes its mind.",
	},
	cSleet: {
		"Half rain, half ice, all misery: sleet rattles off helms and shields.",
		"Slush gathers in the ruts and every step is a small negotiation.",
		"Wet snow melts as it lands and freezes again where it pools.",
	},
	cDownpour: {
		"The sky opens. Streams leap their banks and fords become rivers.",
		"Rain hammers so hard it bounces knee-high off the road.",
		"Gutters roar, cellars flood, and nobody hears the second knock at the door.",
	},
	cThunder: {
		"Thunder rolls down the valley; the horses' ears flatten at every flash.",
		"Lightning stitches the clouds together and rain follows in sheets.",
		"A dark anvil of cloud builds all afternoon, then breaks with a crack.",
	},
	cHeavyRain: {
		"Rain sets in hard and stays; every cloak is soaked by the second hour.",
		"Mud to the ankle and water down the collar. The road fights back.",
		"Puddles join into ponds, and the far hills vanish behind grey curtains.",
	},
	cRain: {
		"A steady rain, the kind farmers bless and travellers curse.",
		"Rain patters on leaves and canvas, never fierce, never stopping.",
		"Showers roll through, with bright gaps that never last long enough.",
	},
	cDrizzle: {
		"A fine drizzle hangs in the air more than it falls.",
		"Mist-rain beads on wool and eyelashes; the stones go slick and dark.",
		"Not quite rain, but enough to make the fire sulk.",
	},
	cDustStorm: {
		"A brown wall rolls in from the flats and swallows the sun.",
		"Grit fills teeth, eyes and every buckle; the camels kneel and wait.",
		"Wind-driven sand hisses against stone, scouring old carvings smooth.",
	},
	cDryThunder: {
		"Thunder without rain grumbles on the horizon; the grass is tinder-dry.",
		"Lightning flickers in towering cloud, but not a drop reaches the ground.",
		"The air is heavy and electric, and the storm passes just out of reach.",
	},
	cFog: {
		"Fog lies thick on the ground; shapes loom and vanish a stone's throw away.",
		"A milk-white murk swallows the path. Every sound seems to come from behind.",
		"Sea-fog creeps in and beads on every blade; the bell-buoy tolls unseen.",
	},
	cGale: {
		"A howling wind tugs at cloaks and snatches the words from your mouth.",
		"Gusts slam shutters, topple stacked crates, and push the ravens off course.",
		"The wind leans on you like a drunk friend all day and won't let go.",
	},
	cHaze: {
		"A dusty haze turns the sun into a copper coin.",
		"Fine dust hangs in the air and the distant mountains fade to ghosts.",
		"Everything tastes faintly of grit; the horizon is a smudge.",
	},
	cClear: {
		"A dry day and a long view; good weather for covering ground.",
		"No rain today. The far hills stand out sharp against the sky.",
		"Fair weather, and the road firms up underfoot.",
	},
	cCloud: {
		"Clouds drift and gather but hold their water, for now.",
		"A patchwork sky of sun and shadow moves across the fields.",
		"Grey and white cloud, a pause between weathers.",
	},
}

// Describe reads one day. seed and the day number pick the flavour line, so
// the same roll always reads the same. prevWet says whether yesterday was wet
// (it turns a dry day's clear sky into broken cloud).
func Describe(d model.Day, seed uint64, prevWet bool) Report {
	r := Report{Temp: tempBand(d), Pace: PaceNormal}
	slow := func(p Pace) {
		if p < r.Pace {
			r.Pace = p
		}
	}
	add := func(s string) { r.Effects = append(r.Effects, s) }

	cm := d.Snowfall / 10 // new snow, cm
	switch {
	case d.Kind == model.KindSnow && cm >= 10 && d.HighWind:
		r.Headline, r.Icon = cBlizzard, '#'
	case d.Kind == model.KindSnow && cm >= 10:
		r.Headline, r.Icon = cHeavySnow, '#'
	case d.Kind == model.KindSnow && cm >= 2:
		r.Headline, r.Icon = cSnow, '*'
	case d.Kind == model.KindSnow:
		r.Headline, r.Icon = cFlurries, '*'
	case d.Kind == model.KindSleet:
		r.Headline, r.Icon = cSleet, '%'
	case d.Wet() && d.Thunder:
		r.Headline, r.Icon = cThunder, 'T'
	case d.Wet() && d.Precip >= 30:
		r.Headline, r.Icon = cDownpour, '!'
	case d.Wet() && d.Precip >= 12:
		r.Headline, r.Icon = cHeavyRain, ';'
	case d.Wet() && d.Precip >= 3:
		r.Headline, r.Icon = cRain, ','
	case d.Wet():
		r.Headline, r.Icon = cDrizzle, '\''
	case d.Dust && d.HighWind:
		r.Headline, r.Icon = cDustStorm, 'D'
	case d.Thunder:
		r.Headline, r.Icon = cDryThunder, 't'
	case d.Fog:
		r.Headline, r.Icon = cFog, '='
	case d.HighWind:
		r.Headline, r.Icon = cGale, '~'
	case d.Dust:
		r.Headline, r.Icon = cHaze, 'd'
	case prevWet:
		r.Headline, r.Icon = cCloud, 'o'
	default:
		r.Headline, r.Icon = cClear, '.'
	}

	// Effects, roughly in order of how much they matter at the table.
	switch r.Headline {
	case cBlizzard:
		add("Whiteout: everything past arm's reach is heavily obscured; navigation checks are hard and getting lost is likely.")
		add("Fresh drifts make all outdoor ground difficult terrain.")
		slow(PaceHalt)
	case cHeavySnow:
		add("Heavy snowfall: lightly obscured past 30 ft; outdoor ground is difficult terrain.")
		slow(PaceHalf)
	case cSnow:
		add("Falling snow: lightly obscured at long range; tracks fill in within hours.")
		slow(PaceSlow)
	case cSleet:
		add("Slush and ice: roads are slick; running or fighting on smooth ground may call for a balance check.")
		slow(PaceSlow)
	case cDownpour:
		add("Downpour: lightly obscured; disadvantage on Perception that relies on sight or hearing; unprotected flames go out.")
		add("Streams flood: fords may be impassable and low roads wash out.")
		slow(PaceHalf)
	case cThunder:
		add("Lightning: stay off ridgelines and away from lone trees; metal armour on high ground is a bad idea.")
		add("Rolling thunder masks noise: hearing-based Perception has disadvantage, sneaking is easier.")
		slow(PaceSlow)
		if d.Precip >= 30 {
			add("Downpour: lightly obscured; disadvantage on Perception that relies on sight or hearing; unprotected flames go out.")
			add("Streams flood: fords may be impassable and low roads wash out.")
			slow(PaceHalf)
		} else if d.Precip >= 12 {
			add("Heavy rain: lightly obscured; disadvantage on Perception that relies on hearing; tracks wash away.")
		}
	case cHeavyRain:
		add("Heavy rain: lightly obscured; disadvantage on Perception that relies on hearing; tracks wash away.")
		slow(PaceSlow)
	case cDustStorm:
		add("Dust storm: heavily obscured; disadvantage on sight-based Perception; cover mouths or risk choking.")
		slow(PaceHalf)
	case cDryThunder:
		add("Dry lightning: wildfire risk; a strike near camp could start a blaze.")
	case cFog:
		add("Fog: beyond about 60 ft is heavily obscured; disadvantage on sight-based Perception; easy to lose the path.")
		slow(PaceSlow)
	}
	if d.Hail {
		add("Hail: a few bruising minutes in the open; animals spook and tents tear. Take cover or take a little damage.")
	}
	if d.HighWind && r.Headline != cBlizzard && r.Headline != cDustStorm {
		add("Strong wind: ranged attacks at long range have disadvantage; flames gutter; flyers and small boats struggle.")
		slow(PaceSlow)
	}
	if d.Fog && r.Headline != cFog {
		add("Patches of fog in the hollows: sight-based Perception is harder at dawn.")
	}
	switch {
	case d.SnowDepth >= 300:
		add("Deep snow on the ground: difficult terrain off cleared roads; snowshoes or skis help.")
		slow(PaceHalf)
	case d.SnowDepth >= 100:
		add("Snow cover: tracks are easy to follow and hard to hide.")
		slow(PaceSlow)
	}
	switch {
	case d.TMax >= 40:
		add("Extreme heat: travellers need double water; hard travel or heavy armour risks exhaustion.")
		slow(PaceSlow)
	case d.TMax >= 35:
		add("Heat: rest in the shade at midday or drink twice as much.")
	}
	switch {
	case d.TMin <= -18:
		add("Extreme cold: without cold-weather gear, risk exhaustion and frostbite; fires are a matter of life.")
		slow(PaceSlow)
	case d.TMax <= 0 && d.Wet() && d.Kind == model.KindRain:
		add("Freezing rain: everything glazes; footing is treacherous.")
		slow(PaceHalf)
	case d.TMin <= 0 && d.TMax > 0 && d.Wet():
		add("Night frost on wet ground: icy patches until mid-morning.")
	}

	lines := flavour[r.Headline]
	rng := rand.New(rand.NewPCG(seed, uint64(d.N)*0x2545f4914f6cdd1d))
	r.Flavour = lines[rng.IntN(len(lines))]
	return r
}

// Summary joins headline, temperature and pace for one-line views.
func (r Report) Summary() string {
	var b strings.Builder
	b.WriteString(r.Title())
	b.WriteString(" · ")
	b.WriteString(r.Pace.String())
	return b.String()
}
