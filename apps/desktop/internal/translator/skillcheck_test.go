package translator

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func repoSkillRoot(t *testing.T) string {
	t.Helper()
	if root := os.Getenv("ONESUB_SKILL_ROOT"); root != "" {
		return root
	}
	p, err := filepath.Abs(filepath.Join("..", "..", "..", "..", "third_party", "skills", "srt-subtitle-translator"))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSkillCheckCoreRules(t *testing.T) {
	cfgPath := filepath.Join(repoSkillRoot(t), "config", "language_profiles.json")

	check := func(t *testing.T, src, out, format, lang string, strict bool) Findings {
		t.Helper()
		var srcBytes []byte
		if src != "" {
			srcBytes = []byte(src)
		}
		f, err := checkSubtitleDocuments([]byte(out), srcBytes, format, lang, cfgPath, strict)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}

	t.Run("punctuation and exclamation and slash", func(t *testing.T) {
		src := "1\n00:00:00,000 --> 00:00:04,000\nHello world\n"
		out := "1\n00:00:00,000 --> 00:00:04,000\n这是微调/蒸馏！\n"
		f := check(t, src, out, "srt", "zh-CN", true)
		if len(f.Errors) != 0 {
			t.Fatalf("unexpected errors: %v", f.Errors)
		}
		joined := strings.Join(f.Warnings, "\n")
		for _, want := range []string{"line ends with '！'", "exclamation mark", "slash-separated alternative"} {
			if !strings.Contains(joined, want) {
				t.Fatalf("expected warning containing %q, got:\n%s", want, joined)
			}
		}
	})

	t.Run("valid slash URL not flagged", func(t *testing.T) {
		src := "1\n00:00:00,000 --> 00:00:04,000\nVisit site\n"
		out := "1\n00:00:00,000 --> 00:00:04,000\n访问 https://example.com 官网\n"
		f := check(t, src, out, "srt", "zh", true)
		for _, w := range f.Warnings {
			if strings.Contains(w, "slash-separated") {
				t.Fatalf("URL falsely flagged: %s", w)
			}
		}
	})

	t.Run("bracketed english original exempt", func(t *testing.T) {
		if got := skillDisplayWidth("渲染管线 (Rendering Pipeline)", "cjk"); got != 4.0 {
			t.Fatalf("expected width 4.0, got %v", got)
		}
		if got := skillDisplayWidth("这是（中文括号内容）测试", "cjk"); got <= 4.0 {
			t.Fatalf("chinese parenthetical should not be stripped, got %v", got)
		}
	})

	t.Run("dangling tail and stranded head particle", func(t *testing.T) {
		src := "1\n00:00:00,000 --> 00:00:02,000\nFirst\n\n2\n00:00:02,100 --> 00:00:04,000\nSecond\n"
		out := "1\n00:00:00,000 --> 00:00:02,000\n我们先通过\n\n2\n00:00:02,100 --> 00:00:04,000\n的方法测试\n"
		f := check(t, src, out, "srt", "zh", true)
		joined := strings.Join(f.Warnings, "\n")
		if !strings.Contains(joined, "dangling connector/verb '通过'") {
			t.Fatalf("expected dangling tail warning, got:\n%s", joined)
		}
		if !strings.Contains(joined, "stranded particle '的'") {
			t.Fatalf("expected stranded head warning, got:\n%s", joined)
		}
	})

	t.Run("strict markup order and unbalanced html", func(t *testing.T) {
		src := "1\n00:00:00,000 --> 00:00:03,000\n<i>One</i> <b>Two</b>\n"
		out := "1\n00:00:00,000 --> 00:00:03,000\n<b>二</b> <i>一</i>\n"
		f := check(t, src, out, "srt", "zh", true)
		if !strings.Contains(strings.Join(f.Errors, "\n"), "ordered protected markup changed") {
			t.Fatalf("expected ordered markup error, got %v", f.Errors)
		}
		f2 := check(t, src, "1\n00:00:00,000 --> 00:00:03,000\n<i><b>oops</i></b>\n", "srt", "zh", false)
		if !strings.Contains(strings.Join(f2.Errors, "\n"), "unbalanced or crossed") {
			t.Fatalf("expected unbalanced tag error, got %v", f2.Errors)
		}
	})

	t.Run("language profile fallback", func(t *testing.T) {
		profiles, err := loadSkillLanguageProfiles(cfgPath)
		if err != nil {
			t.Fatal(err)
		}
		_, code := resolveSkillLanguageProfile("zh-TW", profiles)
		if code != "zh-hant" {
			t.Fatalf("expected zh-hant for zh-TW, got %s", code)
		}
		_, code = resolveSkillLanguageProfile("zh_CN", profiles)
		if code != "zh" {
			t.Fatalf("expected zh for zh_CN, got %s", code)
		}
		_, code = resolveSkillLanguageProfile("zz-XX", profiles)
		if code != "default" {
			t.Fatalf("expected default for unknown lang, got %s", code)
		}
	})
}

func TestSkillCheckParityWithPythonFixtures(t *testing.T) {
	pythonBin, err := exec.LookPath("python")
	if err != nil {
		t.Skip("python not available for parity cross-check")
	}
	root := repoSkillRoot(t)
	script := filepath.Join(root, "scripts", "check_subtitle.py")
	cfgPath := filepath.Join(root, "config", "language_profiles.json")
	fixtures, err := filepath.Glob(filepath.Join(root, "evals", "fixtures", "*.*"))
	if err != nil || len(fixtures) == 0 {
		t.Fatalf("no fixtures found under %s: %v", root, err)
	}
	for _, fixture := range fixtures {
		ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(fixture), "."))
		if ext != "srt" && ext != "vtt" && ext != "ass" && ext != "ssa" {
			continue
		}
		for _, strict := range []bool{false, true} {
			args := []string{script, fixture, "--source", fixture, "--lang", "zh-CN", "--lang-config", cfgPath, "--json"}
			if strict {
				args = append(args, "--strict")
			}
			cmd := exec.Command(pythonBin, args...)
			out, runErr := cmd.Output()
			if runErr != nil {
				if exitErr, ok := runErr.(*exec.ExitError); !ok || exitErr.ExitCode() != 1 {
					t.Fatalf("python check_subtitle failed on %s: %v", fixture, runErr)
				}
			}
			var want Findings
			if err := json.Unmarshal(out, &want); err != nil {
				t.Fatalf("unmarshal python output for %s: %v\n%s", fixture, err, string(out))
			}
			raw, err := os.ReadFile(fixture)
			if err != nil {
				t.Fatal(err)
			}
			got, err := checkSubtitleDocuments(raw, raw, ext, "zh-CN", cfgPath, strict)
			if err != nil {
				t.Fatalf("go checker error on %s (strict=%v): %v", fixture, strict, err)
			}
			if got.Format != want.Format || got.Language != want.Language || got.Blocks != want.Blocks ||
				!reflect.DeepEqual(got.Errors, want.Errors) ||
				!reflect.DeepEqual(got.Warnings, want.Warnings) ||
				!reflect.DeepEqual(got.Notes, want.Notes) {
				t.Fatalf("parity mismatch on %s (strict=%v)\nGO:   %+v\nPY:   %+v", filepath.Base(fixture), strict, got, want)
			}
		}
	}
}
