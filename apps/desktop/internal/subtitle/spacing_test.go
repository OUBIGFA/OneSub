package subtitle

import "testing"

// Exercise subtitle content, rather than a copy of the upstream regex rules.
func TestAutoSpacePreservesSubtitleContent(t *testing.T) {
	cases := []struct{ name, input, want string }{
		{"letters and numbers", "使用OneSub处理1080p视频，共3集", "使用 OneSub 处理 1080p 视频，共 3 集"},
		{"units and percent", "售价100元，增长12.5%，容量2GB", "售价 100 元，增长 12.5%，容量 2GB"},
		{"symbols", "中文+English=结果，使用C++开发", "中文 + English = 结果，使用 C++ 开发"},
		{"comparisons", "范围1<数值<10且结果>0", "范围 1 < 数值 < 10 且结果 > 0"},
		{"brackets", "支持(Windows)系统和[字幕]编辑", "支持 (Windows) 系统和 [字幕] 编辑"},
		{"literal data", "访问https://example.com/a?q=中文&n=2，邮箱user@example.com，版本v1.2.3", "访问 https://example.com/a?q=中文&n=2，邮箱 user@example.com，版本 v1.2.3"},
		{"markup", `<font face="中文Font">中文<i>English</i>字幕2</font>`, `<font face="中文Font">中文<i> English</i> 字幕 2</font>`},
		{"vtt markup", `<v 中文Name><c.green>中文AI</c><00:00:01.000>字幕2</v>`, `<v 中文Name><c.green>中文 AI</c><00:00:01.000> 字幕 2</v>`},
		{"entities", "中文&amp;English&#50;字幕", "中文 &amp; English&#50; 字幕"},
		{"ass lines", "{\\fn中文Font\\b1}中文AI\\N第2行\\h字幕3\r\n4K视频", "{\\fn中文Font\\b1}中文 AI\\N第 2 行\\h字幕 3\r\n4K 视频"},
		{"punctuation spelling", "你好，世界。约翰·史密斯，版本:2", "你好，世界。约翰·史密斯，版本: 2"},
		{"existing whitespace", "中文  English\t字幕\n2集", "中文  English\t字幕\n2 集"},
		{"plain English", "Use C++ and 12.5% at https://example.com", "Use C++ and 12.5% at https://example.com"},
		{"empty", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := AutoSpace(tc.input)
			if err != nil || got != tc.want {
				t.Fatalf("AutoSpace(%q) = %q, %v; want %q", tc.input, got, err, tc.want)
			}
			again, err := AutoSpace(got)
			if err != nil || again != got {
				t.Fatalf("second pass = %q, %v; want unchanged %q", again, err, got)
			}
		})
	}
}
