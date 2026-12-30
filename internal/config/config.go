package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

type Config struct {
	Model            string      `toml:"model"`
	Profile          string      `toml:"profile"`
	Theme            string      `toml:"theme"`
	OutputLimit      int         `toml:"output-limit"`
	MaxTimelineItems int         `toml:"max-timeline-items"`
	CakeBin          string      `toml:"cake-bin"`
	ToolColor        bool        `toml:"tool-color"`
	ToolColorSet     bool        `toml:"-"`
	Suggestions      Suggestions `toml:"suggestions"`
	Watch            Watch       `toml:"watch"`
}

type Suggestions struct {
	Enabled         bool   `toml:"enabled"`
	EnabledSet      bool   `toml:"-"`
	CakeSuggestBin  string `toml:"cake-suggest-bin"`
	Model           string `toml:"model"`
	Profile         string `toml:"profile"`
	ReasoningEffort string `toml:"reasoning-effort"`
}

type Watch struct {
	Enabled    bool          `toml:"enabled"`
	EnabledSet bool          `toml:"-"`
	Interval   string        `toml:"interval"`
	Sources    []WatchSource `toml:"sources"`
}

type WatchSource struct {
	Name    string `toml:"name"`
	Path    string `toml:"path"`
	Pattern string `toml:"pattern"`
	Prompt  string `toml:"prompt"`
}

const (
	DefaultCakeSuggestBin = "cake-suggest"
	DefaultWatchInterval  = "1s"
	minWatchInterval      = 250 * time.Millisecond
	maxWatchInterval      = time.Hour
)

func DefaultSuggestions() Suggestions {
	return Suggestions{CakeSuggestBin: DefaultCakeSuggestBin}
}

func DefaultWatch() Watch {
	return Watch{Interval: DefaultWatchInterval}
}

func (w Watch) Normalize() Watch {
	w.Sources = append([]WatchSource(nil), w.Sources...)
	if w.Interval == "" {
		w.Interval = DefaultWatchInterval
	}
	for i := range w.Sources {
		if w.Sources[i].Pattern == "" {
			w.Sources[i].Pattern = "*"
		}
		w.Sources[i].Name = strings.TrimSpace(w.Sources[i].Name)
		if w.Sources[i].Name == "" {
			w.Sources[i].Name = fmt.Sprintf("source-%d", i+1)
		}
	}
	return w
}

func (w Watch) IntervalDuration() (time.Duration, error) {
	d, err := time.ParseDuration(w.Interval)
	if err != nil {
		return 0, fmt.Errorf("watch.interval must be a duration, got %q", w.Interval)
	}
	if d < minWatchInterval || d > maxWatchInterval {
		return 0, fmt.Errorf("watch.interval must be between %s and %s, got %s", minWatchInterval, maxWatchInterval, d)
	}
	return d, nil
}

func (w Watch) Validate() error {
	if !w.Enabled {
		return nil
	}
	if _, err := w.IntervalDuration(); err != nil {
		return err
	}
	if len(w.Sources) == 0 {
		return errors.New("watch.sources must name at least one path when watch.enabled is true")
	}
	names := make(map[string]bool, len(w.Sources))
	for i, source := range w.Sources {
		if strings.TrimSpace(source.Path) == "" {
			return fmt.Errorf("watch.sources[%d].path must not be empty", i)
		}
		if strings.TrimSpace(source.Prompt) == "" {
			return fmt.Errorf("watch.sources[%d].prompt must not be empty", i)
		}
		if source.Pattern == "" {
			source.Pattern = "*"
		}
		if _, err := filepath.Match(source.Pattern, "x"); err != nil {
			return fmt.Errorf("watch.sources[%d].pattern is invalid: %w", i, err)
		}
		name := strings.TrimSpace(source.Name)
		if name == "" {
			name = fmt.Sprintf("source-%d", i+1)
		}
		if names[name] {
			return fmt.Errorf("watch.sources[%d].name %q is duplicated", i, name)
		}
		names[name] = true
	}
	return nil
}

func (s Suggestions) Validate() error {
	if !s.Enabled {
		return nil
	}
	if s.CakeSuggestBin == "" {
		return errMissingSuggester
	}
	switch s.ReasoningEffort {
	case "", "none", "low", "medium", "high", "xhigh", "max":
	default:
		return fmt.Errorf("suggestions.reasoning-effort must be one of none, low, medium, high, xhigh, or max, got %q", s.ReasoningEffort)
	}
	return nil
}

var errMissingSuggester = errors.New("suggestions.cake-suggest-bin must name an executable")

func DefaultPaths() (xdgPath, localPath string) {
	xdg := os.Getenv("XDG_CONFIG_HOME")
	if !filepath.IsAbs(xdg) {
		if home, err := os.UserHomeDir(); err == nil && filepath.IsAbs(home) {
			xdg = filepath.Join(home, ".config")
		} else {
			xdg = ""
		}
	}
	if xdg != "" {
		xdgPath = filepath.Join(xdg, "cake-repl", "config.toml")
	}
	localPath = ".cake-repl.toml"
	return
}

func Load(path string) (*Config, []string, error) {
	if path == "" {
		return nil, nil, nil
	}
	cfg, meta, err := load(path)
	if err != nil {
		return nil, nil, err
	}
	return cfg, legacyCompactionKeys(meta), nil
}

func LoadProject(path string) (cfg *Config, ignored []string, err error) {
	if path == "" {
		return nil, nil, nil
	}
	cfg, meta, err := load(path)
	if err != nil {
		return nil, nil, err
	}
	if definedFold(meta, "cake-bin") {
		ignored = append(ignored, "cake-bin")
	}
	cfg.CakeBin = ""
	ignored = append(ignored, legacyCompactionKeys(meta)...)
	cfg.Suggestions.CakeSuggestBin = ""
	if definedFold(meta, "suggestions", "cake-suggest-bin") {
		ignored = append(ignored, "suggestions.cake-suggest-bin")
	}
	if definedFold(meta, "suggestions", "model") {
		ignored = append(ignored, "suggestions.model")
		cfg.Suggestions.Model = ""
	}
	if definedFold(meta, "suggestions", "profile") {
		ignored = append(ignored, "suggestions.profile")
		cfg.Suggestions.Profile = ""
	}
	if definedFold(meta, "suggestions", "reasoning-effort") {
		ignored = append(ignored, "suggestions.reasoning-effort")
		cfg.Suggestions.ReasoningEffort = ""
	}
	if definedFold(meta, "suggestions", "enabled") && cfg.Suggestions.Enabled {
		ignored = append(ignored, "suggestions.enabled")
		cfg.Suggestions.Enabled = false
		cfg.Suggestions.EnabledSet = false
	}
	if definedFold(meta, "watch", "enabled") && cfg.Watch.Enabled {
		ignored = append(ignored, "watch.enabled")
		cfg.Watch.Enabled = false
		cfg.Watch.EnabledSet = false
	}
	if definedFold(meta, "watch", "interval") {
		ignored = append(ignored, "watch.interval")
		cfg.Watch.Interval = ""
	}
	if definedFold(meta, "watch", "sources") {
		ignored = append(ignored, "watch.sources")
		cfg.Watch.Sources = nil
	}
	return cfg, ignored, nil
}

func load(path string) (*Config, toml.MetaData, error) {
	cfg := &Config{}
	meta, err := toml.DecodeFile(path, cfg)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, meta, nil
		}
		return nil, meta, err
	}
	cfg.ToolColorSet = definedFold(meta, "tool-color")
	cfg.Suggestions.EnabledSet = definedFold(meta, "suggestions", "enabled")
	cfg.Watch.EnabledSet = definedFold(meta, "watch", "enabled")
	return cfg, meta, nil
}

func legacyCompactionKeys(meta toml.MetaData) []string {
	seen := make(map[string]bool)
	var keys []string
	for _, key := range meta.Keys() {
		if len(key) == 0 || !strings.EqualFold(key[0], "compaction") {
			continue
		}
		parts := make([]string, len(key))
		for i, part := range key {
			parts[i] = strings.ToLower(part)
		}
		path := strings.Join(parts, ".")
		if seen[path] {
			continue
		}
		seen[path] = true
		keys = append(keys, path)
	}
	sort.Strings(keys)
	return keys
}

func definedFold(meta toml.MetaData, path ...string) bool {
	for _, key := range meta.Keys() {
		if len(key) != len(path) {
			continue
		}
		match := true
		for i := range path {
			if !strings.EqualFold(key[i], path[i]) {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

func Merge(dst, src *Config) *Config {
	if dst == nil {
		dst = &Config{}
	}
	if src == nil {
		return dst
	}
	if src.Model != "" {
		dst.Model = src.Model
	}
	if src.Profile != "" {
		dst.Profile = src.Profile
	}
	if src.Theme != "" {
		dst.Theme = src.Theme
	}
	if src.OutputLimit != 0 {
		dst.OutputLimit = src.OutputLimit
	}
	if src.MaxTimelineItems != 0 {
		dst.MaxTimelineItems = src.MaxTimelineItems
	}
	if src.CakeBin != "" {
		dst.CakeBin = src.CakeBin
	}
	if src.ToolColorSet {
		dst.ToolColor = src.ToolColor
		dst.ToolColorSet = true
	}
	mergeSuggestions(&dst.Suggestions, src.Suggestions)
	mergeWatch(&dst.Watch, src.Watch)
	return dst
}

func mergeSuggestions(dst *Suggestions, src Suggestions) {
	if src.EnabledSet {
		dst.Enabled = src.Enabled
		dst.EnabledSet = true
	}
	if src.CakeSuggestBin != "" {
		dst.CakeSuggestBin = src.CakeSuggestBin
	}
	if src.Model != "" {
		dst.Model = src.Model
	}
	if src.Profile != "" {
		dst.Profile = src.Profile
	}
	if src.ReasoningEffort != "" {
		dst.ReasoningEffort = src.ReasoningEffort
	}
}

func MergeWatch(base Watch, file *Config) Watch {
	if file != nil {
		mergeWatch(&base, file.Watch)
	}
	return base.Normalize()
}

func mergeWatch(dst *Watch, src Watch) {
	if src.EnabledSet {
		dst.Enabled = src.Enabled
		dst.EnabledSet = true
	}
	if src.Interval != "" {
		dst.Interval = src.Interval
	}
	if len(src.Sources) > 0 {
		dst.Sources = append([]WatchSource(nil), src.Sources...)
	}
}

func MergeSuggestions(base Suggestions, file *Config) Suggestions {
	if file != nil {
		mergeSuggestions(&base, file.Suggestions)
	}
	return base
}
