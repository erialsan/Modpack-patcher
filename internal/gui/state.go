package gui

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"cfpatch/internal/config"
	"cfpatch/internal/runner"
)

// patchState holds the editable patch configuration in the GUI,
// bridging between form widgets, config.Recipe, and runner.ApplyRequest.
type patchState struct {
	RecipePath string
	BaseDir    string

	Lwjgl3ifyEnabled bool
	Lwjgl3ifyRepo    string
	Lwjgl3ifyTag     string
	Lwjgl3ifyAsset   string

	PackName    string
	PackVersion string
	PackAuthor  string
	JavaVersion string
	RAMMB       string

	// Preserves arbitrary extra manifest fields and githubReleases from loaded recipes.
	ExtraManifest  map[string]any
	GitHubReleases []config.GitHubReleaseSpec

	GitMods          []config.GitModSpec
	AddMods          []string
	Overlays         []string
	PatchZips        []string
	RemoveOverrides  []string
	RemoveProjectIDs []int64
	RemoveFileIDs    []int64
}

func newEmptyState() *patchState {
	return &patchState{}
}

func stateFromRecipe(r *config.Recipe, recipePath string) *patchState {
	s := &patchState{
		RecipePath: recipePath,
	}
	if r == nil {
		return s
	}
	s.BaseDir = r.BaseDir

	if r.Lwjgl3ify != nil {
		s.Lwjgl3ifyEnabled = r.Lwjgl3ify.Enabled
		s.Lwjgl3ifyRepo = r.Lwjgl3ify.Repo
		s.Lwjgl3ifyTag = r.Lwjgl3ify.Tag
		s.Lwjgl3ifyAsset = r.Lwjgl3ify.Asset
	}

	if len(r.Manifest) > 0 {
		extra := cloneMap(r.Manifest)
		if v, ok := extra["name"].(string); ok {
			s.PackName = v
			delete(extra, "name")
		}
		if v, ok := extra["version"].(string); ok {
			s.PackVersion = v
			delete(extra, "version")
		}
		if v, ok := extra["author"].(string); ok {
			s.PackAuthor = v
			delete(extra, "author")
		}
		if mc, ok := extra["minecraft"].(map[string]any); ok {
			if jv, ok := toIntString(mc["javaVersion"]); ok {
				s.JavaVersion = jv
				delete(mc, "javaVersion")
			}
			if ram, ok := toIntString(mc["recommendedRam"]); ok {
				s.RAMMB = ram
				delete(mc, "recommendedRam")
			}
			if len(mc) == 0 {
				delete(extra, "minecraft")
			}
		}
		if len(extra) > 0 {
			s.ExtraManifest = extra
		}
	}

	s.GitHubReleases = append([]config.GitHubReleaseSpec(nil), r.GitHubReleases...)
	s.GitMods = append([]config.GitModSpec(nil), r.GitMods...)
	s.AddMods = append([]string(nil), r.Mods.Add...)
	s.Overlays = append([]string(nil), r.Overlays...)
	s.PatchZips = append([]string(nil), r.PatchZips...)
	s.RemoveOverrides = append([]string(nil), r.Mods.RemoveOverrides...)
	s.RemoveProjectIDs = append([]int64(nil), r.Mods.RemoveProjectIDs...)
	s.RemoveFileIDs = append([]int64(nil), r.Mods.RemoveFileIDs...)

	return s
}

func (s *patchState) toRecipe() (*config.Recipe, error) {
	javaVal, err := parseOptionalPositiveInt(s.JavaVersion, "Java バージョン")
	if err != nil {
		return nil, err
	}
	ramVal, err := parseOptionalPositiveInt(s.RAMMB, "推奨 RAM (MB)")
	if err != nil {
		return nil, err
	}

	r := &config.Recipe{
		BaseDir:        s.BaseDir,
		GitHubReleases: append([]config.GitHubReleaseSpec(nil), s.GitHubReleases...),
		GitMods:        append([]config.GitModSpec(nil), s.GitMods...),
		PatchZips:      append([]string(nil), s.PatchZips...),
		Overlays:       append([]string(nil), s.Overlays...),
		Mods: config.ModsConfig{
			Add:              append([]string(nil), s.AddMods...),
			RemoveOverrides:  append([]string(nil), s.RemoveOverrides...),
			RemoveProjectIDs: append([]int64(nil), s.RemoveProjectIDs...),
			RemoveFileIDs:    append([]int64(nil), s.RemoveFileIDs...),
		},
	}

	if s.Lwjgl3ifyEnabled || strings.TrimSpace(s.Lwjgl3ifyTag) != "" ||
		strings.TrimSpace(s.Lwjgl3ifyRepo) != "" || strings.TrimSpace(s.Lwjgl3ifyAsset) != "" {
		tag := strings.TrimSpace(s.Lwjgl3ifyTag)
		if s.Lwjgl3ifyEnabled && tag == "" {
			tag = "latest"
		}
		r.Lwjgl3ify = &config.Lwjgl3ifyConfig{
			Enabled: s.Lwjgl3ifyEnabled,
			Repo:    strings.TrimSpace(s.Lwjgl3ifyRepo),
			Tag:     tag,
			Asset:   strings.TrimSpace(s.Lwjgl3ifyAsset),
		}
	}

	manifest := cloneMap(s.ExtraManifest)
	if manifest == nil {
		manifest = make(map[string]any)
	}
	if v := strings.TrimSpace(s.PackName); v != "" {
		manifest["name"] = v
	}
	if v := strings.TrimSpace(s.PackVersion); v != "" {
		manifest["version"] = v
	}
	if v := strings.TrimSpace(s.PackAuthor); v != "" {
		manifest["author"] = v
	}

	if javaVal > 0 || ramVal > 0 {
		mc, _ := manifest["minecraft"].(map[string]any)
		if mc == nil {
			mc = make(map[string]any)
		}
		if javaVal > 0 {
			mc["javaVersion"] = javaVal
		}
		if ramVal > 0 {
			mc["recommendedRam"] = ramVal
		}
		manifest["minecraft"] = mc
	}
	if len(manifest) > 0 {
		r.Manifest = manifest
	}

	return r, nil
}

func (s *patchState) toApplyRequest(inputZip, outputZip, cacheDir string, noCache, dryRun bool, logFn func(string)) (runner.ApplyRequest, error) {
	recipe, err := s.toRecipe()
	if err != nil {
		return runner.ApplyRequest{}, err
	}
	return runner.ApplyRequest{
		InputZip:  strings.TrimSpace(inputZip),
		OutputZip: strings.TrimSpace(outputZip),
		Recipe:    recipe,
		CacheDir:  strings.TrimSpace(cacheDir),
		NoCache:   noCache,
		DryRun:    dryRun,
		Log:       logFn,
	}, nil
}

func parseOptionalPositiveInt(raw, label string) (int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, nil
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v <= 0 {
		return 0, fmt.Errorf("%s には正の整数を入力してください（入力値: %q）", label, raw)
	}
	return v, nil
}

// parseIDList parses one or more int64 IDs separated by commas, whitespace, or newlines.
func parseIDList(raw string) ([]int64, error) {
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ';' || r == ' ' || r == '\t' || r == '\n' || r == '\r'
	})
	if len(fields) == 0 {
		return nil, fmt.Errorf("ID を入力してください")
	}
	out := make([]int64, 0, len(fields))
	for _, f := range fields {
		n, err := strconv.ParseInt(f, 10, 64)
		if err != nil || n <= 0 {
			return nil, fmt.Errorf("無効な ID %q（正の整数を指定してください）", f)
		}
		out = append(out, n)
	}
	return out, nil
}

func formatGitMod(g config.GitModSpec) string {
	var extras []string
	if strings.TrimSpace(g.Tag) != "" {
		extras = append(extras, "tag="+strings.TrimSpace(g.Tag))
	}
	if strings.TrimSpace(g.Asset) != "" {
		extras = append(extras, "asset="+strings.TrimSpace(g.Asset))
	}
	if len(extras) == 0 {
		return g.URL
	}
	return fmt.Sprintf("%s  [%s]", g.URL, strings.Join(extras, ", "))
}

func formatGitHubRelease(g config.GitHubReleaseSpec) string {
	var parts []string
	if g.Tag != "" {
		parts = append(parts, "tag="+g.Tag)
	}
	if g.Type != "" {
		parts = append(parts, "type="+g.Type)
	}
	if g.Asset != "" {
		parts = append(parts, "asset="+g.Asset)
	}
	if g.Target != "" {
		parts = append(parts, "target="+g.Target)
	}
	if len(parts) == 0 {
		return g.Repo
	}
	return fmt.Sprintf("%s  [%s]", g.Repo, strings.Join(parts, ", "))
}

func toIntString(v any) (string, bool) {
	switch n := v.(type) {
	case int:
		return strconv.Itoa(n), true
	case int64:
		return strconv.FormatInt(n, 10), true
	case float64:
		return strconv.FormatInt(int64(n), 10), true
	case json.Number:
		if i, err := n.Int64(); err == nil {
			return strconv.FormatInt(i, 10), true
		}
	}
	return "", false
}

func cloneMap(src map[string]any) map[string]any {
	if src == nil {
		return nil
	}
	cp := make(map[string]any, len(src))
	for k, v := range src {
		cp[k] = cloneAny(v)
	}
	return cp
}

func cloneAny(v any) any {
	switch val := v.(type) {
	case map[string]any:
		return cloneMap(val)
	case []any:
		cp := make([]any, len(val))
		for i, it := range val {
			cp[i] = cloneAny(it)
		}
		return cp
	default:
		return val
	}
}

func containsString(items []string, target string) bool {
	for _, it := range items {
		if it == target {
			return true
		}
	}
	return false
}

func containsInt64(items []int64, target int64) bool {
	for _, it := range items {
		if it == target {
			return true
		}
	}
	return false
}
