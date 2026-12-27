package project

import (
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/google/uuid"
)

// DefaultWorkflowHistoryRetention bounds the number of unlabeled workflow
// revisions retained in SQLite while preserving all named checkpoints.
const DefaultWorkflowHistoryRetention = 100

// WorkflowCheckpoint is a named timeline/workflow snapshot that survives
// history pruning and application restarts.
type WorkflowCheckpoint struct {
	Name      string `json:"name"`
	Revision  int64  `json:"revision"`
	Note      string `json:"note,omitempty"`
	CreatedAt int64  `json:"createdAt"`
	Body      []byte `json:"-"`
}

// WorkflowRevision holds one persisted workflow revision snapshot.
type WorkflowRevision struct {
	Revision int64
	Body     []byte
}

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
	if DefaultWorkflowHistoryRetention > 0 {
		_, _ = tx.Exec("DELETE FROM workflows WHERE revision NOT IN (SELECT revision FROM workflows ORDER BY revision DESC LIMIT ?)", DefaultWorkflowHistoryRetention)
	}
	return expected + 1, tx.Commit()
}

// RecentWorkflowRevisions returns up to limit recent workflow revisions ordered
// oldest-to-newest so timeline undo can be hydrated after reopening a project.
func (s *Store) RecentWorkflowRevisions(limit int) ([]WorkflowRevision, error) {
	if limit <= 0 {
		limit = 50
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var exists bool
	if err := s.db.QueryRow("SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name='workflows')").Scan(&exists); err != nil {
		return nil, err
	}
	if !exists {
		return nil, nil
	}
	rows, err := s.db.Query("SELECT revision, body FROM (SELECT revision, body FROM workflows ORDER BY revision DESC LIMIT ?) ORDER BY revision ASC", limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WorkflowRevision
	for rows.Next() {
		var item WorkflowRevision
		if err := rows.Scan(&item.Revision, &item.Body); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Store) ensureCheckpointsTable(tx *sql.Tx) error {
	_, err := tx.Exec(`CREATE TABLE IF NOT EXISTS workflow_checkpoints(
		name TEXT PRIMARY KEY,
		revision INTEGER NOT NULL,
		note TEXT NOT NULL DEFAULT '',
		created_at INTEGER NOT NULL,
		body BLOB NOT NULL
	)`)
	return err
}

// SaveCheckpoint stores or updates a named workflow/timeline checkpoint.
func (s *Store) SaveCheckpoint(name, note string, revision int64, raw []byte) (WorkflowCheckpoint, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 120 {
		return WorkflowCheckpoint{}, errors.New("checkpoint name must be 1..120 characters")
	}
	if !json.Valid(raw) {
		return WorkflowCheckpoint{}, errors.New("invalid checkpoint workflow JSON")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return WorkflowCheckpoint{}, err
	}
	defer tx.Rollback()
	if err := s.ensureCheckpointsTable(tx); err != nil {
		return WorkflowCheckpoint{}, err
	}
	now := time.Now().UTC().Unix()
	cp := WorkflowCheckpoint{Name: name, Revision: revision, Note: strings.TrimSpace(note), CreatedAt: now, Body: append([]byte(nil), raw...)}
	if _, err := tx.Exec(`INSERT INTO workflow_checkpoints(name, revision, note, created_at, body)
		VALUES(?, ?, ?, ?, ?)
		ON CONFLICT(name) DO UPDATE SET revision=excluded.revision, note=excluded.note, created_at=excluded.created_at, body=excluded.body`,
		cp.Name, cp.Revision, cp.Note, cp.CreatedAt, cp.Body); err != nil {
		return WorkflowCheckpoint{}, err
	}
	return cp, tx.Commit()
}

// ListCheckpoints returns all named checkpoints ordered newest-first.
func (s *Store) ListCheckpoints() ([]WorkflowCheckpoint, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var exists bool
	if err := s.db.QueryRow("SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name='workflow_checkpoints')").Scan(&exists); err != nil {
		return nil, err
	}
	if !exists {
		return nil, nil
	}
	rows, err := s.db.Query("SELECT name, revision, note, created_at FROM workflow_checkpoints ORDER BY created_at DESC, name ASC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WorkflowCheckpoint
	for rows.Next() {
		var cp WorkflowCheckpoint
		if err := rows.Scan(&cp.Name, &cp.Revision, &cp.Note, &cp.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, cp)
	}
	return out, rows.Err()
}

// GetCheckpoint loads a named checkpoint including its serialized graph body.
func (s *Store) GetCheckpoint(name string) (WorkflowCheckpoint, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return WorkflowCheckpoint{}, errors.New("checkpoint name is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var exists bool
	if err := s.db.QueryRow("SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name='workflow_checkpoints')").Scan(&exists); err != nil {
		return WorkflowCheckpoint{}, err
	}
	if !exists {
		return WorkflowCheckpoint{}, sql.ErrNoRows
	}
	var cp WorkflowCheckpoint
	err := s.db.QueryRow("SELECT name, revision, note, created_at, body FROM workflow_checkpoints WHERE name=?", name).
		Scan(&cp.Name, &cp.Revision, &cp.Note, &cp.CreatedAt, &cp.Body)
	return cp, err
}

// DeleteCheckpoint removes a named checkpoint.
func (s *Store) DeleteCheckpoint(name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("checkpoint name is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var exists bool
	if err := s.db.QueryRow("SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name='workflow_checkpoints')").Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return sql.ErrNoRows
	}
	res, err := s.db.Exec("DELETE FROM workflow_checkpoints WHERE name=?", name)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return sql.ErrNoRows
	}
	return nil
}
