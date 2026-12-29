package styles

import (
	"bytes"
	"compress/zlib"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"
	"sync"
)

//go:embed opencc_dict.json
var openccDictJSON []byte

var chineseMarkupRE = regexp.MustCompile(`(<[^>\r\n]+>|\{\\[^}]*\}|\\[Nnh]|&(?:#\d+|#x[\da-fA-F]+|[A-Za-z][A-Za-z\d]+);)`)

type openccNode struct {
	val      string
	hasVal   bool
	children map[rune]*openccNode
}

type openccTrie struct {
	root openccNode
}

func (t *openccTrie) insert(key, val string, overwrite bool) {
	cur := &t.root
	for _, r := range key {
		if cur.children == nil {
			cur.children = make(map[rune]*openccNode, 2)
		}
		nxt := cur.children[r]
		if nxt == nil {
			nxt = &openccNode{}
			cur.children[r] = nxt
		}
		cur = nxt
	}
	if overwrite || !cur.hasVal {
		cur.val = val
		cur.hasVal = true
	}
}

func (t *openccTrie) loadTable(table string, overwrite bool) {
	for _, line := range strings.Split(table, "\n") {
		if line == "" {
			continue
		}
		k, v, ok := strings.Cut(line, "\t")
		if !ok || k == "" {
			continue
		}
		t.insert(k, v, overwrite)
	}
}

func (t *openccTrie) convert(text string) string {
	runes := []rune(text)
	if len(runes) == 0 {
		return text
	}
	var b strings.Builder
	b.Grow(len(text))
	for i := 0; i < len(runes); {
		cur := &t.root
		bestLen := 0
		bestVal := ""
		for j := i; j < len(runes); j++ {
			if cur.children == nil {
				break
			}
			nxt := cur.children[runes[j]]
			if nxt == nil {
				break
			}
			cur = nxt
			if cur.hasVal {
				bestLen = j - i + 1
				bestVal = cur.val
			}
		}
		if bestLen > 0 {
			b.WriteString(bestVal)
			i += bestLen
		} else {
			b.WriteRune(runes[i])
			i++
		}
	}
	return b.String()
}

type openccConverters struct {
	norm          *openccTrie
	hk2t          *openccTrie
	tw2t          *openccTrie
	toSimplified  *openccTrie
	toTraditional *openccTrie
}

var (
	openccOnce sync.Once
	openccInst openccConverters
	openccErr  error
)

func getOpenCC() (openccConverters, error) {
	openccOnce.Do(func() {
		var envelope struct {
			Data string `json:"data"`
		}
		if err := json.Unmarshal(openccDictJSON, &envelope); err != nil {
			openccErr = err
			return
		}
		rawCompressed, err := base64.StdEncoding.DecodeString(envelope.Data)
		if err != nil {
			openccErr = err
			return
		}
		zr, err := zlib.NewReader(bytes.NewReader(rawCompressed))
		if err != nil {
			openccErr = err
			return
		}
		defer zr.Close()
		payload, err := io.ReadAll(zr)
		if err != nil {
			openccErr = err
			return
		}
		var tables map[string]string
		if err := json.Unmarshal(payload, &tables); err != nil {
			openccErr = err
			return
		}
		buildGroup := func(names ...string) *openccTrie {
			tr := &openccTrie{}
			// Earlier dicts in a short_circuit group take precedence on identical keys.
			for _, n := range names {
				tr.loadTable(tables[n], false)
			}
			return tr
		}
		openccInst = openccConverters{
			norm:          buildGroup("CJK_Compatibility_Ideographs.txt"),
			hk2t:          buildGroup("HKVariantsRevPhrases.txt", "HKVariantsRev.txt"),
			tw2t:          buildGroup("TWVariantsRevPhrases.txt", "TWVariantsRev.txt"),
			toSimplified:  buildGroup("TSPhrases.txt", "TSCharacters.txt"),
			toTraditional: buildGroup("STPhrases.txt", "STPhrases_GeneratedFromRegionalPhrases.txt", "STCharacters.txt"),
		}
	})
	return openccInst, openccErr
}

// convertChineseTexts converts simplified/traditional Chinese while preserving
// HTML tags, ASS override blocks, line breaks, and HTML entities byte-for-byte.
func convertChineseTexts(direction string, texts []string) ([]string, error) {
	if direction != "simplified" && direction != "traditional" {
		return nil, errors.New("E_CHINESE_INPUT")
	}
	conv, err := getOpenCC()
	if err != nil {
		return nil, err
	}
	target := conv.toSimplified
	if direction == "traditional" {
		target = conv.toTraditional
	}
	convertRun := func(run string) string {
		if run == "" {
			return run
		}
		s := conv.norm.convert(run)
		s = conv.hk2t.convert(s)
		s = conv.tw2t.convert(s)
		return target.convert(s)
	}
	out := make([]string, len(texts))
	for i, text := range texts {
		locs := chineseMarkupRE.FindAllStringIndex(text, -1)
		if len(locs) == 0 {
			out[i] = convertRun(text)
			continue
		}
		var b strings.Builder
		b.Grow(len(text))
		pos := 0
		for _, loc := range locs {
			if loc[0] > pos {
				b.WriteString(convertRun(text[pos:loc[0]]))
			}
			b.WriteString(text[loc[0]:loc[1]])
			pos = loc[1]
		}
		if pos < len(text) {
			b.WriteString(convertRun(text[pos:]))
		}
		out[i] = b.String()
	}
	return out, nil
}
