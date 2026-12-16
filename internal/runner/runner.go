package runner

import (
	"fmt"
	"path"
	"path/filepath"
	"strings"

	"cfpatch/internal/config"
	"cfpatch/internal/github"
	"cfpatch/internal/patcher"
)

const (
	DefaultLwjgl3ifyRepo  = "GTNewHorizons/lwjgl3ify"
	DefaultLwjgl3ifyAsset = "lwjgl3ify-*-curse.zip"
)

// ApplyRequest describes all inputs for a patch run (shared by CLI and GUI).
type ApplyRequest struct {
	InputZip           string
	OutputZip          string
	Recipe             *config.Recipe
	Lwjgl3ify          bool
	Lwjgl3ifyRepo      string
	Lwjgl3ifyTag       string
	Lwjgl3ifyAsset     string
	GitMods            []string
	PatchZips          []string
	Overlays           []string
	AddMods            []string
	RemoveOverrideMods []string
	RemoveProjectIDs   []int64
	RemoveFileIDs      []int64
	JavaVersion        int
	RAMMB              int
	PackName           string
	PackVersion        string
	PackAuthor         string
	CacheDir           string
	NoCache            bool
	DryRun             bool
	Log                func(string)
}

// ApplyResult holds the resolved patcher options and execution report.
type ApplyResult struct {
	Options patcher.Options
	Report  *patcher.Report
}

func (r *ApplyRequest) logf(format string, args ...any) {
	if r.Log != nil {
		r.Log(fmt.Sprintf(format, args...))
	}
}

// DefaultOutputPath derives `<input>-patched.zip` from an input zip path.
func DefaultOutputPath(inputZip string) string {
	ext := filepath.Ext(inputZip)
	base := strings.TrimSuffix(inputZip, ext)
	if ext == "" {
		ext = ".zip"
	}
	return base + "-patched" + ext
}

// Apply fetches any required GitHub assets, merges recipe + overrides, and runs patcher.Apply.
func Apply(req ApplyRequest) (*ApplyResult, error) {
	if strings.TrimSpace(req.InputZip) == "" {
		return nil, fmt.Errorf("input zip path is required")
	}
	outputZip := strings.TrimSpace(req.OutputZip)
	if outputZip == "" {
		outputZip = DefaultOutputPath(req.InputZip)
	}

	ghClient, err := github.NewClient(req.CacheDir, req.NoCache)
	if err != nil {
		return nil, err
	}

	opts := patcher.Options{
		InputZip:  req.InputZip,
		OutputZip: outputZip,
		DryRun:    req.DryRun,
	}

	recipe := req.Recipe

	// 1. Lwjgl3ify preset (explicit request fields override recipe).
	useLwjgl3ify := req.Lwjgl3ify || strings.TrimSpace(req.Lwjgl3ifyTag) != ""
	lwjglRepo := DefaultLwjgl3ifyRepo
	lwjglTag := strings.TrimSpace(req.Lwjgl3ifyTag)
	lwjglAsset := DefaultLwjgl3ifyAsset
	if strings.TrimSpace(req.Lwjgl3ifyRepo) != "" {
		lwjglRepo = strings.TrimSpace(req.Lwjgl3ifyRepo)
	}
	if strings.TrimSpace(req.Lwjgl3ifyAsset) != "" {
		lwjglAsset = strings.TrimSpace(req.Lwjgl3ifyAsset)
	}
	if recipe != nil && recipe.Lwjgl3ify != nil && recipe.Lwjgl3ify.Enabled {
		useLwjgl3ify = true
		if strings.TrimSpace(req.Lwjgl3ifyRepo) == "" && recipe.Lwjgl3ify.Repo != "" {
			lwjglRepo = recipe.Lwjgl3ify.Repo
		}
		if lwjglTag == "" && recipe.Lwjgl3ify.Tag != "" {
			lwjglTag = recipe.Lwjgl3ify.Tag
		}
		if strings.TrimSpace(req.Lwjgl3ifyAsset) == "" && recipe.Lwjgl3ify.Asset != "" {
			lwjglAsset = recipe.Lwjgl3ify.Asset
		}
	}

	if useLwjgl3ify {
		spec, err := github.ParseSpec(lwjglRepo, lwjglTag, lwjglAsset)
		if err != nil {
			return nil, fmt.Errorf("lwjgl3ify spec: %w", err)
		}
		req.logf("[lwjgl3ify] Fetching %s/%s (%s)...", spec.Owner, spec.Repo, displayTag(spec.Tag))
		res, err := ghClient.Fetch(spec, false)
		if err != nil {
			return nil, fmt.Errorf("fetch lwjgl3ify: %w", err)
		}
		req.logf("%s", FormatFetchStatus("lwjgl3ify", res))
		opts.PatchZips = append(opts.PatchZips, res.LocalPath)
	}

	// 2. GitHub Releases & local entries from recipe.
	if recipe != nil {
		for _, ghSpec := range recipe.GitHubReleases {
			spec, err := github.ParseSpec(ghSpec.Repo, ghSpec.Tag, ghSpec.Asset)
			if err != nil {
				return nil, fmt.Errorf("githubReleases entry %q: %w", ghSpec.Repo, err)
			}
			kind := strings.ToLower(strings.TrimSpace(ghSpec.Type))
			preferMod := kind == "mod" || (kind == "" && ghSpec.Asset == "")
			req.logf("[github] Fetching %s/%s (%s)...", spec.Owner, spec.Repo, displayTag(spec.Tag))
			res, err := ghClient.Fetch(spec, preferMod)
			if err != nil {
				return nil, fmt.Errorf("fetch %s: %w", ghSpec.Repo, err)
			}
			req.logf("%s", FormatFetchStatus("github", res))

			if kind == "" {
				if strings.HasSuffix(strings.ToLower(res.AssetName), ".zip") {
					kind = "patch-zip"
				} else {
					kind = "mod"
				}
			}

			switch kind {
			case "patch-zip":
				opts.PatchZips = append(opts.PatchZips, res.LocalPath)
			case "mod":
				opts.ExtraOverrides = append(opts.ExtraOverrides, patcher.ExtraOverride{
					SourcePath: res.LocalPath,
					RelPath:    path.Join("mods", res.AssetName),
				})
			case "override":
				target := ghSpec.Target
				if target == "" {
					target = res.AssetName
				}
				opts.ExtraOverrides = append(opts.ExtraOverrides, patcher.ExtraOverride{
					SourcePath: res.LocalPath,
					RelPath:    target,
				})
			default:
				return nil, fmt.Errorf("unknown githubReleases type %q for %s", ghSpec.Type, ghSpec.Repo)
			}
		}

		// 3. GitMods from recipe (non-CurseForge mods -> overrides/mods/).
		for _, gm := range recipe.GitMods {
			spec, err := github.ParseSpec(gm.URL, gm.Tag, gm.Asset)
			if err != nil {
				return nil, fmt.Errorf("gitMods entry %q: %w", gm.URL, err)
			}
			req.logf("[git-mod] Fetching %s/%s (%s)...", spec.Owner, spec.Repo, displayTag(spec.Tag))
			res, err := ghClient.Fetch(spec, true)
			if err != nil {
				return nil, fmt.Errorf("fetch git-mod %s: %w", gm.URL, err)
			}
			req.logf("%s", FormatFetchStatus("git-mod", res))
			opts.ExtraOverrides = append(opts.ExtraOverrides, patcher.ExtraOverride{
				SourcePath: res.LocalPath,
				RelPath:    path.Join("mods", res.AssetName),
			})
		}

		for _, pz := range recipe.PatchZips {
			opts.PatchZips = append(opts.PatchZips, recipe.ResolvePath(pz))
		}
		for _, ov := range recipe.Overlays {
			opts.Overlays = append(opts.Overlays, recipe.ResolvePath(ov))
		}
		for _, m := range recipe.Mods.Add {
			opts.AddMods = append(opts.AddMods, recipe.ResolvePath(m))
		}
		opts.RemoveOverrideMods = append(opts.RemoveOverrideMods, recipe.Mods.RemoveOverrides...)
		opts.RemoveProjectIDs = append(opts.RemoveProjectIDs, recipe.Mods.RemoveProjectIDs...)
		opts.RemoveFileIDs = append(opts.RemoveFileIDs, recipe.Mods.RemoveFileIDs...)

		if len(recipe.Manifest) > 0 {
			opts.ManifestPatches = append(opts.ManifestPatches, recipe.Manifest)
		}
	}

	// 4. Direct GitMod entries.
	for _, rawURL := range req.GitMods {
		rawURL = strings.TrimSpace(rawURL)
		if rawURL == "" {
			continue
		}
		spec, err := github.ParseSpec(rawURL, "", "")
		if err != nil {
			return nil, fmt.Errorf("--git-mod %q: %w", rawURL, err)
		}
		req.logf("[git-mod] Fetching %s/%s (%s)...", spec.Owner, spec.Repo, displayTag(spec.Tag))
		res, err := ghClient.Fetch(spec, true)
		if err != nil {
			return nil, fmt.Errorf("fetch --git-mod %s: %w", rawURL, err)
		}
		req.logf("%s", FormatFetchStatus("git-mod", res))
		opts.ExtraOverrides = append(opts.ExtraOverrides, patcher.ExtraOverride{
			SourcePath: res.LocalPath,
			RelPath:    path.Join("mods", res.AssetName),
		})
	}

	// 5. Local files and filters.
	opts.PatchZips = append(opts.PatchZips, req.PatchZips...)
	opts.Overlays = append(opts.Overlays, req.Overlays...)
	opts.AddMods = append(opts.AddMods, req.AddMods...)
	opts.RemoveOverrideMods = append(opts.RemoveOverrideMods, req.RemoveOverrideMods...)
	opts.RemoveProjectIDs = append(opts.RemoveProjectIDs, req.RemoveProjectIDs...)
	opts.RemoveFileIDs = append(opts.RemoveFileIDs, req.RemoveFileIDs...)

	// 6. Explicit manifest overrides (highest precedence).
	overrideManifest := make(map[string]any)
	overrideMC := make(map[string]any)
	if req.JavaVersion > 0 {
		overrideMC["javaVersion"] = req.JavaVersion
	}
	if req.RAMMB > 0 {
		overrideMC["recommendedRam"] = req.RAMMB
	}
	if len(overrideMC) > 0 {
		overrideManifest["minecraft"] = overrideMC
	}
	if strings.TrimSpace(req.PackName) != "" {
		overrideManifest["name"] = strings.TrimSpace(req.PackName)
	}
	if strings.TrimSpace(req.PackVersion) != "" {
		overrideManifest["version"] = strings.TrimSpace(req.PackVersion)
	}
	if strings.TrimSpace(req.PackAuthor) != "" {
		overrideManifest["author"] = strings.TrimSpace(req.PackAuthor)
	}
	if len(overrideManifest) > 0 {
		opts.ManifestPatches = append(opts.ManifestPatches, overrideManifest)
	}

	req.logf("Applying patches to %s ...", opts.InputZip)
	report, err := patcher.Apply(opts)
	if err != nil {
		return nil, err
	}

	return &ApplyResult{
		Options: opts,
		Report:  report,
	}, nil
}

func displayTag(tag string) string {
	if tag == "" {
		return "latest"
	}
	return tag
}

// FormatFetchStatus formats a GitHub fetch status line.
func FormatFetchStatus(kind string, res *github.DownloadResult) string {
	status := "downloaded"
	if res.FromCache {
		status = "cached"
	}
	return fmt.Sprintf("[%s] %s/%s@%s -> %s (%s)", kind, res.Owner, res.Repo, res.Tag, res.AssetName, status)
}

// FormatReport formats a patcher report for display.
func FormatReport(opts patcher.Options, report *patcher.Report) string {
	var b strings.Builder
	mode := "Patched"
	if opts.DryRun {
		mode = "Dry-run"
	}
	fmt.Fprintf(&b, "%s: %s -> %s\n", mode, opts.InputZip, opts.OutputZip)
	fmt.Fprintf(&b, "  manifest.json changed:  %v\n", report.ManifestChanged)
	fmt.Fprintf(&b, "  added files:            %d\n", len(report.AddedFiles))
	fmt.Fprintf(&b, "  overwritten files:      %d\n", len(report.OverwrittenFiles))
	fmt.Fprintf(&b, "  removed override mods:  %d\n", len(report.RemovedOverrideFiles))
	fmt.Fprintf(&b, "  removed manifest mods:  %d\n", report.RemovedManifestFiles)

	for _, f := range report.AddedFiles {
		fmt.Fprintf(&b, "    + %s\n", f)
	}
	for _, f := range report.OverwrittenFiles {
		fmt.Fprintf(&b, "    ~ %s\n", f)
	}
	for _, f := range report.RemovedOverrideFiles {
		fmt.Fprintf(&b, "    - %s\n", f)
	}
	return b.String()
}
