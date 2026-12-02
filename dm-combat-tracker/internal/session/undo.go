package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/amoore877/public-projects/dm-combat-tracker/internal/combat"
	"github.com/amoore877/public-projects/dm-combat-tracker/internal/journal"
)

// UndoLimit is how many steps Undo can go back (D40).
const UndoLimit = 100

var (
	ErrNothingToUndo = errors.New("nothing to undo")
	ErrNothingToRedo = errors.New("nothing to redo")
	ErrNoBookmark    = errors.New("no bookmark")
)

// step is one change the DM made: one successful Apply that emitted events
// (D39, D40), or a labelled bookmark when mark is non-empty (D88).
type step struct {
	before, after []byte         // the encounter as JSON, either side of the change
	events        []combat.Event // what the change emitted, for the UI to describe
	logged        []string       // the log lines it wrote (journal.Texts); nil if none
	mark          string         // bookmark label (BM1, D88); empty for normal changes
}

func snapshot(enc *combat.Encounter) []byte {
	data, err := json.Marshal(enc)
	if err != nil {
		// The encounter is plain data that Save writes after every change;
		// failing here means a programming error, not a bad file.
		panic(fmt.Sprintf("snapshot encounter: %v", err))
	}
	return data
}

// record keeps a step for undo. A change that ends combat clears the
// history instead (D43). When merge is true and a prior step exists, the new
// events and after-snapshot fold into it (D59).
func (s *Session) record(st step, ended, merge bool) {
	s.redo = nil
	if ended {
		s.undo = nil
		return
	}
	if merge && len(s.undo) > 0 && s.undo[len(s.undo)-1].mark == "" {
		top := &s.undo[len(s.undo)-1]
		top.after = st.after
		top.events = append(top.events, st.events...)
		top.logged = append(top.logged, st.logged...)
		return
	}
	s.undo = append(s.undo, st)
	if len(s.undo) > UndoLimit {
		s.undo = append([]step(nil), s.undo[len(s.undo)-UndoLimit:]...)
	}
}

// UndoDepth reports how many undoable and redoable changes are on the stack
// (excluding bookmark markers).
func (s *Session) UndoDepth() (undo, redo int) {
	for _, st := range s.undo {
		if st.mark == "" {
			undo++
		}
	}
	for _, st := range s.redo {
		if st.mark == "" {
			redo++
		}
	}
	return undo, redo
}

// Mark places a labelled bookmark at the current point in undo history and
// writes a heading in the combat log (BM1, D88).
func (s *Session) Mark(label string) (Outcome, error) {
	label = strings.TrimSpace(label)
	if label == "" {
		return Outcome{}, fmt.Errorf("%w: bookmark label is required", combat.ErrInvalid)
	}
	hadLog := s.enc.LogPath != ""
	s.bindLog()
	snap := snapshot(s.enc)
	s.record(step{before: snap, after: snap, mark: label}, false, false)

	var out Outcome
	if !hadLog {
		out.SaveErr = s.save()
	}
	meta := s.enc.Meta()
	out.Logged, out.LogErr = s.logWith(func(w *journal.Writer) error {
		return w.Heading(meta, "🔖 "+label)
	})
	return out, nil
}

// Marks lists the bookmark labels currently in undo history, newest first (BM3).
func (s *Session) Marks() []string {
	var out []string
	for i := len(s.undo) - 1; i >= 0; i-- {
		if s.undo[i].mark != "" {
			out = append(out, s.undo[i].mark)
		}
	}
	return out
}

// Back undoes every step down to the latest bookmark (or the latest bookmark
// matching prefix, case-insensitively) as one batch, leaving the bookmark in
// place so a second Back steps to the bookmark before it (BM2, D88).
func (s *Session) Back(prefix string) (label string, count int, out Outcome, err error) {
	q := strings.ToLower(strings.TrimSpace(prefix))
	idx := -1
	hasRealAbove := false
	topMark := ""

	if q == "" {
		for i := len(s.undo) - 1; i >= 0; i-- {
			st := s.undo[i]
			if st.mark != "" {
				if hasRealAbove {
					idx = i
					break
				}
				if topMark == "" {
					topMark = st.mark
				}
				continue
			}
			hasRealAbove = true
		}
		if idx < 0 {
			if topMark != "" {
				return "", 0, Outcome{}, fmt.Errorf("already at bookmark %q (no earlier bookmark)", topMark)
			}
			return "", 0, Outcome{}, fmt.Errorf("%w (or it fell off the %d-step undo limit)", ErrNoBookmark, UndoLimit)
		}
	} else {
		for i := len(s.undo) - 1; i >= 0; i-- {
			st := s.undo[i]
			if st.mark != "" && strings.HasPrefix(strings.ToLower(st.mark), q) {
				idx = i
				break
			}
			if st.mark == "" {
				hasRealAbove = true
			}
		}
		if idx < 0 {
			return "", 0, Outcome{}, fmt.Errorf("%w matching %q (or it fell off the %d-step undo limit)", ErrNoBookmark, strings.TrimSpace(prefix), UndoLimit)
		}
		if !hasRealAbove {
			return "", 0, Outcome{}, fmt.Errorf("already at bookmark %q", s.undo[idx].mark)
		}
	}

	label = s.undo[idx].mark
	targetSnap := s.undo[idx].after
	for i := len(s.undo) - 1; i > idx; i-- {
		st := s.undo[i]
		s.redo = append(s.redo, st)
		if st.mark == "" {
			count++
		}
	}
	s.undo = s.undo[:idx+1]

	out = Outcome{Undid: true}
	unit := "changes"
	if count == 1 {
		unit = "change"
	}
	meta := s.enc.Meta()
	text := fmt.Sprintf("↶ Back to 🔖 %s (%d %s)", label, count, unit)
	out.Logged, out.LogErr = s.logWith(func(w *journal.Writer) error { return w.Entry(meta, text) })
	out.SaveErr = s.restore(targetSnap)
	return label, count, out, nil
}

// Undo puts the encounter back as it was before the last change (UR1). If
// that change wrote log lines, an "Undone: …" line says so (D42). The state
// is saved as after any change. The Outcome's Events are the undone
// change's, so the UI can name it; Undid is set.
func (s *Session) Undo() (Outcome, error) {
	u, _ := s.UndoDepth()
	if u == 0 {
		return Outcome{}, ErrNothingToUndo
	}
	for len(s.undo) > 0 && s.undo[len(s.undo)-1].mark != "" {
		s.redo = append(s.redo, s.undo[len(s.undo)-1])
		s.undo = s.undo[:len(s.undo)-1]
	}
	st := s.undo[len(s.undo)-1]
	s.undo = s.undo[:len(s.undo)-1]

	out := Outcome{Events: st.events, Undid: true}
	if len(st.logged) > 0 {
		text := "Undone: " + st.logged[0]
		if n := len(st.logged) - 1; n > 0 {
			text += fmt.Sprintf(" (+%d more)", n)
		}
		meta := s.enc.Meta()
		out.Logged, out.LogErr = s.logWith(func(w *journal.Writer) error { return w.Entry(meta, text) })
	}
	out.SaveErr = s.restore(st.before)
	s.redo = append(s.redo, st)
	return out, nil
}

// Redo makes the last undone change again (UR2), writing its log lines
// again marked "(redone)" (D42).
func (s *Session) Redo() (Outcome, error) {
	_, r := s.UndoDepth()
	if r == 0 {
		return Outcome{}, ErrNothingToRedo
	}
	for len(s.redo) > 0 && s.redo[len(s.redo)-1].mark != "" {
		s.undo = append(s.undo, s.redo[len(s.redo)-1])
		s.redo = s.redo[:len(s.redo)-1]
	}
	st := s.redo[len(s.redo)-1]
	s.redo = s.redo[:len(s.redo)-1]

	out := Outcome{Events: st.events, Redid: true}
	if len(st.logged) > 0 {
		at := s.cfg.Clock()
		out.Logged, out.LogErr = s.logWith(func(w *journal.Writer) error { return w.WriteRedone(st.events, at) })
	}
	out.SaveErr = s.restore(st.after)
	s.undo = append(s.undo, st)
	// Undo moved any bookmarks above this step onto redo before the step
	// itself, so they now sit on top of redo: put them back after it.
	for len(s.redo) > 0 && s.redo[len(s.redo)-1].mark != "" {
		s.undo = append(s.undo, s.redo[len(s.redo)-1])
		s.redo = s.redo[:len(s.redo)-1]
	}
	return out, nil
}

// restore replaces the encounter with a snapshot and saves it. A log file
// once bound stays bound, so lines after an undo land in the same file.
func (s *Session) restore(data []byte) error {
	var enc combat.Encounter
	if err := json.Unmarshal(data, &enc); err != nil {
		panic(fmt.Sprintf("restore encounter: %v", err)) // our own snapshot
	}
	enc.SetClock(s.cfg.Clock)
	if enc.LogPath == "" {
		enc.LogPath = s.enc.LogPath
	}
	s.enc = &enc
	if s.log != nil {
		s.log.Resync(journal.ResumeFor(s.enc))
	}
	return s.save()
}

// logWith runs write on the log, opening it first if needed. It reports
// whether the write happened.
func (s *Session) logWith(write func(*journal.Writer) error) (bool, error) {
	if s.enc.LogPath == "" {
		return false, nil
	}
	if s.log == nil {
		w, err := journal.Open(s.enc.LogPath, journal.ResumeFor(s.enc))
		if err != nil {
			return false, err
		}
		s.log = w
	}
	if err := write(s.log); err != nil {
		s.closeLog()
		return false, err
	}
	return true, nil
}
