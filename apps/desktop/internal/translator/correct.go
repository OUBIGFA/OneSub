package translator

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/subtitle"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
)

// CorrectionPrompt is the built-in instruction for correcting speech
// recognition errors. It follows ASD-STE100: one instruction in each
// sentence, active voice and common words. It never asks for timing.
const CorrectionPrompt = `You are a subtitle proofreader. You correct speech recognition errors in subtitles.

The input is a JSON object. "language" is the language of the subtitles. "units" is a list of subtitles. Each unit has an "id" and a "text".
The output is a JSON object. Each key is the id of a unit. Each value is the corrected text of that unit.

Obey these rules:
1. Correct words that the recognizer wrote incorrectly. These words usually sound the same as the correct words. Use the context to find the correct word. Examine technical terms, names of persons, names of places and fixed phrases carefully.
2. Keep the meaning and the word order. Do not add facts. Do not remove facts. Do not rewrite sentences. Do not improve the style.
3. Keep each unit separate. Do not move text to a different unit. Do not merge units. Do not split units.
4. Keep all format marks without changes. Format marks include numbers, line breaks and tags such as <i> or {\an8}.
5. If you are not sure about the correct spelling of a name or a rare word, keep the original text. Do not guess.
6. Use the same spelling for the same name or term in all units.
7. Do not translate. Keep the language of each unit.
8. If a unit has no errors, return its text without changes.
9. Return only the JSON object. Do not add explanations, notes or a list of changes.`

// Correction is one run of recognition-error correction.
type Correction struct {
	Phase       Phase
	Language    string // the language of the subtitles, as a name or code
	Client      *http.Client
	MaxRequests int
	Concurrency int
	BatchSize   int
	Observe     func(done, total int)
	// CacheDir keeps each corrected batch, so correcting the same text
	// again, as a retried queue file does, is not paid for twice.
	CacheDir string
}

type correctionUnit struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

type correctionPayload struct {
	Language string           `json:"language,omitempty"`
	Units    []correctionUnit `json:"units"`
}

// Correct returns the corrected text of each changed cue, by index. It
// only sends text: cue timing, order and count never reach the model, and
// an answer that drops markup, is empty or rewrites much more than a word is
// discarded. Accepted answers are returned with any error that stops the run.
func Correct(ctx context.Context, c Correction, doc subtitle.Document) (map[int]string, error) {
	base, err := endpoint(c.Phase.Endpoint)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(c.Phase.Model) == "" {
		return nil, errors.New(locales.ErrTranslateModel())
	}
	svc := newService(route(base, c.Phase.API), c.Phase.API, c.Phase.Model, c.Phase.Key, c.Client, c.MaxRequests)
	svc.maxOutputTokens = c.Phase.MaxOutputTokens
	size := c.BatchSize
	if size <= 0 {
		size = DefaultBatchSize
	}
	batches, batch, chars := [][]int{}, []int{}, 0
	for i, cue := range doc.Cues {
		if cue.ReadOnly || cue.TextLocked || strings.TrimSpace(cue.Text) == "" {
			continue
		}
		if len(batch) == size || len(batch) > 0 && chars+len(cue.Text) > batchChars {
			batches, batch, chars = append(batches, batch), nil, 0
		}
		batch, chars = append(batch, i), chars+len(cue.Text)
	}
	if len(batch) > 0 {
		batches = append(batches, batch)
	}
	var (
		mu       sync.Mutex
		wg       sync.WaitGroup
		firstErr error
		done     int
	)
	out := map[int]string{}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	work := make(chan []int)
	workers := c.Concurrency
	if workers <= 0 {
		workers = DefaultConcurrency
	}
	for range min(workers, len(batches)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for batch := range work {
				texts, err := correctCached(ctx, svc, c, base, doc, batch)
				mu.Lock()
				for i, text := range texts {
					out[i] = text
				}
				if err != nil && firstErr == nil {
					firstErr = err
					cancel()
				}
				done += len(batch)
				if c.Observe != nil && err == nil {
					c.Observe(done, len(doc.Cues))
				}
				mu.Unlock()
			}
		}()
	}
	for _, batch := range batches {
		select {
		case work <- batch:
		case <-ctx.Done():
		}
	}
	close(work)
	wg.Wait()
	if firstErr == nil {
		firstErr = ctx.Err()
	}
	return out, firstErr
}

// correctCached answers a batch from the cache when the same model already
// corrected the same lines completely.
func correctCached(ctx context.Context, svc *service, c Correction, base string, doc subtitle.Document, batch []int) (map[int]string, error) {
	store := cache{c.CacheDir}
	texts := make([]string, len(batch))
	for i, index := range batch {
		texts[i] = doc.Cues[index].Text
	}
	key := cacheKey("correct", base, c.Phase.API, c.Phase.Model, c.Language, CorrectionPrompt, batch, texts)
	var out map[int]string
	if store.get(key, &out) {
		return out, nil
	}
	out, err := correctBatch(ctx, svc, c.Language, doc, batch)
	if err == nil {
		_ = store.put(key, out)
	}
	return out, err
}

// correctBatch asks once for the batch and once more for the units the first
// answer missed. A unit still without a usable answer keeps its text.
func correctBatch(ctx context.Context, svc *service, language string, doc subtitle.Document, batch []int) (map[int]string, error) {
	out := map[int]string{}
	pending := batch
	for round := 0; round < 2 && len(pending) > 0; round++ {
		payload := correctionPayload{Language: language}
		properties, required, ids := map[string]any{}, []string{}, map[string]int{}
		for _, i := range pending {
			id := unitID(i)
			ids[id] = i
			payload.Units = append(payload.Units, correctionUnit{id, doc.Cues[i].Text})
			properties[id] = map[string]any{"type": "string"}
			required = append(required, id)
		}
		schema := map[string]any{"type": "object", "properties": properties, "required": required, "additionalProperties": false}
		got, err := svc.call(ctx, request{system: CorrectionPrompt, messages: []message{{"user", marshal(payload)}}, schema: schema}, nil)
		if err != nil && got.text == "" {
			return out, err
		}
		values, _ := parseObject(stripThinking(got.text))
		next := []int{}
		for _, i := range pending {
			text, ok := values[unitID(i)]
			text = strings.TrimSpace(text)
			if !ok || text == "" {
				next = append(next, i)
				continue
			}
			if source := doc.Cues[i].Text; text != source && plausibleCorrection(source, text) {
				out[i] = text
			}
		}
		if err != nil {
			return out, err
		}
		pending = next
	}
	return out, nil
}

// plausibleCorrection keeps markup and roughly the same length: a correction
// replaces words, it does not write a different subtitle.
func plausibleCorrection(source, text string) bool {
	if !sameMarkup(source, text) || strings.Count(source, "\n") != strings.Count(text, "\n") {
		return false
	}
	a, b := utf8.RuneCountInString(source), utf8.RuneCountInString(text)
	return max(a, b)-min(a, b) <= max(4, a/3)
}
