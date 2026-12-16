package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Recipe represents a declarative cfpatch JSON configuration file.
type Recipe struct {
	Lwjgl3ify      *Lwjgl3ifyConfig     `json:"lwjgl3ify,omitempty"`
	Manifest       map[string]any       `json:"manifest,omitempty"`
	GitMods        []GitModSpec         `json:"gitMods,omitempty"`
	GitHubReleases []GitHubReleaseSpec  `json:"githubReleases,omitempty"`
	PatchZips      []string             `json:"patchZips,omitempty"`
	Overlays       []string             `json:"overlays,omitempty"`
	Mods           ModsConfig           `json:"mods,omitempty"`
	BaseDir        string               `json:"-"` // Directory of the recipe file for resolving relative paths
}

// Lwjgl3ifyConfig controls automatic lwjgl3ify-*-curse.zip patching.
type Lwjgl3ifyConfig struct {
	Enabled bool   `json:"enabled"`
	Repo    string `json:"repo,omitempty"`  // Defaults to GTNewHorizons/lwjgl3ify
	Tag     string `json:"tag,omitempty"`   // Defaults to "latest"
	Asset   string `json:"asset,omitempty"` // Defaults to "lwjgl3ify-*-curse.zip"
}

// GitModSpec represents a non-CurseForge mod fetched from a GitHub URL.
// It unmarshals from either a plain string URL or a JSON object.
type GitModSpec struct {
	URL   string `json:"url"`
	Tag   string `json:"tag,omitempty"`
	Asset string `json:"asset,omitempty"`
}

func (g *GitModSpec) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		g.URL = strings.TrimSpace(s)
		return nil
	}
	type alias GitModSpec
	var a alias
	if err := json.Unmarshal(data, &a); err != nil {
		return fmt.Errorf("gitMods entry must be a string URL or object: %w", err)
	}
	*g = GitModSpec(a)
	return nil
}

func (g GitModSpec) MarshalJSON() ([]byte, error) {
	if strings.TrimSpace(g.Tag) == "" && strings.TrimSpace(g.Asset) == "" {
		return json.Marshal(strings.TrimSpace(g.URL))
	}
	type alias GitModSpec
	return json.Marshal(alias(g))
}

// GitHubReleaseSpec represents an arbitrary GitHub release asset to download and apply.
type GitHubReleaseSpec struct {
	Repo   string `json:"repo"`             // owner/repo or GitHub URL
	Tag    string `json:"tag,omitempty"`    // Defaults to "latest"
	Asset  string `json:"asset,omitempty"`  // Glob pattern; optional for type="mod"
	Type   string `json:"type,omitempty"`   // "patch-zip", "mod", or "override"
	Target string `json:"target,omitempty"` // Target path under overrides/ when type="override"
}

// ModsConfig controls local mod additions and exclusions.
type ModsConfig struct {
	Add              []string `json:"add,omitempty"`
	RemoveOverrides  []string `json:"removeOverrides,omitempty"`
	RemoveProjectIDs []int64  `json:"removeProjectIds,omitempty"`
	RemoveFileIDs    []int64  `json:"removeFileIds,omitempty"`
}

// LoadRecipe reads and parses a cfpatch JSON recipe file.
func LoadRecipe(path string) (*Recipe, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read recipe %s: %w", path, err)
	}
	var r Recipe
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, fmt.Errorf("parse recipe %s: %w", path, err)
	}
	absPath, err := filepath.Abs(path)
	if err == nil {
		r.BaseDir = filepath.Dir(absPath)
	}
	return &r, nil
}

// ResolvePath resolves a path relative to the recipe's BaseDir if not absolute.
func (r *Recipe) ResolvePath(p string) string {
	if p == "" || filepath.IsAbs(p) || r.BaseDir == "" {
		return p
	}
	return filepath.Join(r.BaseDir, p)
}

// SaveRecipe writes a Recipe as formatted JSON to path.
func SaveRecipe(path string, r *Recipe) error {
	if r == nil {
		return fmt.Errorf("recipe is nil")
	}
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal recipe: %w", err)
	}
	data = append(data, '\n')
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("create recipe directory %s: %w", dir, err)
		}
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("write recipe %s: %w", path, err)
	}
	if absPath, err := filepath.Abs(path); err == nil {
		r.BaseDir = filepath.Dir(absPath)
	}
	return nil
}

// StarterRecipe builds a default starter Recipe matching `cfpatch init`.
func StarterRecipe(withLwjgl3ify bool) *Recipe {
	return &Recipe{
		Lwjgl3ify: &Lwjgl3ifyConfig{
			Enabled: withLwjgl3ify,
			Tag:     "latest",
		},
		Manifest: map[string]any{
			"minecraft": map[string]any{
				"recommendedRam": 8192,
			},
		},
		GitMods: []GitModSpec{
			{URL: "https://github.com/GTNewHorizons/EnderIO"},
		},
		Overlays: []string{},
		Mods: ModsConfig{
			Add:              []string{},
			RemoveOverrides:  []string{},
			RemoveProjectIDs: []int64{},
			RemoveFileIDs:    []int64{},
		},
	}
}
