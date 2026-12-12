package project

import (
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"

	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/google/uuid"
)

// Workflow revisions are independent of subtitle undo and the saved-file flag.
// A zero revision reads the head, including on pre-studio projects.
func (s *Store) Workflow(revision int64) (int64, []byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var exists bool
	if err := s.db.QueryRow("SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name='workflows')").Scan(&exists); err != nil {
		return 0, nil, err
	}
	if !exists && revision == 0 {
		return 0, nil, nil
	}
	if !exists {
		return 0, nil, sql.ErrNoRows
	}
	var raw []byte
	var rev int64
	err := s.db.QueryRow("SELECT revision,body FROM workflows WHERE ?=0 OR revision=? ORDER BY revision DESC LIMIT 1", revision, revision).Scan(&rev, &raw)
	return rev, raw, err
}

// SaveWorkflow appends a snapshot only if the author still owns the head.
// The optional table needs no rewrite of existing subtitle data.
func (s *Store) SaveWorkflow(expected int64, raw []byte) (int64, error) {
	if !json.Valid(raw) {
		return 0, errors.New("invalid workflow JSON")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var exists bool
	if err := s.db.QueryRow("SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name='workflows')").Scan(&exists); err != nil {
		return 0, err
	}
	if !exists {
		if expected != 0 {
			return 0, errors.New(locales.ErrRevisionConflict())
		}
		backup := filepath.Join(s.path, "originals", "before-workflow-"+uuid.NewString()+".sqlite")
		if _, err := s.db.Exec("VACUUM INTO ?", backup); err != nil {
			return 0, err
		}
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if !exists {
		if _, err = tx.Exec("CREATE TABLE workflows(revision INTEGER PRIMARY KEY, body BLOB NOT NULL)"); err != nil {
			return 0, err
		}
	}
	res, err := tx.Exec("INSERT INTO workflows SELECT ?,? WHERE (SELECT COALESCE(MAX(revision),0) FROM workflows)=?", expected+1, raw, expected)
	if err != nil {
		return 0, err
	}
	if count, err := res.RowsAffected(); err != nil || count != 1 {
		return 0, errors.New(locales.ErrRevisionConflict())
	}
	return expected + 1, tx.Commit()
}
