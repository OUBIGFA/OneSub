// Package project owns durable edits. The frontend never writes the database.
package project

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/apperr"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/google/uuid"
	_ "modernc.org/sqlite"
)

const schemaVersion = 3
const maxSafeTime = int64(9007199254740991)

// ErrInvalidEdit distinguishes rejected input from persistence failures. The
// editor may restore invalid input on blur, but must retain an unwritten draft.
var ErrInvalidEdit = errors.New("invalid subtitle edit")

type Manifest struct {
	Schema       int    `json:"schema"`
	ID           string `json:"id"`
	Name         string `json:"name"`
	MediaPath    string `json:"mediaPath"`
	SubtitlePath string `json:"subtitlePath"`
	SourceSHA256 string `json:"sourceSha256"`
}
type Snapshot struct {
	Manifest       Manifest          `json:"manifest"`
	Path           string            `json:"path"`
	Revision       int64             `json:"revision"`
	Document       subtitle.Document `json:"document"`
	SourceDocument subtitle.Document `json:"sourceDocument"`
	CanUndo        bool              `json:"canUndo"`
	CanRedo        bool              `json:"canRedo"`
}

type Store struct {
	mu       sync.Mutex
	db       *sql.DB
	lock     *os.File
	path     string
	manifest Manifest
}

// TrackDocument separates the original segmentation from the rebuilt source
// and translation. The fallback supports snapshots created by older clients.
func (s Snapshot) TrackDocument(track int) subtitle.Document {
	if track == 0 && s.SourceDocument.Cues != nil {
		return s.SourceDocument
	}
	return s.Document
}

// OutputTrack selects the same timeline for rendering and issue navigation.
// Bilingual output pairs the working source with its translation, never raw cues.
func (s Snapshot) OutputTrack(options subtitle.OutputOptions) int {
	if options.Normalized().Mode == "source" && options.SourceTrack == "original" {
		return 0
	}
	return 1
}

func (s Snapshot) OutputDocument(options subtitle.OutputOptions) subtitle.Document {
	return s.TrackDocument(s.OutputTrack(options))
}

// Create reserves a new directory; existing projects and their sources are never
// overwritten. The original subtitle is copied byte for byte before edits exist.
func Create(path, mediaPath, sourcePath string, doc subtitle.Document, displayName ...string) (*Store, error) {
	path, err := localPath(path)
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(filepath.Ext(path), ".onesub") {
		return nil, errors.New(locales.ErrProjectExtension())
	}
	// Reject unreadable or oversized input before reserving the project. This
	// also leaves the requested name available when the user fixes the input.
	var source []byte
	if sourcePath != "" {
		source, err = readSource(sourcePath)
		if err != nil {
			return nil, err
		}
	}
	if err := os.Mkdir(path, 0700); err != nil {
		return nil, apperr.Wrap(locales.ErrProjectExists(err.Error()), err)
	}
	manifest := Manifest{Schema: schemaVersion, ID: uuid.NewString(), Name: strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)), MediaPath: mediaPath, SubtitlePath: sourcePath}
	if len(displayName) > 0 && strings.TrimSpace(displayName[0]) != "" {
		manifest.Name = displayName[0]
	}
	if err = os.Mkdir(filepath.Join(path, "originals"), 0700); err != nil {
		return nil, err
	}
	if sourcePath != "" {
		hash := sha256.Sum256(source)
		manifest.SourceSHA256 = hex.EncodeToString(hash[:])
		if err = os.WriteFile(filepath.Join(path, "originals", "source"+filepath.Ext(sourcePath)), source, 0600); err != nil {
			return nil, err
		}
	}
	raw, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return nil, err
	}
	if err = os.WriteFile(filepath.Join(path, "project.json"), raw, 0600); err != nil {
		return nil, err
	}
	s, err := connect(path, manifest, true)
	if err != nil {
		return nil, err
	}
	if err = s.initialize(doc); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

// readSource checks size before allocation and bounds reads if the source
// grows after Stat. The immutable copy and its digest use these same bytes.
func readSource(path string) ([]byte, error) {
	const limit = 64 * 1024 * 1024
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if info.Size() > limit {
		return nil, errors.New(locales.ErrProjectSourceSize())
	}
	raw, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > limit {
		return nil, errors.New(locales.ErrProjectSourceSize())
	}
	return raw, nil
}

func localPath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	// UNC paths are not reliable WAL/lock locations. Sync-provider detection is a
	// separate UI warning; this does not claim to detect every remote filesystem.
	if strings.HasPrefix(abs, `\\`) {
		return "", errors.New(locales.ErrProjectNetwork())
	}
	return abs, nil
}

func Open(path string) (*Store, error) {
	path, err := localPath(path)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(filepath.Join(path, "project.json"))
	if err != nil {
		return nil, err
	}
	var m Manifest
	if err = json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	// No migration is attempted on an unknown schema; the existing files stay intact.
	if (m.Schema < 1 || m.Schema > schemaVersion) || m.ID == "" {
		return nil, errors.New(locales.ErrProjectVersion())
	}
	s, err := connect(path, m, false)
	if err != nil {
		return nil, err
	}
	if m.Schema == 1 {
		if err = s.upgradeOriginalTrack(); err != nil {
			s.Close()
			return nil, err
		}
	}
	if m.Schema < 3 {
		if err = s.upgradeSpeakers(); err != nil {
			s.Close()
			return nil, err
		}
	}
	if _, err = s.Snapshot(); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

func connect(path string, m Manifest, create bool) (*Store, error) {
	lock, err := acquireLock(filepath.Join(path, "writer.lock"))
	if err != nil {
		return nil, apperr.Wrap(locales.ErrProjectLocked(err.Error()), err)
	}
	dbPath := filepath.Join(path, "project.sqlite")
	if !create {
		if _, err = os.Stat(dbPath); err != nil {
			lock.Close()
			return nil, err
		}
	}
	db, err := sql.Open("sqlite", filepath.ToSlash(dbPath))
	if err != nil {
		lock.Close()
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db, lock: lock, path: path, manifest: m}
	for _, p := range []string{"PRAGMA journal_mode=WAL", "PRAGMA synchronous=FULL", "PRAGMA foreign_keys=ON", "PRAGMA busy_timeout=5000"} {
		if _, err = db.Exec(p); err != nil {
			s.Close()
			return nil, err
		}
	}
	return s, nil
}

func (s *Store) initialize(doc subtitle.Document) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.Exec(`CREATE TABLE state (singleton INTEGER PRIMARY KEY CHECK(singleton=1), revision INTEGER NOT NULL, cursor INTEGER NOT NULL, format TEXT NOT NULL, original TEXT NOT NULL);
 CREATE TABLE cues (id TEXT PRIMARY KEY, position INTEGER UNIQUE NOT NULL, body TEXT NOT NULL);
 CREATE TABLE source_cues (id TEXT PRIMARY KEY, position INTEGER UNIQUE NOT NULL, body TEXT NOT NULL);
 CREATE TABLE history (seq INTEGER PRIMARY KEY, before_json TEXT NOT NULL, after_json TEXT NOT NULL, track TEXT NOT NULL DEFAULT 'working');
 CREATE TABLE commands (id TEXT PRIMARY KEY, revision INTEGER NOT NULL);
 CREATE TABLE speaker_state(singleton INTEGER PRIMARY KEY CHECK(singleton=1),body TEXT NOT NULL);
 INSERT INTO speaker_state VALUES(1,'null');
 PRAGMA user_version=3;`)
	if err != nil {
		return err
	}
	if _, err = tx.Exec("INSERT INTO state VALUES(1,0,0,?,?)", doc.Format, doc.Original); err != nil {
		return err
	}
	if err = subtitle.ValidateSpeakerState(doc.Speakers); err != nil {
		return err
	}
	if err = s.persistSpeakerArtifact(doc.Speakers); err != nil {
		return err
	}
	speakerRaw, err := json.Marshal(speakerReference(doc.Speakers))
	if err != nil {
		return err
	}
	if _, err = tx.Exec("UPDATE speaker_state SET body=? WHERE singleton=1", string(speakerRaw)); err != nil {
		return err
	}
	for i, cue := range doc.Cues {
		cue.Position = i
		if cue.ID == "" {
			return errors.New(locales.ErrCueID())
		}
		raw, err := json.Marshal(cue)
		if err != nil {
			return err
		}
		if _, err = tx.Exec("INSERT INTO cues VALUES(?,?,?)", cue.ID, cue.Position, string(raw)); err != nil {
			return err
		}
		if _, err = tx.Exec("INSERT INTO source_cues VALUES(?,?,?)", cue.ID, cue.Position, string(raw)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) Snapshot() (Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := Snapshot{Manifest: s.manifest, Path: s.path, Document: subtitle.Document{Cues: []subtitle.Cue{}}}
	var cursor int64
	err := s.db.QueryRow("SELECT revision,cursor,format,original FROM state WHERE singleton=1").Scan(&result.Revision, &cursor, &result.Document.Format, &result.Document.Original)
	if err != nil {
		return result, err
	}
	rows, err := s.db.Query("SELECT body FROM cues ORDER BY position")
	if err != nil {
		return result, err
	}
	for rows.Next() {
		var raw string
		var cue subtitle.Cue
		if err = rows.Scan(&raw); err == nil {
			err = json.Unmarshal([]byte(raw), &cue)
		}
		if err != nil {
			rows.Close()
			return result, err
		}
		result.Document.Cues = append(result.Document.Cues, cue)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return result, err
	}
	result.SourceDocument = subtitle.Document{Format: result.Document.Format, Original: result.Document.Original, Cues: []subtitle.Cue{}}
	rows, err = s.db.Query("SELECT body FROM source_cues ORDER BY position")
	if err != nil {
		return result, err
	}
	for rows.Next() {
		var raw string
		var cue subtitle.Cue
		if err = rows.Scan(&raw); err == nil {
			err = json.Unmarshal([]byte(raw), &cue)
		}
		if err != nil {
			rows.Close()
			return result, err
		}
		result.SourceDocument.Cues = append(result.SourceDocument.Cues, cue)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return result, err
	}
	err = s.db.QueryRow("SELECT EXISTS(SELECT 1 FROM history WHERE seq<=?),EXISTS(SELECT 1 FROM history WHERE seq>?)", cursor, cursor).Scan(&result.CanUndo, &result.CanRedo)
	if err != nil {
		return result, err
	}
	var speakerRaw string
	if err = s.db.QueryRow("SELECT body FROM speaker_state WHERE singleton=1").Scan(&speakerRaw); err != nil {
		return result, err
	}
	if err = json.Unmarshal([]byte(speakerRaw), &result.Document.Speakers); err != nil {
		return result, err
	}
	if err = s.hydrateSpeakers(result.Document.Speakers); err != nil {
		return result, err
	}
	if err = subtitle.ValidateSpeakerState(result.Document.Speakers); err != nil {
		return result, err
	}
	result.SourceDocument.Speakers = result.Document.Speakers
	result.Document = invalidateSpeakerMedia(result.Document, s.manifest.MediaPath)
	result.SourceDocument = invalidateSpeakerMedia(result.SourceDocument, s.manifest.MediaPath)
	return result, err
}

// SetMedia associates an already validated media file with this project.
// Only the manifest changes: both subtitle tracks, revisions and undo history
// remain in the same store. Replace keeps the old manifest if writing fails.
func (s *Store) SetMedia(mediaPath string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.manifest
	next.MediaPath = mediaPath
	raw, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	if err = subtitle.Replace(filepath.Join(s.path, "project.json"), raw); err != nil {
		return err
	}
	s.manifest = next
	return nil
}

// Edit contains only editable fields. Original text, identity, order and locks
// are owned by the transaction, not supplied by the page.
type Edit struct {
	ID      string `json:"id"`
	Text    string `json:"text"`
	StartMs int64  `json:"startMs"`
	EndMs   int64  `json:"endMs"`
	Track   string `json:"track,omitempty"` // manual source/translation editing only
}

// Apply persists one gesture as a diff. Repeating commandID returns its original
// receipt; optimistic revision checks prevent late results overwriting edits.
func (s *Store) Apply(commandID string, expected int64, edits []Edit) (int64, error) {
	return s.apply(commandID, expected, edits, true)
}

// ApplyTranslation accepts only reviewed, version-matched candidates. Unlike a
// manual gesture it does not create locks, and it cannot replace a locked cue.
func (s *Store) ApplyTranslation(commandID string, expected int64, edits []Edit) (int64, error) {
	return s.apply(commandID, expected, edits, false)
}

func (s *Store) apply(commandID string, expected int64, edits []Edit, manual bool) (int64, error) {
	return s.mutate(commandID, expected, func(tx *sql.Tx, cursor int64) (int64, error) {
		if len(edits) == 0 {
			return cursor, errors.New(locales.ErrNoEdits())
		}
		before, after := []subtitle.Cue{}, []subtitle.Cue{}
		track, table := "working", "cues"
		if manual && edits[0].Track == "original" {
			var err error
			table, track, err = manualTrack(tx, true)
			if err != nil {
				return cursor, err
			}
		}
		seen := map[string]bool{}
		for _, e := range edits {
			if (e.Track == "original") != (table == "source_cues") {
				return cursor, errors.New(locales.ErrTrack())
			}
			if seen[e.ID] {
				return cursor, errors.New(locales.ErrDuplicateEdit())
			}
			seen[e.ID] = true
			if e.StartMs < 0 || e.EndMs <= e.StartMs || e.EndMs > maxSafeTime {
				return cursor, apperr.Wrap(locales.ErrEditTiming(), ErrInvalidEdit)
			}
			if strings.TrimSpace(e.Text) == "" || len(e.Text) > 1024*1024 {
				return cursor, apperr.Wrap(locales.ErrEditText(), ErrInvalidEdit)
			}
			var raw string
			if err := tx.QueryRow("SELECT body FROM "+table+" WHERE id=?", e.ID).Scan(&raw); err != nil {
				return cursor, err
			}
			var cue subtitle.Cue
			if err := json.Unmarshal([]byte(raw), &cue); err != nil {
				return cursor, err
			}
			if cue.ReadOnly {
				return cursor, errors.New(locales.ErrEditProtected())
			}
			if !manual && (cue.TextLocked || cue.StartMs != e.StartMs || cue.EndMs != e.EndMs) {
				return cursor, errors.New(locales.ErrCandidateLocked())
			}
			if e.Track != "" && e.Track != "source" && e.Track != "translation" && e.Track != "original" {
				return cursor, errors.New(locales.ErrTrack())
			}
			if !manual && e.Track != "" {
				return cursor, errors.New(locales.ErrCandidateSource())
			}
			sourceChanged := manual && e.Track != "translation" && subtitle.SourceText(cue) != e.Text
			before = append(before, cue)
			if manual {
				// A hand-written translation is kept when translation runs
				// again. Source corrections stay translatable, so they never
				// lock the text.
				editsTranslation := e.Track == "translation" || e.Track == "" && cue.Translated
				cue.TextLocked = cue.TextLocked || editsTranslation && cue.Text != e.Text
				cue.TimeLocked = cue.TimeLocked || cue.StartMs != e.StartMs || cue.EndMs != e.EndMs
			}
			if !manual || e.Track == "translation" {
				if !cue.Translated {
					cue.TranslationSource = cue.Text
				}
				cue.Translated = true
			}
			if manual && e.Track == "source" && cue.Translated {
				cue.TranslationSource = e.Text
			} else {
				cue.Text = e.Text
			}
			if manual && (sourceChanged || cue.StartMs != e.StartMs || cue.EndMs != e.EndMs) {
				subtitle.MarkSpeakerReview(&cue)
				// Word evidence describes an exact source/timeline revision.
				cue.Words = nil
				cue.SourceRange = nil
			}
			cue.StartMs, cue.EndMs = e.StartMs, e.EndMs
			after = append(after, cue)
		}
		return recordTrackHistory(tx, cursor, before, after, track)
	})
}

// SetTextLock is an explicit reversible user action; automatic results never
// unlock text as a side effect of rerunning a task.
func (s *Store) SetTextLock(commandID string, expected int64, id string, locked bool) (int64, error) {
	return s.mutate(commandID, expected, func(tx *sql.Tx, cursor int64) (int64, error) {
		var raw string
		if err := tx.QueryRow("SELECT body FROM cues WHERE id=?", id).Scan(&raw); err != nil {
			return cursor, err
		}
		var cue subtitle.Cue
		if err := json.Unmarshal([]byte(raw), &cue); err != nil {
			return cursor, err
		}
		if cue.ReadOnly {
			return cursor, errors.New(locales.ErrUnlockProtected())
		}
		before := []subtitle.Cue{cue}
		cue.TextLocked = locked
		return recordHistory(tx, cursor, before, []subtitle.Cue{cue})
	})
}

func recordHistory(tx *sql.Tx, cursor int64, before, after []subtitle.Cue) (int64, error) {
	return recordTrackHistory(tx, cursor, before, after, "working")
}

func recordTrackHistory(tx *sql.Tx, cursor int64, before, after []subtitle.Cue, track string) (int64, error) {
	if err := replaceTrackCues(tx, before, after, track); err != nil {
		return cursor, err
	}
	if _, err := tx.Exec("DELETE FROM history WHERE seq>?", cursor); err != nil {
		return cursor, err
	}
	b, err := json.Marshal(before)
	if err != nil {
		return cursor, err
	}
	a, err := json.Marshal(after)
	if err != nil {
		return cursor, err
	}
	_, err = tx.Exec("INSERT INTO history(seq,before_json,after_json,track) VALUES(?,?,?,?)", cursor+1, string(b), string(a), track)
	return cursor + 1, err
}

func (s *Store) Undo(commandID string, expected int64, redo bool) (int64, error) {
	return s.mutate(commandID, expected, func(tx *sql.Tx, cursor int64) (int64, error) {
		seq, next := cursor, cursor-1
		if redo {
			seq, next = cursor+1, cursor+1
		}
		var beforeRaw, afterRaw, track string
		if err := tx.QueryRow("SELECT before_json,after_json,track FROM history WHERE seq=?", seq).Scan(&beforeRaw, &afterRaw, &track); err != nil {
			return cursor, errors.New(locales.ErrNothingToUndo())
		}
		var before, after []subtitle.Cue
		if track == "speakers" {
			var value speakerSnapshot
			raw := beforeRaw
			if redo {
				raw = afterRaw
			}
			if err := json.Unmarshal([]byte(raw), &value); err != nil {
				return cursor, err
			}
			return next, writeSpeakers(tx, value)
		}
		if err := json.Unmarshal([]byte(beforeRaw), &before); err != nil {
			return cursor, err
		}
		if err := json.Unmarshal([]byte(afterRaw), &after); err != nil {
			return cursor, err
		}
		if redo {
			return next, replaceTrackCues(tx, before, after, track)
		}
		return next, replaceTrackCues(tx, after, before, track)
	})
}

func replaceCues(tx *sql.Tx, before, cues []subtitle.Cue) error {
	return replaceTableCues(tx, before, cues, "cues")
}

func replaceTrackCues(tx *sql.Tx, before, cues []subtitle.Cue, track string) error {
	if track == "original" || track == "both" {
		if err := replaceTableCues(tx, before, cues, "source_cues"); err != nil {
			return err
		}
	}
	if track == "working" || track == "both" {
		return replaceCues(tx, before, cues)
	}
	if track != "original" {
		return errors.New(locales.ErrTrack())
	}
	return nil
}

// table is selected inside the store, never supplied by an external caller.
func replaceTableCues(tx *sql.Tx, before, cues []subtitle.Cue, table string) error {
	for _, cue := range before {
		if _, err := tx.Exec("DELETE FROM "+table+" WHERE id=?", cue.ID); err != nil {
			return err
		}
	}
	for _, cue := range cues {
		raw, err := json.Marshal(cue)
		if err != nil {
			return err
		}
		if _, err = tx.Exec("INSERT INTO "+table+"(id,position,body) VALUES(?,?,?)", cue.ID, cue.Position, string(raw)); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) mutate(id string, expected int64, change func(*sql.Tx, int64) (int64, error)) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id == "" || len(id) > 128 {
		return 0, errors.New(locales.ErrCommandID())
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var prior int64
	err = tx.QueryRow("SELECT revision FROM commands WHERE id=?", id).Scan(&prior)
	if err == nil {
		return prior, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	var revision, cursor int64
	if err = tx.QueryRow("SELECT revision,cursor FROM state WHERE singleton=1").Scan(&revision, &cursor); err != nil {
		return 0, err
	}
	if revision != expected {
		return revision, errors.New(locales.ErrRevisionConflict())
	}
	cursor, err = change(tx, cursor)
	if err != nil {
		return revision, err
	}
	revision++
	if _, err = tx.Exec("UPDATE state SET revision=?,cursor=? WHERE singleton=1", revision, cursor); err != nil {
		return 0, err
	}
	if _, err = tx.Exec("INSERT INTO commands VALUES(?,?)", id, revision); err != nil {
		return 0, err
	}
	return revision, tx.Commit()
}

func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	err := s.db.Close()
	lockErr := s.lock.Close()
	if err != nil {
		return err
	}
	return lockErr
}

// SaveAs writes a consistent copy of the project to a new .onesub folder
// under its own identity and name: the subtitle tracks, their history,
// the studio workflow and the original files. The open project stays as
// it is; the caller opens the copy to continue in it.
func (s *Store) SaveAs(path, name string) (err error) {
	path, err = localPath(path)
	if err != nil {
		return err
	}
	if !strings.EqualFold(filepath.Ext(path), ".onesub") {
		return errors.New(locales.ErrProjectExtension())
	}
	if err = os.Mkdir(path, 0700); err != nil {
		return apperr.Wrap(locales.ErrProjectExists(err.Error()), err)
	}
	defer func() {
		// Only the folder made here is removed, never an existing project.
		if err != nil {
			os.RemoveAll(path)
		}
	}()
	s.mu.Lock()
	defer s.mu.Unlock()
	if err = os.Mkdir(filepath.Join(path, "originals"), 0700); err != nil {
		return err
	}
	entries, err := os.ReadDir(filepath.Join(s.path, "originals"))
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() || strings.HasPrefix(entry.Name(), "before-") || strings.HasPrefix(entry.Name(), "project-v") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(s.path, "originals", entry.Name()))
		if err != nil {
			return err
		}
		if err = os.WriteFile(filepath.Join(path, "originals", entry.Name()), raw, 0600); err != nil {
			return err
		}
	}
	if _, err = s.db.Exec("VACUUM INTO ?", filepath.Join(path, "project.sqlite")); err != nil {
		return err
	}
	m := s.manifest
	m.ID, m.Name, m.Schema = uuid.NewString(), name, schemaVersion
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(path, "project.json"), raw, 0600)
}

// ReadManifest reads a project's identity without opening or locking it.
func ReadManifest(path string) (Manifest, error) {
	var m Manifest
	raw, err := os.ReadFile(filepath.Join(path, "project.json"))
	if err == nil {
		err = json.Unmarshal(raw, &m)
	}
	return m, err
}
