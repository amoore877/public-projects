// Command tables rolls on random tables kept as YAML or JSON files.
//
//	tables [--dir DIR]                         browse and roll in the terminal UI
//	tables roll NAME [--seed N] [--times K]    roll from the command line
//	tables check [DIR]                         check every table strictly
//	tables list                                list the tables
package main

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"

	tea "charm.land/bubbletea/v2"

	"github.com/amoore877/public-projects/tables/internal/table"
	"github.com/amoore877/public-projects/tables/internal/tui"
)

const version = "0.1.0"

const usage = `tables ` + version + ` - roll on random tables kept as YAML or JSON files

Usage:
  tables [--dir DIR]                     browse and roll in the terminal UI
  tables roll NAME [flags]               roll on a table
      --seed N     seed the dice, for a repeatable result
      --times K    roll K times (default 1)
      --tree       show how each result was built
  tables check [DIR]                     check every table; exit 1 on problems
  tables list                            list the tables
  tables version

Every command takes --dir DIR, the folder of tables. Without it, tables uses
$TABLES_DIR, else ./tables if that folder exists, else the current folder.
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		switch args[0] {
		case "-h", "--help", "help":
			fmt.Fprint(stdout, usage)
			return 0
		case "--version", "version":
			fmt.Fprintln(stdout, "tables", version)
			return 0
		}
	}
	cmd := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, args = args[0], args[1:]
	}
	switch cmd {
	case "", "tui":
		return runTUI(args, stdout, stderr)
	case "roll":
		return runRoll(args, stdout, stderr)
	case "check":
		return runCheck(args, stdout, stderr)
	case "list", "ls":
		return runList(args, stdout, stderr)
	}
	fmt.Fprintf(stderr, "tables: unknown command %q\n\n%s", cmd, usage)
	return 2
}

// parse parses flags that may come before or after the positional
// arguments ("roll npc --seed 3" and "roll --seed 3 npc" both work).
func parse(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		if fs.NArg() == 0 {
			return pos, nil
		}
		pos = append(pos, fs.Arg(0))
		args = fs.Args()[1:]
	}
}

func newFlags(name string, stderr io.Writer) (*flag.FlagSet, *string) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {}
	dir := fs.String("dir", "", "folder of table files")
	return fs, dir
}

func defaultDir(dir string) string {
	if dir != "" {
		return dir
	}
	if d := os.Getenv("TABLES_DIR"); d != "" {
		return d
	}
	if st, err := os.Stat("tables"); err == nil && st.IsDir() {
		return "tables"
	}
	return "."
}

func load(dir string, stderr io.Writer) (*table.Set, bool) {
	s, err := table.Load(dir)
	if err != nil {
		var es table.Errors
		if errors.As(err, &es) {
			fmt.Fprintln(stderr, es.Error())
			fmt.Fprintf(stderr, "%d problem%s in %s\n", len(es), plural(len(es)), dir)
		} else {
			fmt.Fprintln(stderr, "tables:", err)
		}
		return nil, false
	}
	return s, true
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

func runRoll(args []string, stdout, stderr io.Writer) int {
	fs, dir := newFlags("roll", stderr)
	seedStr := fs.String("seed", "", "seed for repeatable rolls")
	times := fs.Int("times", 1, "how many results")
	tree := fs.Bool("tree", false, "show the expansion tree")
	pos, err := parse(fs, args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprint(stdout, usage)
			return 0
		}
		return 2
	}
	if len(pos) != 1 {
		fmt.Fprintln(stderr, "tables roll: give one table name (see tables list)")
		return 2
	}
	if *times < 1 || *times > 10000 {
		fmt.Fprintln(stderr, "tables roll: --times should be 1 to 10000")
		return 2
	}
	seed, err := parseSeed(*seedStr)
	if err != nil {
		fmt.Fprintln(stderr, "tables roll:", err)
		return 2
	}
	s, ok := load(defaultDir(*dir), stderr)
	if !ok {
		return 1
	}
	r := table.NewRand(seed)
	for i := range *times {
		n, err := s.Roll(pos[0], r)
		if err != nil {
			fmt.Fprintln(stderr, "tables roll:", err)
			return 1
		}
		if *tree {
			if i > 0 {
				fmt.Fprintln(stdout)
			}
			for _, row := range table.Flatten(n) {
				fmt.Fprintln(stdout, row.Prefix+row.Describe(s))
			}
			continue
		}
		fmt.Fprintln(stdout, n.Text())
	}
	if *seedStr == "" {
		fmt.Fprintf(stderr, "seed: %d\n", seed)
	}
	return 0
}

func parseSeed(s string) (uint64, error) {
	if s == "" {
		var b [8]byte
		_, _ = rand.Read(b[:])
		return binary.LittleEndian.Uint64(b[:]), nil
	}
	v, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("--seed %q should be a whole number", s)
	}
	return v, nil
}

func runCheck(args []string, stdout, stderr io.Writer) int {
	fs, dir := newFlags("check", stderr)
	pos, err := parse(fs, args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprint(stdout, usage)
			return 0
		}
		return 2
	}
	d := *dir
	switch {
	case len(pos) == 1 && d == "":
		d = pos[0]
	case len(pos) > 0:
		fmt.Fprintln(stderr, "tables check: give one folder")
		return 2
	}
	d = defaultDir(d)
	s, ok := load(d, stderr)
	if !ok {
		return 1
	}
	n := len(s.Names())
	fmt.Fprintf(stdout, "ok: %d table%s in %s\n", n, plural(n), d)
	return 0
}

func runList(args []string, stdout, stderr io.Writer) int {
	fs, dir := newFlags("list", stderr)
	pos, err := parse(fs, args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprint(stdout, usage)
			return 0
		}
		return 2
	}
	if len(pos) > 0 {
		fmt.Fprintln(stderr, "tables list: takes no arguments (use --dir)")
		return 2
	}
	s, ok := load(defaultDir(*dir), stderr)
	if !ok {
		return 1
	}
	w := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "NAME\tKIND\tENTRIES\tTITLE")
	for _, name := range s.Names() {
		t, _ := s.Table(name)
		title := t.Title
		if title == t.Name {
			title = ""
		}
		fmt.Fprintf(w, "%s\t%s\t%d\t%s\n", t.Name, t.Kind(), len(t.Entries), title)
	}
	w.Flush()
	return 0
}

func runTUI(args []string, stdout, stderr io.Writer) int {
	fs, dir := newFlags("tables", stderr)
	seedStr := fs.String("seed", "", "seed for repeatable rolls")
	pos, err := parse(fs, args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprint(stdout, usage)
			return 0
		}
		return 2
	}
	if len(pos) > 0 {
		fmt.Fprintf(stderr, "tables: unknown command %q\n\n%s", pos[0], usage)
		return 2
	}
	seed, err := parseSeed(*seedStr)
	if err != nil {
		fmt.Fprintln(stderr, "tables:", err)
		return 2
	}
	d := defaultDir(*dir)
	s, ok := load(d, stderr)
	if !ok {
		return 1
	}
	m := tui.New(s, d, seed)
	if _, err := tea.NewProgram(m).Run(); err != nil {
		fmt.Fprintln(stderr, "tables:", err)
		return 1
	}
	return 0
}
