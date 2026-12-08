package store

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/nuts-and-bytes/rex-harness/internal/model"
)

func DefaultPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "rex", "hub.json")
}

func NewEmpty() *model.HubState {
	return &model.HubState{
		Version:     1,
		Folders:     []model.Folder{},
		Assignments: map[string]string{},
		Aliases:     map[string]string{},
		Pinned:      map[string]bool{},
		Archived:    map[string]bool{},
		Bindings:    map[string]model.PaneBinding{},
	}
}

func Load(path string) (*model.HubState, error) {
	if path == "" {
		path = DefaultPath()
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return NewEmpty(), nil
		}
		return NewEmpty(), err
	}
	st := NewEmpty()
	if err := json.Unmarshal(data, st); err != nil {
		return NewEmpty(), err
	}
	if st.Assignments == nil {
		st.Assignments = map[string]string{}
	}
	if st.Aliases == nil {
		st.Aliases = map[string]string{}
	}
	if st.Pinned == nil {
		st.Pinned = map[string]bool{}
	}
	if st.Archived == nil {
		st.Archived = map[string]bool{}
	}
	if st.Bindings == nil {
		st.Bindings = map[string]model.PaneBinding{}
	}
	return st, nil
}

// Save writes ~/.config/rex/hub.json atomically via temp file + rename.
func Save(path string, st *model.HubState) error {
	if path == "" {
		path = DefaultPath()
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func NewFolderID() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return "proj-" + hex.EncodeToString(b[:])
}
