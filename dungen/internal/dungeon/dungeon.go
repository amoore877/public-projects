// Package dungeon generates seeded dungeon maps: rooms placed by binary space
// partitioning, joined by corridors dug along a weighted shortest path.
package dungeon

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
)

// Cell is what one map square is.
type Cell uint8

const (
	Rock        Cell = iota // solid
	Floor                   // inside a room
	Corridor                // dug passage
	Door                    // a corridor crossing a room's wall
	Wall                    // a room's wall
	Tunnel                  // a secret passage (G14)
	SecretDoor              // a secret passage crossing a room's wall
	Service                 // a servants' passage (G14)
	ServiceDoor             // a servants' passage crossing a room's wall
)

// IsDoor reports whether c is a door of any kind.
func IsDoor(c Cell) bool { return c == Door || c == SecretDoor || c == ServiceDoor }

// IsOpen reports whether c can be walked on.
func IsOpen(c Cell) bool { return c != Rock && c != Wall }

// passage is the kind of passage behind a door, and its name in the key.
func passage(door Cell) (Cell, string) {
	switch door {
	case SecretDoor:
		return Tunnel, "secret"
	case ServiceDoor:
		return Service, "service"
	}
	return Corridor, ""
}

// Rect is an area of squares: X, Y is the top-left, W, H the size.
type Rect struct{ X, Y, W, H int }

// Center is the square nearest the middle.
func (r Rect) Center() (int, int) { return r.X + r.W/2, r.Y + r.H/2 }

func (r Rect) contains(x, y int) bool { return x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H }

// Room is a numbered room. Rect is its floor; its wall is the ring around it.
type Room struct {
	Rect
	Num   int
	Doors []Exit // clockwise from the top-left corner
	Depth int    // fewest rooms to cross from the entrance: 0 for the entrance, -1 if unreachable (G6)
	Note  string // the DM's key text; empty prints a blank to fill in
}

// Exit is one door of a room: the side it's on (N, E, S or W), where it is,
// and the numbers of the rooms its corridor leads to.
type Exit struct {
	Kind    string   `json:"kind,omitempty"` // "" for the main network, "secret" or "service" (G14)
	Side    string   `json:"side"`
	X       int      `json:"x"`
	Y       int      `json:"y"`
	To      []int    `json:"to"`
	Outside bool     `json:"outside,omitempty"` // its corridor reaches the edge of the map: the way in (G5)
	Via     []string `json:"via,omitempty"`     // the labels of the edge ways it reaches
}

// Dungeon is a generated map.
type Dungeon struct {
	W, H  int
	Seed  uint64
	Opts  Options // the options it was made with, defaults filled in
	Cells []Cell
	Rooms []Room // in reading order, Rooms[i].Num == i+1
	// Entrance is the index in Rooms of the main way in (G5); Ways[0].
	Entrance int
	// Ways are the ways in and out, A first (G22).
	Ways []Way `json:"-"`
	// Links are the teleport pad links of the saffron-city layout (G27).
	Links []Link `json:"-"`
	// Edits are the hand edits made since the map was generated (G20).
	Edits    []Edit         `json:"-"`
	owner    []int          // for Wall and Door squares, the index of their room
	rects    []Rect         // room floors by generation index, before numbering
	halls    halls          // corridor costs while generating
	edgeWays map[int]string // edge squares of edge ways, to their labels
	private  *privateDig    // set while digging a secret or service passage
	region   []bool         // where corridors may go while digging one part of a symmetric map (G16)
}

// At returns the square at x, y; anything off the map is Rock.
func (d *Dungeon) At(x, y int) Cell {
	if x < 0 || y < 0 || x >= d.W || y >= d.H {
		return Rock
	}
	return d.Cells[y*d.W+x]
}

// Options control generation. Zero values take the defaults.
type Options struct {
	Width   int    `json:"width"`  // map size in squares (default 60×30)
	Height  int    `json:"height"` //
	Rooms   int    `json:"rooms"`  // how many rooms (default 8)
	Loops   int    `json:"loops"`  // extra corridors beyond what joins every room; -1 for none (default Rooms/4)
	MinRoom int    `json:"min"`    // smallest floor side (default 3)
	MaxRoom int    `json:"max"`    // largest floor side (default 10)
	Seed    uint64 `json:"seed"`   // the same seed and options give the same map
	// Entrance is "edge" (default): the room nearest the bottom edge, with a
	// corridor out to it; "room:N" to mark room N without one (G5); an
	// in-room kind such as "shaft"; or "room:N:KIND" (G24).
	Entrance string `json:"entrance"`
	// Ways asks for more ways in and out (G23): comma-separated kinds with
	// counts, like "edge:2,stairs-down,teleport".
	Ways string `json:"ways,omitempty"`

	// Room sizing (G8–G10). Zero values give v0.1's uniformly random rooms.
	Size    string  `json:"size,omitempty"`    // small, medium or large: sets MinRoom/MaxRoom/Fill left at zero
	Fill    float64 `json:"fill,omitempty"`    // 0..1: how much of its area a room takes; 0 for uniformly random
	Aspect  string  `json:"aspect,omitempty"`  // any (default), square, wide, tall, or a width÷height ratio like 1.5
	Hub     float64 `json:"hub,omitempty"`     // -1..1: big rooms toward the hub point (> 0) or away from it (< 0)
	HubFrom string  `json:"hubFrom,omitempty"` // center (default) or back: the middle of the top edge, away from the entrance

	// Hallway style (G11–G12). Nil means the default.
	Winding  *float64 `json:"winding,omitempty"`  // 0..1: 0 straight shots, 1 meandering switchbacks (default 0.2)
	Merge    *float64 `json:"merge,omitempty"`    // 0..1: how much corridors share routes (default 0.8)
	DeadEnds int      `json:"deadEnds,omitempty"` // short spurs that lead nowhere

	// Connectedness (G13–G14).
	Connect   *float64 `json:"connect,omitempty"`   // 0..1: share of neighbouring rooms joined beyond a tree; nil uses Loops
	Shortcuts int      `json:"shortcuts,omitempty"` // secret passages from the deepest rooms back toward the entrance
	Service   float64  `json:"service,omitempty"`   // 0..1: share of near-but-far room pairs given a servants' passage

	// Layout (G27): "" (or "rooms") for corridors, "saffron-city" for rooms
	// joined only by teleport pads.
	Layout   string   `json:"layout,omitempty"`
	OneWay   *float64 `json:"oneWay,omitempty"`   // saffron-city: 0..1, share of pad links that go one way only (default 0.1)
	TrapPads int      `json:"trapPads,omitempty"` // saffron-city: one-way pads back to the entrance room

	// Shape (G15, G17): "" (or "rect") for the whole map, or an outline the
	// rooms keep inside, as strictly as Strict says (default 1).
	Shape  string   `json:"shape,omitempty"`
	Strict *float64 `json:"strict,omitempty"`
	// Symmetry (G16): "" (or "none"), mirror-x, mirror-y, quad, rot2 or rot4.
	Symmetry string `json:"symmetry,omitempty"`
	mask     *shape // worked out from Shape by defaults
}

// Saffron is the teleport-only layout's name (G27).
const Saffron = "saffron-city"

// IsSaffron reports whether the map is the teleport-only layout.
func (o Options) IsSaffron() bool { return o.Layout == Saffron }

// Float is a helper for setting Winding and Merge.
func Float(v float64) *float64 { return &v }

// sizes are the --size presets: MinRoom, MaxRoom, Fill.
var sizes = map[string]struct {
	min, max int
	fill     float64
}{
	"small":  {2, 5, 0.4},
	"medium": {3, 10, 0},
	"large":  {5, 14, 0.75},
}

// ratio returns the width÷height ratio rooms aim for, if any (G9).
func (o Options) ratio() (float64, bool) {
	switch o.Aspect {
	case "", "any":
		return 0, false
	case "square":
		return 1, true
	case "wide":
		return 2, true
	case "tall":
		return 0.5, true
	}
	r, err := strconv.ParseFloat(o.Aspect, 64)
	return r, err == nil && r >= minRatio && r <= 1/minRatio
}

const minRatio = 0.2

// hubPoint is where --hub measures from (G10).
func (o Options) hubPoint() (float64, float64) {
	switch {
	case o.HubFrom == "back":
		return float64(o.Width) / 2, 0
	case o.mask != nil:
		return o.mask.cx, o.mask.cy // the middle of the shape
	}
	return float64(o.Width) / 2, float64(o.Height) / 2
}

// shapeFlags is the --shape, --symmetry and --strict part of the command
// line, if any.
func (o Options) shapeFlags() string {
	f := ""
	if o.Shape != "" {
		f += " --shape " + o.Shape
	}
	if o.Symmetry != "" {
		f += " --symmetry " + o.Symmetry
	}
	if f != "" {
		f += fmt.Sprintf(" --strict %g", *o.Strict)
	}
	return f
}

// Command is the dungen command line that makes this map again, with the key
// scale, so the inputs travel with the output (G1).
func (d *Dungeon) Command(scale int) string {
	o := d.Opts
	ways := ""
	if o.Ways != "" {
		ways = " --ways " + o.Ways
	}
	if o.IsSaffron() {
		return fmt.Sprintf("dungen --layout %s --seed %d --width %d --height %d --rooms %d --connect %g --one-way %g --trap-pads %d --min %d --max %d --fill %g --aspect %s --hub %g --hub-from %s%s --entrance %s%s --scale %d",
			o.Layout, d.Seed, o.Width, o.Height, o.Rooms, *o.Connect, *o.OneWay, o.TrapPads, o.MinRoom, o.MaxRoom, o.Fill, o.Aspect, o.Hub, o.HubFrom, o.shapeFlags(), o.Entrance, ways, scale)
	}
	connect := ""
	if o.Connect != nil {
		connect = fmt.Sprintf(" --connect %g", *o.Connect)
	}
	return fmt.Sprintf("dungen --seed %d --width %d --height %d --rooms %d --loops %d%s --min %d --max %d --fill %g --aspect %s --hub %g --hub-from %s%s --winding %g --merge %g --deadends %d --shortcuts %d --service %g --entrance %s%s --scale %d",
		d.Seed, o.Width, o.Height, o.Rooms, o.Loops, connect, o.MinRoom, o.MaxRoom, o.Fill, o.Aspect, o.Hub, o.HubFrom, o.shapeFlags(), *o.Winding, *o.Merge, o.DeadEnds, o.Shortcuts, o.Service, o.Entrance, ways, scale)
}

// Limits on Options.
const (
	MinSize, MaxWidth, MaxHeight = 12, 200, 100
	MaxRooms                     = 99
)

func (o *Options) defaults() error {
	if o.Width == 0 {
		o.Width = 60
	}
	if o.Height == 0 {
		o.Height = 30
	}
	if o.Rooms == 0 {
		o.Rooms = 8
	}
	if o.Size != "" {
		p, ok := sizes[o.Size]
		if !ok {
			return fmt.Errorf("size %q: use small, medium or large", o.Size)
		}
		if o.MinRoom == 0 {
			o.MinRoom = p.min
		}
		if o.MaxRoom == 0 {
			o.MaxRoom = max(p.max, o.MinRoom)
		}
		if o.Fill == 0 {
			o.Fill = p.fill
		}
	}
	if o.MinRoom == 0 {
		o.MinRoom = 3
	}
	if o.MaxRoom == 0 {
		o.MaxRoom = max(10, o.MinRoom)
	}
	if o.Aspect == "" {
		o.Aspect = "any"
	}
	if o.HubFrom == "" {
		o.HubFrom = "center"
	}
	if err := o.layoutDefaults(); err != nil {
		return err
	}
	if !o.IsSaffron() { // saffron-city has no corridors, so these stay unset
		if o.Winding == nil {
			o.Winding = Float(0.2)
		}
		if o.Merge == nil {
			o.Merge = Float(0.8)
		}
	}
	switch {
	case o.IsSaffron():
	case outOfRange(*o.Winding, 0, 1):
		return fmt.Errorf("winding %g: must be 0 to 1", *o.Winding)
	case outOfRange(*o.Merge, 0, 1):
		return fmt.Errorf("merge %g: must be 0 to 1", *o.Merge)
	}
	switch {
	case outOfRange(o.Fill, 0, 1):
		return fmt.Errorf("fill %g: must be 0 to 1", o.Fill)
	case outOfRange(o.Hub, -1, 1):
		return fmt.Errorf("hub %g: must be -1 to 1", o.Hub)
	case o.HubFrom != "center" && o.HubFrom != "back":
		return fmt.Errorf("hub-from %q: use center or back", o.HubFrom)
	case o.DeadEnds < 0 || o.DeadEnds > 50:
		return fmt.Errorf("deadends %d: must be 0 to 50", o.DeadEnds)
	case o.Connect != nil && outOfRange(*o.Connect, 0, 1):
		return fmt.Errorf("connect %g: must be 0 to 1", *o.Connect)
	case o.Shortcuts < 0 || o.Shortcuts > 20:
		return fmt.Errorf("shortcuts %d: must be 0 to 20", o.Shortcuts)
	case outOfRange(o.Service, 0, 1):
		return fmt.Errorf("service %g: must be 0 to 1", o.Service)
	}
	if _, ok := o.ratio(); !ok && o.Aspect != "any" {
		return fmt.Errorf("aspect %q: use any, square, wide, tall, or a ratio from %g to %g", o.Aspect, minRatio, 1/minRatio)
	}
	if o.Loops == 0 && o.Connect == nil && !o.IsSaffron() {
		o.Loops = o.Rooms / 4
	}
	if o.Entrance == "" {
		o.Entrance = "edge"
	}
	if _, _, err := parseEntrance(o.Entrance, o.Rooms); err != nil {
		return err
	}
	if _, n, err := parseWays(o.Ways); err != nil {
		return err
	} else if n+1 > MaxWays {
		return fmt.Errorf("ways %q: %d ways, but a map can have at most %d with the entrance", o.Ways, n, MaxWays-1)
	}
	switch {
	case o.Width < MinSize || o.Width > MaxWidth:
		return fmt.Errorf("width %d: must be %d to %d", o.Width, MinSize, MaxWidth)
	case o.Height < MinSize || o.Height > MaxHeight:
		return fmt.Errorf("height %d: must be %d to %d", o.Height, MinSize, MaxHeight)
	case o.Rooms < 1 || o.Rooms > MaxRooms:
		return fmt.Errorf("rooms %d: must be 1 to %d", o.Rooms, MaxRooms)
	case o.MinRoom < 2:
		return fmt.Errorf("min room %d: must be at least 2", o.MinRoom)
	case o.MaxRoom < o.MinRoom:
		return fmt.Errorf("max room %d is below min room %d", o.MaxRoom, o.MinRoom)
	case o.Loops < -1:
		return fmt.Errorf("loops %d: must be -1 (none) or more", o.Loops)
	}
	return o.shapeDefaults()
}

// shapeDefaults checks --shape and --strict and works out the mask (G15, G17).
func (o *Options) shapeDefaults() error {
	if o.Shape == "rect" {
		o.Shape = ""
	}
	if o.Symmetry == "none" {
		o.Symmetry = ""
	}
	if o.Shape == "" && o.Symmetry == "" {
		if o.Strict != nil {
			return fmt.Errorf("strict is for --shape or --symmetry")
		}
		o.mask = nil
		return nil
	}
	if o.Strict == nil {
		o.Strict = Float(1)
	}
	if outOfRange(*o.Strict, 0, 1) {
		return fmt.Errorf("strict %g: must be 0 to 1", *o.Strict)
	}
	if err := o.checkSymmetry(); err != nil {
		return err
	}
	var err error
	o.mask, err = newShape(*o)
	return err
}

// ErrNoRoom means the rooms asked for can't fit on the map.
var ErrNoRoom = errors.New("not enough space")

// Generate builds a dungeon. It is deterministic in o.
// Check reports whether o is a valid set of options, without generating:
// the CLI uses it to tell a bad flag (exit 2) from a map that doesn't fit
// (exit 1).
func (o Options) Check() error { return o.defaults() }

func Generate(o Options) (*Dungeon, error) {
	if err := o.defaults(); err != nil {
		return nil, err
	}
	rng := rand.New(rand.NewPCG(o.Seed, o.Seed^0x9e3779b97f4a7c15))
	d := &Dungeon{W: o.Width, H: o.Height, Seed: o.Seed, Opts: o, Cells: make([]Cell, o.Width*o.Height), owner: make([]int, o.Width*o.Height)}
	var sy *symmetry
	var root *node
	var leaves []*node
	var rooms []Rect
	var err error
	if o.Symmetry != "" {
		sy = newSymmetry(o)
		root, leaves, rooms, err = sy.rooms(rng, o)
	} else {
		root, leaves, rooms, err = plainRooms(rng, o)
	}
	if err != nil {
		return nil, err
	}
	d.rects = rooms
	if o.IsSaffron() {
		return d.saffron(rng, rooms)
	}
	d.halls = newHalls(rng, o, len(d.Cells))
	for i, r := range rooms {
		d.carveRoom(i, r)
	}
	if sy != nil {
		d.symCorridors(rng, sy, root, leaves, rooms)
	} else {
		joined := map[[2]int]bool{}
		link := func(a, b int) {
			d.dig(rng, rooms[a], rooms[b])
			joined[[2]int{min(a, b), max(a, b)}] = true
		}
		d.corridors(rng, root, leaves, rooms, o.Loops, joined, link)
		d.addDeadEnds(rng, o.DeadEnds)
	}
	d.number(rooms)
	if err := d.placeWays(rng); err != nil {
		return nil, err
	}
	if o.Shortcuts > 0 || o.Service > 0 {
		d.addShortcuts(rng, o.Shortcuts)
		d.addService(rng, o.Service)
		d.finish()
	}
	if err := d.placeInRoomWays(rng); err != nil {
		return nil, err
	}
	return d, nil
}

// plainRooms partitions the whole map and places a room in each leaf that
// has space for one.
func plainRooms(rng *rand.Rand, o Options) (*node, []*node, []Rect, error) {
	var fits func(x, y int) bool
	if o.mask != nil {
		fits = o.mask.roomFits
	}
	root, err := partition(rng, o, Rect{0, 0, o.Width, o.Height}, o.Rooms, fits)
	if err != nil {
		return nil, nil, nil, err
	}
	leaves, rooms := placeRooms(rng, o, root)
	return root, leaves, rooms, nil
}

// placeRooms puts a room in each leaf of root that has space for one, and
// returns those leaves and rooms.
func placeRooms(rng *rand.Rand, o Options, root *node) ([]*node, []Rect) {
	var leaves []*node
	for _, l := range root.leaves(nil) {
		l.room = -1
		if l.use {
			leaves = append(leaves, l)
		}
	}
	rooms := make([]Rect, len(leaves))
	for i, l := range leaves {
		rooms[i] = placeRoom(rng, l.area, o)
		l.room = i
	}
	return leaves, rooms
}

// corridors joins the rooms of a BSP tree: each split's halves, then
// --connect or --loops more.
func (d *Dungeon) corridors(rng *rand.Rand, root *node, leaves []*node, rooms []Rect, loops int, joined map[[2]int]bool, link func(a, b int)) {
	root.join(rooms, link)
	if c := d.Opts.Connect; c != nil && loops == 0 {
		d.connect(rng, leaves, joined, *c, link)
	} else {
		d.addLoops(rng, rooms, joined, max(loops, 0), link)
	}
}

// finish works out each room's doors and its depth from the entrance.
func (d *Dungeon) finish() {
	d.edgeWays = map[int]string{}
	for _, w := range d.Ways {
		if w.Kind == "edge" {
			d.edgeWays[w.Squares[0][1]*d.W+w.Squares[0][0]] = w.Label
		}
	}
	for i := range d.Rooms {
		d.Rooms[i].Doors = d.doors(i)
	}
	// Linked teleports count as a route for depth (G25).
	links := map[int][]int{}
	byLabel := map[string]Way{}
	for _, w := range d.Ways {
		byLabel[w.Label] = w
	}
	for _, w := range d.Ways {
		if o, ok := byLabel[w.Link]; ok && w.Kind == "teleport" {
			links[w.Room-1] = append(links[w.Room-1], o.Room)
		}
	}
	// So do saffron-city pads, in the directions they go (G27).
	for _, l := range d.Links {
		links[l.From-1] = append(links[l.From-1], l.To)
		if !l.OneWay {
			links[l.To-1] = append(links[l.To-1], l.From)
		}
	}
	for i := range d.Rooms {
		d.Rooms[i].Depth = -1
	}
	d.Rooms[d.Entrance].Depth = 0
	queue := []int{d.Entrance}
	for len(queue) > 0 {
		i := queue[0]
		queue = queue[1:]
		for _, x := range d.Rooms[i].Doors {
			if x.Kind != "" {
				continue // depth follows the main network only
			}
			for _, n := range x.To {
				if j := n - 1; d.Rooms[j].Depth < 0 {
					d.Rooms[j].Depth = d.Rooms[i].Depth + 1
					queue = append(queue, j)
				}
			}
		}
		for _, n := range links[i] {
			if j := n - 1; d.Rooms[j].Depth < 0 {
				d.Rooms[j].Depth = d.Rooms[i].Depth + 1
				queue = append(queue, j)
			}
		}
	}
}

// OnEdge reports whether x, y is on the edge of the map.
func (d *Dungeon) OnEdge(x, y int) bool { return x == 0 || y == 0 || x == d.W-1 || y == d.H-1 }

func (d *Dungeon) set(x, y int, c Cell, owner int) {
	d.Cells[y*d.W+x] = c
	d.owner[y*d.W+x] = owner
}

func (d *Dungeon) carveRoom(i int, r Rect) {
	for y := r.Y - 1; y <= r.Y+r.H; y++ {
		for x := r.X - 1; x <= r.X+r.W; x++ {
			if r.contains(x, y) {
				d.set(x, y, Floor, i)
			} else {
				d.set(x, y, Wall, i)
			}
		}
	}
}

// addLoops joins a few more pairs of nearby rooms, so the map isn't a pure
// tree and there's more than one way round.
func (d *Dungeon) addLoops(rng *rand.Rand, rooms []Rect, joined map[[2]int]bool, n int, link func(a, b int)) {
	type pair struct{ a, b, dist int }
	var cands []pair
	for a := range rooms {
		for b := a + 1; b < len(rooms); b++ {
			if !joined[[2]int{a, b}] {
				ax, ay := rooms[a].Center()
				bx, by := rooms[b].Center()
				cands = append(cands, pair{a, b, abs(ax-bx) + abs(ay-by)})
			}
		}
	}
	slices.SortStableFunc(cands, func(p, q pair) int { return p.dist - q.dist })
	cands = cands[:min(len(cands), 3*n)]
	for range n {
		if len(cands) == 0 {
			return
		}
		i := rng.IntN(len(cands))
		link(cands[i].a, cands[i].b)
		cands = slices.Delete(cands, i, i+1)
	}
}

// number sorts the rooms into reading order, numbers them, and works out
// which rooms each one's corridors reach.
func (d *Dungeon) number(rooms []Rect) {
	order := make([]int, len(rooms))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int {
		if rooms[a].Y != rooms[b].Y {
			return rooms[a].Y - rooms[b].Y
		}
		return rooms[a].X - rooms[b].X
	})
	num := make([]int, len(rooms))
	for n, i := range order {
		num[i] = n + 1
		d.Rooms = append(d.Rooms, Room{Rect: rooms[i], Num: n + 1})
	}
	for i := range d.owner {
		if c := d.Cells[i]; c == Wall || c == Floor || IsDoor(c) {
			d.owner[i] = num[d.owner[i]] - 1
		}
	}
	d.rects = make([]Rect, len(d.Rooms))
	for i, r := range d.Rooms {
		d.rects[i] = r.Rect
	}
}

// doors lists room i's doors clockwise, each with the rooms its corridor
// leads to: the other rooms whose doors are reached along corridors from it.
func (d *Dungeon) doors(i int) []Exit {
	r := d.Rooms[i].Rect
	var out []Exit
	visit := func(x, y int, side string) {
		if c := d.At(x, y); IsDoor(c) {
			to, via := d.reach(i, y*d.W+x)
			_, kind := passage(c)
			out = append(out, Exit{Kind: kind, Side: side, X: x, Y: y, To: to, Outside: len(via) > 0, Via: via})
		}
	}
	for x := r.X; x < r.X+r.W; x++ {
		visit(x, r.Y-1, "N")
	}
	for y := r.Y; y < r.Y+r.H; y++ {
		visit(r.X+r.W, y, "E")
	}
	for x := r.X + r.W - 1; x >= r.X; x-- {
		visit(x, r.Y+r.H, "S")
	}
	for y := r.Y + r.H - 1; y >= r.Y; y-- {
		visit(r.X-1, y, "W")
	}
	return out
}

// reach follows corridors from the door at p (of room i) and returns the
// numbers of the other rooms whose doors they reach, and the labels of the
// edge ways they reach.
func (d *Dungeon) reach(i, p int) (_ []int, via []string) {
	door := d.Cells[p]
	hall, _ := passage(door)
	seen := map[int]bool{p: true}
	queue := []int{p}
	found := map[int]bool{}
	for len(queue) > 0 {
		p := queue[0]
		queue = queue[1:]
		x, y := p%d.W, p/d.W
		for _, s := range steps {
			nx, ny := x+s[0], y+s[1]
			c := d.At(nx, ny)
			if b := d.At(nx+s[0], ny+s[1]); hall != Corridor && c == Corridor && (b == hall || b == door) {
				// A secret or servants' passage crossing a corridor (perhaps
				// right at its door): step over it.
				nx, ny = nx+s[0], ny+s[1]
				c = b
			}
			q := ny*d.W + nx
			if (c != hall && c != door) || seen[q] {
				continue
			}
			seen[q] = true
			if l, ok := d.edgeWays[q]; ok {
				via = append(via, l)
			}
			if c == door {
				if o := d.owner[q]; o != i {
					found[o+1] = true
				}
				continue // a door leads into its room, not further along
			}
			queue = append(queue, q)
		}
	}
	out := make([]int, 0, len(found))
	for n := range found {
		out = append(out, n)
	}
	slices.Sort(out)
	slices.Sort(via)
	return out, via
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// outOfRange reports whether v is outside [lo, hi], including NaN.
func outOfRange(v, lo, hi float64) bool { return !(v >= lo && v <= hi) }

// Owner returns the room (an index into Rooms) whose wall or door is at x, y,
// or -1 for any other square.
func (d *Dungeon) Owner(x, y int) int {
	if c := d.At(x, y); c != Wall && !IsDoor(c) {
		return -1
	}
	return d.owner[y*d.W+x]
}

// Horizontal reports whether the wall or door at x, y is in the top or bottom
// side of its room (false for the left and right sides, and other squares).
func (d *Dungeon) Horizontal(x, y int) bool {
	i := d.Owner(x, y)
	if i < 0 {
		return false
	}
	r := d.Rooms[i].Rect
	return y == r.Y-1 || y == r.Y+r.H
}
