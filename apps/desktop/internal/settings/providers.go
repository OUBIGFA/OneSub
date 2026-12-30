package settings

import (
	"errors"
	"net/url"
	"slices"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/translator"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
)

// Provider is one model service: its address, protocols and models serve
// every feature that needs a model (translation, correction, OneBot and
// image generation). It owns its model catalog and last selection. Secrets remain in the
// Windows credential store, scoped to this identity and the exact endpoint.
//
// Models are the ones the user keeps for this provider: several may be kept
// at once, and any of them may be the one in use. Catalog is what the
// endpoint offered when it was last asked: the list the user keeps models
// from. Successful discovery removes unavailable choices; manual choices stay
// usable offline when discovery is unsupported or fails.
type Provider struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	URL  string `json:"url"`
	API  string `json:"api"`
	// ImageAPI is the protocol of image generation (imagegen.Protocols;
	// "" is the OpenAI Images API).
	ImageAPI  string                 `json:"imageApi,omitempty"`
	Model     string                 `json:"model"`
	Models    []translator.ModelInfo `json:"models,omitempty"`
	Catalog   []translator.ModelInfo `json:"catalog,omitempty"`
	LegacyKey bool                   `json:"legacyKey,omitempty"`
}

// KeepsModel reports whether the model is kept for this provider.
func (p *Provider) KeepsModel(id string) bool {
	for _, m := range p.Models {
		if m.ID == id {
			return true
		}
	}
	return false
}

// KeepModel keeps a model, with the limits the endpoint advertises for it,
// without touching the limits the user entered by hand.
func (p *Provider) KeepModel(info translator.ModelInfo) {
	for i, m := range p.Models {
		if m.ID != info.ID {
			continue
		}
		if m.LimitsSource != "manual" {
			p.Models[i] = info
		} else {
			p.Models[i].ReasoningEfforts = info.ReasoningEfforts
		}
		return
	}
	p.Models = append(p.Models, info)
}

// DropModel takes a model out of the kept ones.
func (p *Provider) DropModel(id string) {
	for i, m := range p.Models {
		if m.ID == id {
			p.Models = append(p.Models[:i], p.Models[i+1:]...)
			return
		}
	}
}

// ReplaceProviderCatalog applies only a successful explicit discovery. Missing
// models lose their saved/active selection; surviving manual limits are kept.
// Clear both active fields before Save/SyncProvider can re-add an expired ID.
func (s *Settings) ReplaceProviderCatalog(items []translator.ModelInfo) {
	p := s.Provider()
	if p == nil {
		return
	}
	p.Catalog = append([]translator.ModelInfo{}, items...)
	available := make(map[string]bool, len(items))
	for _, item := range items {
		available[item.ID] = true
	}
	p.Models = slices.DeleteFunc(p.Models, func(info translator.ModelInfo) bool { return !available[info.ID] })
	for _, item := range items {
		if p.KeepsModel(item.ID) {
			p.KeepModel(item)
		}
	}
	if !available[s.ProviderModel] {
		s.ProviderModel, p.Model = "", ""
	}
}

func (s *Settings) Provider() *Provider {
	for i := range s.Providers {
		if s.Providers[i].ID == s.ActiveProvider {
			return &s.Providers[i]
		}
	}
	return nil
}

func (s *Settings) restoreProviders() {
	if len(s.Providers) == 0 && strings.TrimSpace(s.ProviderURL) != "" {
		name := s.ProviderURL
		if u, err := url.Parse(s.ProviderURL); err == nil && u.Host != "" {
			name = u.Host
		}
		s.Providers = []Provider{{ID: "legacy", Name: name, URL: s.ProviderURL, API: s.ProviderAPI, Model: s.ProviderModel, LegacyKey: true}}
		s.ActiveProvider = "legacy"
	}
	p := s.Provider()
	if p == nil && len(s.Providers) > 0 {
		s.ActiveProvider = s.Providers[0].ID
		p = &s.Providers[0]
	}
	if p != nil {
		s.ProviderURL, s.ProviderAPI, s.ProviderModel = p.URL, p.API, p.Model
		// Older builds mixed advertised and retained models in Models.
		// Preserve that list rather than guessing which entries to delete:
		// an empty Catalog is also valid for manually configured services.
	}
	s.SyncProvider()
}

// SyncProvider keeps the legacy active fields for existing installs and MCP
// clients; other saved providers are never overwritten by editing this one.
func (s *Settings) SyncProvider() {
	if p := s.Provider(); p != nil {
		p.URL, p.API, p.Model = s.ProviderURL, s.ProviderAPI, s.ProviderModel
		if p.Model != "" && s.ModelInfo() == nil {
			p.Models = append(p.Models, translator.ModelInfo{ID: p.Model})
		}
	}
}

func (s *Settings) SelectProvider(id string) bool {
	for i := range s.Providers {
		if s.Providers[i].ID != id {
			continue
		}
		s.SyncProvider()
		s.ActiveProvider = id
		p := &s.Providers[i]
		s.ProviderURL, s.ProviderAPI, s.ProviderModel = p.URL, p.API, p.Model
		return true
	}
	return false
}

func (s *Settings) ModelInfo() *translator.ModelInfo {
	if p := s.Provider(); p != nil {
		for i := range p.Models {
			if p.Models[i].ID == s.ProviderModel {
				return &p.Models[i]
			}
		}
	}
	return nil
}

// CredentialScope prevents a saved key following an edited endpoint. The one
// migrated provider keeps the existing endpoint-key association without copying
// a secret into settings or using another provider's key as a fallback.
func (s *Settings) CredentialScope() string {
	if p := s.Provider(); p != nil {
		return p.credentialScope(s.ProviderURL)
	}
	return s.ProviderURL
}

func (p *Provider) credentialScope(endpoint string) string {
	if p.LegacyKey {
		return endpoint
	}
	return "provider:" + p.ID + ":" + strings.TrimRight(strings.TrimSpace(endpoint), "/")
}

// RebuildPhase is the service and model that rebuild timing by sense groups
// when SplitRebuild is on, with the scope of its key: nil when it is off or
// timing is not rebuilt. An unfinished choice is an error, not a silent
// return to one model.
func (s *Settings) RebuildPhase() (*translator.Phase, string, error) {
	if !s.SplitRebuild || !s.OptimizeTimeline {
		return nil, "", nil
	}
	return s.phase(s.RebuildProvider, s.RebuildModel, locales.TranslationRebuildUnset())
}

// CorrectionPhase is the service and model that correct recognition errors
// when CorrectRecognition is on, with the scope of its key; nil when off.
func (s *Settings) CorrectionPhase() (*translator.Phase, string, error) {
	if !s.CorrectRecognition {
		return nil, "", nil
	}
	return s.phase(s.CorrectionProvider, s.CorrectionModel, locales.CorrectionUnset())
}

// OneBotPhase is the service and model of OneBot, with the scope of its
// key: the chosen provider and model, else the translation service in use.
func (s *Settings) OneBotPhase() (*translator.Phase, string, error) {
	if s.OneBotProvider == "" {
		return s.phase(s.ActiveProvider, s.ProviderModel, locales.OneBotModelUnset())
	}
	return s.phase(s.OneBotProvider, s.OneBotModel, locales.OneBotModelUnset())
}

// ImagePhase is the service, model and image protocol that draw cover
// backgrounds, with the scope of the key.
func (s *Settings) ImagePhase() (phase *translator.Phase, protocol, scope string, err error) {
	phase, scope, err = s.phase(s.ImageProvider, s.ImageModel, locales.StudioCoverImageNeeded())
	for _, p := range s.Providers {
		if p.ID == s.ImageProvider {
			protocol = p.ImageAPI
		}
	}
	return phase, protocol, scope, err
}

func (s *Settings) phase(provider, model, unset string) (*translator.Phase, string, error) {
	for i := range s.Providers {
		p := &s.Providers[i]
		if p.ID != provider {
			continue
		}
		endpoint, api := p.URL, p.API
		if p.ID == s.ActiveProvider {
			endpoint, api = s.ProviderURL, s.ProviderAPI // edits not yet synced to the provider
		}
		if strings.TrimSpace(endpoint) == "" || strings.TrimSpace(model) == "" {
			break
		}
		phase := &translator.Phase{Endpoint: endpoint, API: api, Model: model}
		for _, m := range p.Models {
			if m.ID == model {
				phase.MaxOutputTokens = m.MaxOutputTokens
			}
		}
		return phase, p.credentialScope(endpoint), nil
	}
	return nil, "", errors.New(unset)
}
