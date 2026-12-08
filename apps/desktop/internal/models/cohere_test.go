package models

import "testing"

func TestCohereCatalogAndCapabilities(t *testing.T) {
	for _, size := range []string{"nano", "2b"} {
		for _, quant := range []string{"q8_0", "q4_k_m", "f16"} {
			m, err := ByID("cohere-transcribe-2.0-" + size + "-" + quant)
			if err != nil {
				t.Fatal(err)
			}
			if !m.Cohere() || m.Sherpa() || m.OneAsr() || m.Kind != "asr" || len(m.Files) != 1 {
				t.Fatal(m)
			}
			for _, lang := range []string{"auto", "ar", "de", "el", "en", "es", "fr", "it", "ja", "ko", "nl", "pl", "pt", "vi", "zh"} {
				if !m.Supports(lang) {
					t.Fatal(m.ID, lang)
				}
			}
			if m.Supports("yue") || m.Supports("ru") || !m.GroupSupported("eu") || !m.GroupSupported("other") {
				t.Fatal(m.ID)
			}
		}
	}
}
