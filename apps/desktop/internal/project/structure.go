package project

import (
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	"github.com/google/uuid"
)

// Insertion contains only user-editable fields. The store assigns identity,
// evidence and locks; positions are continuous within each subtitle set.
type Insertion struct {
	Position            int
	Source, Translation string
	StartMs, EndMs      int64
}

func manualTrack(tx *sql.Tx, original bool) (table, track string, err error) {
	if !original {
		return "cues", "working", nil
	}
	var same bool
	err = tx.QueryRow("SELECT NOT EXISTS(SELECT id,body FROM cues EXCEPT SELECT id,body FROM source_cues) AND NOT EXISTS(SELECT id,body FROM source_cues EXCEPT SELECT id,body FROM cues)").Scan(&same)
	track = "original"
	if same {
		track = "both"
	}
	return "source_cues", track, err
}

func orderedCues(tx *sql.Tx, table string) ([]subtitle.Cue, error) {
	rows, err := tx.Query("SELECT body FROM " + table + " ORDER BY position")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cues := []subtitle.Cue{}
	for rows.Next() {
		var raw string
		var cue subtitle.Cue
		if err = rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(raw), &cue); err != nil {
			return nil, err
		}
		cues = append(cues, cue)
	}
	return cues, rows.Err()
}

func (s *Store) InsertCue(commandID string, expected int64, original bool, insertion Insertion) (int64, error) {
	return s.mutate(commandID, expected, func(tx *sql.Tx, cursor int64) (int64, error) {
		if strings.TrimSpace(insertion.Source) == "" || len(insertion.Source) > 1024*1024 || len(insertion.Translation) > 1024*1024 {
			return cursor, errors.New(locales.ErrEditText())
		}
		if insertion.StartMs < 0 || insertion.EndMs <= insertion.StartMs || insertion.EndMs > maxSafeTime {
			return cursor, errors.New(locales.ErrEditTiming())
		}
		table, track, err := manualTrack(tx, original)
		if err != nil {
			return cursor, err
		}
		cues, err := orderedCues(tx, table)
		if err != nil {
			return cursor, err
		}
		at := insertion.Position
		if at < 0 || at > len(cues) {
			return cursor, errors.New(locales.ErrCuePosition())
		}
		cue := subtitle.Cue{ID: "manual-" + uuid.NewString(), Position: at, StartMs: insertion.StartMs, EndMs: insertion.EndMs, Text: insertion.Source, OriginalText: insertion.Source, TimeLocked: true, TimingQuality: "manual"}
		if !original && strings.TrimSpace(insertion.Translation) != "" {
			cue.TranslationSource, cue.Text, cue.Translated, cue.TextLocked = insertion.Source, insertion.Translation, true, true
		}
		before := append([]subtitle.Cue{}, cues[at:]...)
		after := append([]subtitle.Cue{cue}, before...)
		for i := range after {
			after[i].Position = at + i
		}
		return recordTrackHistory(tx, cursor, before, after, track)
	})
}

// MergeCues commits one manual adjacency merge and all following positions as
// one undo step. A stale revision or different neighbor never changes a track.
func (s *Store) MergeCues(commandID string, expected int64, original bool, firstID, secondID string) (int64, error) {
	return s.mutate(commandID, expected, func(tx *sql.Tx, cursor int64) (int64, error) {
		table, track, err := manualTrack(tx, original)
		if err != nil {
			return cursor, err
		}
		cues, err := orderedCues(tx, table)
		if err != nil {
			return cursor, err
		}
		at := slices.IndexFunc(cues, func(cue subtitle.Cue) bool { return cue.ID == firstID })
		if at < 0 || at+1 >= len(cues) || cues[at+1].ID != secondID {
			return cursor, errors.New(locales.ErrCuePosition())
		}
		var format string
		if err = tx.QueryRow("SELECT format FROM state WHERE singleton=1").Scan(&format); err != nil {
			return cursor, err
		}
		merged, err := subtitle.MergeAdjacent(subtitle.Document{Format: format, Cues: cues}, at, "manual-"+commandID)
		if err != nil {
			return cursor, err
		}
		if original {
			// Editing original segmentation remains the original track, not
			// an AI-rebuilt source. Serialization keeps its separate block map.
			merged.Cues[at].SourceCueIDs = nil
		}
		return recordTrackHistory(tx, cursor, cues[at:], merged.Cues[at:], track)
	})
}

func (s *Store) DeleteCue(commandID string, expected int64, original bool, id string) (int64, error) {
	return s.DeleteCues(commandID, expected, original, []string{id})
}

// DeleteCues validates the entire selection before recording one undo step.
// Both linked tracks follow the same rules as a single manual deletion.
func (s *Store) DeleteCues(commandID string, expected int64, original bool, ids []string) (int64, error) {
	return s.mutate(commandID, expected, func(tx *sql.Tx, cursor int64) (int64, error) {
		table, track, err := manualTrack(tx, original)
		if err != nil {
			return cursor, err
		}
		cues, err := orderedCues(tx, table)
		if err != nil {
			return cursor, err
		}
		selected := make(map[string]bool, len(ids))
		for _, id := range ids {
			selected[id] = true
		}
		if len(selected) == 0 {
			return cursor, errors.New(locales.ErrCuePosition())
		}
		after := make([]subtitle.Cue, 0, len(cues))
		for _, cue := range cues {
			if selected[cue.ID] {
				if cue.ReadOnly {
					return cursor, errors.New(locales.ErrEditProtected())
				}
				delete(selected, cue.ID)
				continue
			}
			cue.Position = len(after)
			after = append(after, cue)
		}
		if len(selected) != 0 {
			return cursor, errors.New(locales.ErrCuePosition())
		}
		return recordTrackHistory(tx, cursor, cues, after, track)
	})
}
