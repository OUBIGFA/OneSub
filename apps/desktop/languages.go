package main

import (
	"embed"
	"slices"
	"strings"
	"sync"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/models"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Flags are unmodified flag-icons assets, drawn in their own colors by
// ui.Image. They identify a representative country or region, not a
// restriction on who speaks the selected language.
//
//go:embed flags/*.svg
var flagFiles embed.FS
var languageFlags = sync.OnceValue(func() map[string]*ui.SVG {
	result := map[string]*ui.SVG{}
	entries, err := flagFiles.ReadDir("flags")
	if err != nil {
		panic(err)
	}
	for _, entry := range entries {
		data, err := flagFiles.ReadFile("flags/" + entry.Name())
		if err != nil {
			panic(err)
		}
		result[strings.TrimSuffix(entry.Name(), ".svg")] = ui.MustParseSVG(data)
	}
	return result
})

type languageOption struct{ ID, Country, Label string }

// Manual choices are filtered by the selected model capability list.
func sourceLanguages() []languageOption {
	return []languageOption{
		{languageAuto, "", locales.LanguageAuto()},
		{"zh", "cn", locales.LanguageChina() + "-ZH"}, {"en", "gb", locales.LanguageBritain() + "-EN"},
		{"yue", "cn", locales.LanguageCantonese() + "-YUE"}, {"ja", "jp", locales.LanguageJapan() + "-JA"},
		{"ko", "kr", locales.LanguageKorea() + "-KO"}, {"de", "de", locales.LanguageGermany() + "-DE"},
		{"fr", "fr", locales.LanguageFrance() + "-FR"}, {"es", "es", locales.LanguageSpain() + "-ES"},
		{"it", "it", locales.LanguageItaly() + "-IT"}, {"pt", "pt", locales.LanguagePortugal() + "-PT"},
		{"ru", "ru", locales.LanguageRussia() + "-RU"},
		{"ar", "sa", locales.LanguageArabic() + "-AR"}, {"el", "gr", locales.LanguageGreek() + "-EL"},
		{"nl", "nl", locales.LanguageDutch() + "-NL"}, {"pl", "pl", locales.LanguagePolish() + "-PL"},
		{"vi", "vn", locales.LanguageVietnamese() + "-VI"},
	}
}

// modelLanguages are the source languages that the ASR model id
// recognizes, in the order of sourceLanguages.
func modelLanguages(id string) []languageOption {
	model, err := models.ByID(id)
	if err != nil {
		return sourceLanguages()
	}
	out := []languageOption{}
	for _, o := range sourceLanguages() {
		// "auto" only for a model that detects the language itself.
		if model.Supports(o.ID) {
			out = append(out, o)
		}
	}
	return out
}

// detectedLanguageName returns a localized display label for a detected or
// routed language code (covering Qwen3-ASR and Parakeet-TDT languages beyond
// the 11 manual OneAsr options).
func detectedLanguageName(code string) string {
	normalized := models.NormalizeLanguageCode(code)
	for _, o := range sourceLanguages() {
		if o.ID == normalized {
			return o.Label
		}
	}
	names := map[string]func() string{
		"ar":  locales.LanguageArabic,
		"bg":  locales.LanguageBulgarian,
		"cs":  locales.LanguageCzech,
		"da":  locales.LanguageDanish,
		"el":  locales.LanguageGreek,
		"et":  locales.LanguageEstonian,
		"fa":  locales.LanguagePersian,
		"fi":  locales.LanguageFinnish,
		"fil": locales.LanguageFilipino,
		"hi":  locales.LanguageHindi,
		"hr":  locales.LanguageCroatian,
		"hu":  locales.LanguageHungarian,
		"id":  locales.LanguageIndonesian,
		"lt":  locales.LanguageLithuanian,
		"lv":  locales.LanguageLatvian,
		"mk":  locales.LanguageMacedonian,
		"ms":  locales.LanguageMalay,
		"mt":  locales.LanguageMaltese,
		"nl":  locales.LanguageDutch,
		"pl":  locales.LanguagePolish,
		"ro":  locales.LanguageRomanian,
		"sk":  locales.LanguageSlovak,
		"sl":  locales.LanguageSlovenian,
		"sv":  locales.LanguageSwedish,
		"th":  locales.LanguageThai,
		"tr":  locales.LanguageTurkish,
		"uk":  locales.LanguageUkrainian,
		"vi":  locales.LanguageVietnamese,
	}
	if fn := names[normalized]; fn != nil {
		return fn() + "-" + strings.ToUpper(normalized)
	}
	if normalized == "" {
		return code
	}
	return strings.ToUpper(normalized)
}

// asrModelChanged restores this model's language, or defaults a first choice
// to its own detection when supported. It never resets a later user override.
func (a *NativeApp) asrModelChanged() {
	languages := modelLanguages(a.settings.AsrModel)
	if len(languages) == 0 {
		return
	}
	language, remembered := a.settings.ManualLanguages[a.settings.AsrModel]
	supported := func(id string) bool {
		return slices.ContainsFunc(languages, func(o languageOption) bool { return o.ID == id })
	}
	switch {
	case remembered && supported(language):
		a.settings.Language = language
	case supported(languageAuto):
		a.settings.Language = languageAuto
	case !supported(a.settings.Language):
		a.settings.Language = languages[0].ID
	}
	a.maybeAutoExpandCohereSettings()
	a.sourceLanguageChanged()
}

// A manual language change belongs to the current model, not to the next
// model selected. Store it before saving so a later return preserves it.
func (a *NativeApp) sourceLanguageChanged() {
	if a.settings.ManualLanguages == nil {
		a.settings.ManualLanguages = map[string]string{}
	}
	a.settings.ManualLanguages[a.settings.AsrModel] = a.settings.Language
	a.saveSettings()
}

func targetLanguages() []languageOption {
	return []languageOption{
		{"zh-CN", "cn", locales.LanguageChina() + "-ZH-CN"}, {"en", "gb", locales.LanguageBritain() + "-EN"},
		{"ja", "jp", locales.LanguageJapan() + "-JA"}, {"ko", "kr", locales.LanguageKorea() + "-KO"},
		{"zh-TW", "cn", locales.LanguageTaiwan() + "-ZH-TW"},
	}
}

// Lobe owns the selector, popup and keyboard interaction. Its label slot
// retains the registered flag assets and complete localized language names.
func languageSelect(value *string, options []languageOption, disabled bool) ui.Element {
	items := make([]pickerOption, len(options))
	byID := make(map[string]languageOption, len(options))
	for i, option := range options {
		items[i] = pickerOption{Value: option.ID, Label: option.Label}
		byID[option.ID] = option
	}
	return optionPicker(value, pickerOptions{
		Options: items, Disabled: disabled, Placeholder: *value,
		RenderLabel: func(option pickerOption, _ bool) { languageLabel(byID[option.Value]).Style(s.Grow(1)) },
	}).Style(s.MinWidth(0))
}

// languageLabel is a language's flag, in the 4:3 of flag-icons, before its
// name and code.
func languageLabel(o languageOption) ui.Element {
	return ui.Row().Style(s.Gap(em(8)), s.Align(s.Center), s.MinWidth(0)).Children(func() {
		if flag := languageFlags()[o.Country]; flag != nil {
			ui.Image(flag).Style(s.Width(em(20)), s.Height(em(15)), s.NoShrink(true))
		}
		// Keep selector triggers single-line so switching between short and
		// long language names never changes row height; hover reveals elided text.
		elidedText(o.Label).Style(s.Grow(1))
	})
}
