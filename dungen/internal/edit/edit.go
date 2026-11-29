// Package edit is the editing core both dungen editors share (G20): a map
// being edited, its undo history, and saving. Every change goes through
// Apply, which records it in the map's edit list.
package edit

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/amoore877/public-projects/dungen/internal/dungeon"
)

// MaxUndo is how many steps undo keeps, as in dm-combat-tracker.
const MaxUndo = 100

// Session is a map open for editing.
type Session struct {
	Map   *dungeon.Dungeon
	Scale int    // feet per square, saved with the map
	Path  string // where Save writes
	undo  []*dungeon.Dungeon
	redo  []*dungeon.Dungeon
	dirty bool
}

// Open reads a saved map for editing.
func Open(path string) (*Session, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	d, scale, err := dungeon.Load(data)
	if err != nil {
		return nil, err
	}
	return &Session{Map: d, Scale: scale, Path: path}, nil
}

// New starts a session on a map that isn't saved yet.
func New(d *dungeon.Dungeon, scale int, path string) *Session {
	return &Session{Map: d, Scale: scale, Path: path, dirty: true}
}

// Apply makes an edit, keeping the map before it for undo. A refused edit
// changes nothing.
func (s *Session) Apply(e dungeon.Edit) error {
	before := s.Map.Clone()
	if err := s.Map.Apply(e); err != nil {
		return err
	}
	s.push(before)
	return nil
}

// push keeps a map for undo and clears redo.
func (s *Session) push(before *dungeon.Dungeon) {
	s.undo = append(s.undo, before)
	if len(s.undo) > MaxUndo {
		s.undo = s.undo[1:]
	}
	s.redo = nil
	s.dirty = true
}

// ApplyAll makes several edits as one undo step, such as a stroke of
// painted squares. Edits that are refused are skipped, and their errors
// returned; if none is made, nothing changes.
func (s *Session) ApplyAll(es []dungeon.Edit) (made int, refused []error) {
	before := s.Map.Clone()
	for _, e := range es {
		if err := s.Map.Apply(e); err != nil {
			refused = append(refused, err)
			continue
		}
		made++
	}
	if made > 0 {
		s.push(before)
	}
	return made, refused
}

// ErrNothing means there's nothing to undo or redo.
var ErrNothing = errors.New("nothing to undo")

// Undo goes back one edit.
func (s *Session) Undo() error {
	if len(s.undo) == 0 {
		return ErrNothing
	}
	s.redo = append(s.redo, s.Map)
	s.Map = s.undo[len(s.undo)-1]
	s.undo = s.undo[:len(s.undo)-1]
	s.dirty = true
	return nil
}

// Redo makes an undone edit again.
func (s *Session) Redo() error {
	if len(s.redo) == 0 {
		return errors.New("nothing to redo")
	}
	s.undo = append(s.undo, s.Map)
	s.Map = s.redo[len(s.redo)-1]
	s.redo = s.redo[:len(s.redo)-1]
	s.dirty = true
	return nil
}

// CanUndo and CanRedo say whether there's a step to go to.
func (s *Session) CanUndo() bool { return len(s.undo) > 0 }
func (s *Session) CanRedo() bool { return len(s.redo) > 0 }

// Dirty reports whether there are changes since the last save.
func (s *Session) Dirty() bool { return s.dirty }

// Save writes the map atomically: to a temporary file beside it, then
// renamed over it, so a crash never leaves half a map.
func (s *Session) Save() error {
	data, err := dungeon.Marshal(s.Map, s.Scale)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.Path), ".dungen-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // fails harmlessly once renamed
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), s.Path); err != nil {
		return err
	}
	s.dirty = false
	return nil
}
