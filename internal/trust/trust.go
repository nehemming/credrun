// Package trust records which project files the user has approved.
//
// Approval covers a file's exact content, so a change needs approval again.
package trust

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"

	"github.com/nehemming/credrun/internal/atomicfile"
	"github.com/nehemming/credrun/internal/privatefile"
)

// Store is a file that records approvals.
type Store struct {
	path string
}

// NewStore returns the store kept in the file at path, which need not exist yet.
func NewStore(path string) *Store {
	return &Store{path: path}
}

// Trusted reports whether the project file was approved with this digest.
func (s *Store) Trusted(project, digest string) (bool, error) {
	approved, err := s.load()
	if err != nil {
		return false, err
	}

	return digest != "" && approved[project] == digest, nil
}

// Add approves the project file with this digest.
func (s *Store) Add(project, digest string) error {
	approved, err := s.load()
	if err != nil {
		return err
	}

	approved[project] = digest

	return s.save(approved)
}

// ErrNotApproved reports that there is no approval to withdraw.
var ErrNotApproved = errors.New("was not approved")

// Remove withdraws approval of the project file.
func (s *Store) Remove(project string) error {
	approved, err := s.load()
	if err != nil {
		return err
	}

	if _, found := approved[project]; !found {
		return fmt.Errorf("%s %w", project, ErrNotApproved)
	}

	delete(approved, project)

	return s.save(approved)
}

func (s *Store) load() (map[string]string, error) {
	approved := map[string]string{}

	data, err := privatefile.Read(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return approved, nil
	}

	if err != nil {
		return nil, fmt.Errorf("read approvals: %w", err)
	}

	if err := json.Unmarshal(data, &approved); err != nil {
		return nil, fmt.Errorf("read approvals in %s: %w", s.path, err)
	}

	if approved == nil { // the file holds null
		approved = map[string]string{}
	}

	return approved, nil
}

func (s *Store) save(approved map[string]string) error {
	data, err := json.MarshalIndent(approved, "", "  ")
	if err != nil {
		return fmt.Errorf("encode approvals: %w", err)
	}

	if err := atomicfile.Write(s.path, append(data, '\n')); err != nil {
		return fmt.Errorf("save approvals: %w", err)
	}

	return nil
}
