package subtitle

import (
	"context"
	"strings"
	"testing"
)

// Narrowly timed pieces mimic the different evidence supplied by ASR: tokens
// for Chinese/Japanese and space-delimited words for Korean. Put a real clock
// boundary with a pause inside a unit to exercise the final lexical fallback.
func TestCJKSubtitleKeepsGrammaticalUnits(t *testing.T) {
	for _, tc := range []struct{ text, prefix, unit string }{
		{"我们沿着蜿蜒的河岸连续行驶了三十公里才能到达靠近海边的下一座自动气象观测站", "三十", "三十公里"},
		{"技術人員需要在玻璃容器中加入二十五毫升溫水才能繼續進行下一階段的測量", "二十五", "二十五毫升"},
		{"这些设备在连续运行期间即使风速突然增大也能完整记录附近所有测量站的数据", "即使", "即使风速"},
		{"担当者は遠く離れた観測地点からでも現地の状況を確認することができますので翌朝の作業を予定どおり始めます。", "ことが", "ことができ"},
		{"予定どおりに観測作業を終えるためには出発前に予備の電池を用意しなければならないと担当者から聞きました。", "なければ", "なければならない"},
		{"担当者は出発する前に作業用のPDFを確認する必要があるので担当者に連絡しました。", "PDF", "PDFを"},
		{"担当者は出発する前に記録装置をUSBに接続しておく必要があるので担当者に連絡しました。", "USB", "USBに"},
		{"担当者は欠品しているにもかかわらず全員の検査を始めたので担当者に連絡しました。", "にも", "にもかかわらず"},
		{"担当者は出発する前に新しい計画について慎重に考えたので担当者に連絡しました。", "に", "について"},
		{"새로 설치한 측정 장비는 현장에서 온도의 작은 변화까지 확인할 수 있습니다.", "확인할", "확인할 수 있습니다"},
		{"정비를 마친 뒤에는 멀리 있는 관측소에서도 작은 신호를 확인할 수 없었던 원인을 조사합니다.", "확인할 수", "확인할 수 없었던"},
		{"사용 설명서를 읽어 두면 장비를 처음 설치할 때에도 필요한 항목을 차례대로 확인하게 됩니다.", "설치할", "설치할 때에도"},
	} {
		t.Run(tc.unit, func(t *testing.T) {
			var pieces []string
			step := int64(130)
			if strings.Contains(tc.text, " ") {
				pieces = strings.Fields(tc.text)
				for i := 1; i < len(pieces); i++ {
					pieces[i] = " " + pieces[i]
				}
				step = 360
			} else {
				pieces = strings.Split(tc.text, "")
			}
			pauseAt := strings.Index(tc.text, tc.unit) + len(tc.prefix)
			cue := Cue{ID: "speech", Text: tc.text, OriginalText: tc.text}
			var clock int64
			offset := 0
			for _, piece := range pieces {
				if offset == pauseAt {
					clock += 600
				}
				cue.Words = append(cue.Words, Word{Text: piece, StartMs: clock, EndMs: clock + step})
				clock += step
				offset += len(piece)
			}
			cue.EndMs = clock
			out, err := SegmentRecognition(context.Background(), Document{Format: "srt", Cues: []Cue{cue}})
			if err != nil {
				t.Fatal(err)
			}
			assertSplitEnvelope(t, cue, out.Cues)
			var words []Word
			var parts []string
			found := false
			for _, part := range out.Cues {
				parts = append(parts, part.Text)
				found = found || strings.Contains(part.Text, tc.unit)
				words = append(words, part.Words...)
			}
			if !found {
				t.Fatalf("divided grammatical unit: %q", parts)
			}
			assertWordClockAfterPadding(t, words, cue.Words)
		})
	}
}

func TestCJKSubtitleKeepsIndependentNounsAvailable(t *testing.T) {
	// 米饭 is a food and 수도 here is a capital city. Prefix matches alone
	// must not lock the only measured boundary before either noun.
	for _, pair := range [][2]string{
		{"工作人员记录了今天这桌的用餐人数正好是二十", "米饭和其他主食可以按照每个人的需要分别准备"},
		{"이번 여름에 우리 가족이 처음으로 방문한 도시는 서울", " 수도 중심에는 오래된 도서관과 새로운 건물이 있습니다"},
	} {
		cue := Cue{ID: "nouns", Text: pair[0] + pair[1], EndMs: 6000, Words: []Word{{Text: pair[0], StartMs: 0, EndMs: 2400}, {Text: pair[1], StartMs: 3000, EndMs: 6000}}}
		cue.OriginalText = cue.Text
		out, err := SegmentRecognition(context.Background(), Document{Format: "srt", Cues: []Cue{cue}})
		if err != nil || len(out.Cues) != 2 || out.Cues[0].Text != pair[0] || out.Cues[1].Text != strings.TrimSpace(pair[1]) {
			t.Fatalf("lost independent noun boundary: %v, %v", out.Cues, err)
		}
	}
}

func TestKoreanSubtitleKeepsCoordinatorsWithFollowingWords(t *testing.T) {
	// Both cuts around the coordinator are timed. A speaker's pause after a
	// list marker must not strand the marker at the end of a subtitle.
	for _, marker := range []string{"및", "또는", "혹은"} {
		left := "올해의 장기 관측 자료는 국립연구소 측정팀"
		right := " 수도권에 있는 기상 관측소에서 함께 검토할 예정입니다."
		text := left + " " + marker + right
		cue := Cue{ID: "list", Text: text, OriginalText: text, EndMs: 9200, Words: []Word{
			{Text: left, StartMs: 0, EndMs: 3300}, {Text: " " + marker, StartMs: 3300, EndMs: 3500}, {Text: right, StartMs: 4100, EndMs: 9200},
		}}
		out, err := SegmentRecognition(context.Background(), Document{Format: "srt", Cues: []Cue{cue}})
		if err != nil || len(out.Cues) != 2 || out.Cues[0].Text != left || out.Cues[1].Text != marker+right {
			t.Fatalf("stranded %s: %v, %v", marker, out.Cues, err)
		}
		assertSplitEnvelope(t, cue, out.Cues)
	}
}
