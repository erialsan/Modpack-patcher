package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"cfpatch/internal/config"
	"cfpatch/internal/github"
	"cfpatch/internal/patcher"
)

const (
	defaultLwjgl3ifyRepo  = "GTNewHorizons/lwjgl3ify"
	defaultLwjgl3ifyAsset = "lwjgl3ify-*-curse.zip"
)

type stringSliceFlag []string

func (s *stringSliceFlag) String() string { return strings.Join(*s, ",") }
func (s *stringSliceFlag) Set(v string) error {
	*s = append(*s, v)
	return nil
}

type int64SliceFlag []int64

func (s *int64SliceFlag) String() string {
	parts := make([]string, len(*s))
	for i, v := range *s {
		parts[i] = strconv.FormatInt(v, 10)
	}
	return strings.Join(parts, ",")
}
func (s *int64SliceFlag) Set(v string) error {
	n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
	if err != nil {
		return fmt.Errorf("invalid integer %q: %w", v, err)
	}
	*s = append(*s, n)
	return nil
}

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(2)
	}

	sub := os.Args[1]
	args := os.Args[2:]

	var err error
	switch sub {
	case "apply":
		err = runApply(args)
	case "inspect":
		err = runInspect(args)
	case "init":
		err = runInit(args)
	case "-h", "--help", "help":
		printUsage()
		return
	default:
		fmt.Fprintf(os.Stderr, "unknown command: %s\n\n", sub)
		printUsage()
		os.Exit(2)
	}

	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Print(`cfpatch - CurseForge modpack patcher (lwjgl3ify & GitHub mods)

Usage:
  cfpatch apply <input.zip> [flags]
  cfpatch inspect <modpack.zip>
  cfpatch init [output.json] [--lwjgl3ify]

Run "cfpatch <command> --help" for command-specific flags.
`)
}

func runApply(rawArgs []string) error {
	fs := flag.NewFlagSet("apply", flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: cfpatch apply <input.zip> [flags]\n\nFlags:\n")
		fs.PrintDefaults()
	}

	var (
		outputZip     string
		configPath    string
		lwjgl3ify     bool
		lwjgl3ifyTag  string
		gitMods       stringSliceFlag
		patchZips     stringSliceFlag
		overlays      stringSliceFlag
		addMods       stringSliceFlag
		removeMods    stringSliceFlag
		removePIDs    int64SliceFlag
		removeFIDs    int64SliceFlag
		javaVersion   int
		ramMB         int
		packName      string
		packVersion   string
		packAuthor    string
		cacheDir      string
		noCache       bool
		dryRun        bool
	)

	fs.StringVar(&outputZip, "o", "", "Output zip path (default: <input>-patched.zip)")
	fs.StringVar(&outputZip, "output", "", "Output zip path (default: <input>-patched.zip)")
	fs.StringVar(&configPath, "c", "", "Path to cfpatch JSON recipe file")
	fs.StringVar(&configPath, "config", "", "Path to cfpatch JSON recipe file")
	fs.BoolVar(&lwjgl3ify, "lwjgl3ify", false, "Fetch and apply latest GTNewHorizons/lwjgl3ify *-curse.zip")
	fs.StringVar(&lwjgl3ifyTag, "lwjgl3ify-tag", "", "Pin lwjgl3ify release tag (implies --lwjgl3ify, e.g. 3.1.1)")
	fs.Var(&gitMods, "git-mod", "GitHub repo/release/download URL for a non-CurseForge mod (repeatable)")
	fs.Var(&patchZips, "patch-zip", "Local CurseForge patch zip with manifest-additions.json / overrides/ (repeatable)")
	fs.Var(&overlays, "overlay", "Local overlay directory to merge into overrides/ (repeatable)")
	fs.Var(&addMods, "add-mod", "Local .jar file or directory of .jars to add to overrides/mods/ (repeatable)")
	fs.Var(&removeMods, "remove-mod", "Glob or substring pattern to remove from overrides/mods/ (repeatable)")
	fs.Var(&removePIDs, "remove-project-id", "CurseForge projectID to remove from manifest.json files (repeatable)")
	fs.Var(&removeFIDs, "remove-file-id", "CurseForge fileID to remove from manifest.json files (repeatable)")
	fs.IntVar(&javaVersion, "java", 0, "Set manifest.json minecraft.javaVersion (e.g. 25)")
	fs.IntVar(&ramMB, "ram", 0, "Set manifest.json minecraft.recommendedRam in MB (e.g. 8192)")
	fs.StringVar(&packName, "name", "", "Override manifest.json name")
	fs.StringVar(&packVersion, "pack-version", "", "Override manifest.json version")
	fs.StringVar(&packAuthor, "author", "", "Override manifest.json author")
	fs.StringVar(&cacheDir, "cache-dir", "", "Cache directory for downloaded GitHub assets")
	fs.BoolVar(&noCache, "no-cache", false, "Force re-downloading GitHub release assets")
	fs.BoolVar(&dryRun, "dry-run", false, "Show planned changes without writing output zip")

	reordered, err := reorderFlagsBeforePositionals(fs, rawArgs)
	if err != nil {
		return err
	}
	if err := fs.Parse(reordered); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		fs.Usage()
		return fmt.Errorf("missing <input.zip> argument")
	}
	inputZip := fs.Arg(0)
	if outputZip == "" {
		outputZip = defaultOutputPath(inputZip)
	}

	var recipe *config.Recipe
	if configPath != "" {
		recipe, err = config.LoadRecipe(configPath)
		if err != nil {
			return err
		}
	}

	ghClient, err := github.NewClient(cacheDir, noCache)
	if err != nil {
		return err
	}

	opts := patcher.Options{
		InputZip:  inputZip,
		OutputZip: outputZip,
		DryRun:    dryRun,
	}

	// 1. Lwjgl3ify preset (CLI flag overrides recipe).
	useLwjgl3ify := lwjgl3ify || lwjgl3ifyTag != ""
	lwjglRepo := defaultLwjgl3ifyRepo
	lwjglTag := lwjgl3ifyTag
	lwjglAsset := defaultLwjgl3ifyAsset
	if recipe != nil && recipe.Lwjgl3ify != nil && recipe.Lwjgl3ify.Enabled {
		useLwjgl3ify = true
		if recipe.Lwjgl3ify.Repo != "" {
			lwjglRepo = recipe.Lwjgl3ify.Repo
		}
		if lwjglTag == "" && recipe.Lwjgl3ify.Tag != "" {
			lwjglTag = recipe.Lwjgl3ify.Tag
		}
		if recipe.Lwjgl3ify.Asset != "" {
			lwjglAsset = recipe.Lwjgl3ify.Asset
		}
	}

	if useLwjgl3ify {
		spec, err := github.ParseSpec(lwjglRepo, lwjglTag, lwjglAsset)
		if err != nil {
			return fmt.Errorf("lwjgl3ify spec: %w", err)
		}
		res, err := ghClient.Fetch(spec, false)
		if err != nil {
			return fmt.Errorf("fetch lwjgl3ify: %w", err)
		}
		printFetchStatus("lwjgl3ify", res)
		opts.PatchZips = append(opts.PatchZips, res.LocalPath)
	}

	// 2. GitHub Releases from recipe.
	if recipe != nil {
		for _, ghSpec := range recipe.GitHubReleases {
			spec, err := github.ParseSpec(ghSpec.Repo, ghSpec.Tag, ghSpec.Asset)
			if err != nil {
				return fmt.Errorf("githubReleases entry %q: %w", ghSpec.Repo, err)
			}
			kind := strings.ToLower(strings.TrimSpace(ghSpec.Type))
			preferMod := kind == "mod" || (kind == "" && ghSpec.Asset == "")
			res, err := ghClient.Fetch(spec, preferMod)
			if err != nil {
				return fmt.Errorf("fetch %s: %w", ghSpec.Repo, err)
			}
			printFetchStatus("github", res)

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
				return fmt.Errorf("unknown githubReleases type %q for %s", ghSpec.Type, ghSpec.Repo)
			}
		}

		// 3. GitMods from recipe (non-CurseForge mods -> overrides/mods/).
		for _, gm := range recipe.GitMods {
			spec, err := github.ParseSpec(gm.URL, gm.Tag, gm.Asset)
			if err != nil {
				return fmt.Errorf("gitMods entry %q: %w", gm.URL, err)
			}
			res, err := ghClient.Fetch(spec, true)
			if err != nil {
				return fmt.Errorf("fetch git-mod %s: %w", gm.URL, err)
			}
			printFetchStatus("git-mod", res)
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

	// 4. CLI --git-mod entries.
	for _, rawURL := range gitMods {
		spec, err := github.ParseSpec(rawURL, "", "")
		if err != nil {
			return fmt.Errorf("--git-mod %q: %w", rawURL, err)
		}
		res, err := ghClient.Fetch(spec, true)
		if err != nil {
			return fmt.Errorf("fetch --git-mod %s: %w", rawURL, err)
		}
		printFetchStatus("git-mod", res)
		opts.ExtraOverrides = append(opts.ExtraOverrides, patcher.ExtraOverride{
			SourcePath: res.LocalPath,
			RelPath:    path.Join("mods", res.AssetName),
		})
	}

	// 5. CLI local files and filters.
	opts.PatchZips = append(opts.PatchZips, patchZips...)
	opts.Overlays = append(opts.Overlays, overlays...)
	opts.AddMods = append(opts.AddMods, addMods...)
	opts.RemoveOverrideMods = append(opts.RemoveOverrideMods, removeMods...)
	opts.RemoveProjectIDs = append(opts.RemoveProjectIDs, removePIDs...)
	opts.RemoveFileIDs = append(opts.RemoveFileIDs, removeFIDs...)

	// 6. CLI manifest overrides (highest precedence).
	cliManifest := make(map[string]any)
	cliMC := make(map[string]any)
	if javaVersion > 0 {
		cliMC["javaVersion"] = javaVersion
	}
	if ramMB > 0 {
		cliMC["recommendedRam"] = ramMB
	}
	if len(cliMC) > 0 {
		cliManifest["minecraft"] = cliMC
	}
	if packName != "" {
		cliManifest["name"] = packName
	}
	if packVersion != "" {
		cliManifest["version"] = packVersion
	}
	if packAuthor != "" {
		cliManifest["author"] = packAuthor
	}
	if len(cliManifest) > 0 {
		opts.ManifestPatches = append(opts.ManifestPatches, cliManifest)
	}

	report, err := patcher.Apply(opts)
	if err != nil {
		return err
	}

	printReport(opts, report)
	return nil
}

func runInspect(rawArgs []string) error {
	fs := flag.NewFlagSet("inspect", flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: cfpatch inspect <modpack.zip>\n")
	}
	if err := fs.Parse(rawArgs); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		fs.Usage()
		return fmt.Errorf("missing <modpack.zip> argument")
	}

	res, err := patcher.Inspect(fs.Arg(0))
	if err != nil {
		return err
	}

	fmt.Printf("Name:             %s\n", res.Name)
	fmt.Printf("Version:          %s\n", res.Version)
	if res.Author != "" {
		fmt.Printf("Author:           %s\n", res.Author)
	}
	fmt.Printf("Minecraft:        %s\n", res.MCVersion)
	fmt.Printf("ModLoaders:       %s\n", strings.Join(res.ModLoaders, ", "))
	if res.JavaVersion != nil {
		fmt.Printf("JavaVersion:      %v\n", res.JavaVersion)
	}
	if res.RecommendedRAM != nil {
		fmt.Printf("RecommendedRAM:   %v MB\n", res.RecommendedRAM)
	}
	fmt.Printf("OverridesDir:     %s\n", res.OverridesDir)
	fmt.Printf("ManifestFiles:    %d CurseForge mods\n", res.ManifestFiles)
	fmt.Printf("TotalZipEntries:  %d\n", res.TotalEntries)

	if len(res.Patches) > 0 {
		fmt.Printf("ManifestPatches (%d):\n", len(res.Patches))
		for _, p := range res.Patches {
			fmt.Printf("  - %s\n", p)
		}
	}
	if len(res.OverridePatches) > 0 {
		fmt.Printf("OverridePatches (%d):\n", len(res.OverridePatches))
		for _, p := range res.OverridePatches {
			fmt.Printf("  - %s\n", p)
		}
	}
	if len(res.OverrideLibs) > 0 {
		fmt.Printf("OverrideLibraries (%d):\n", len(res.OverrideLibs))
		for _, l := range res.OverrideLibs {
			fmt.Printf("  - %s\n", l)
		}
	}
	if len(res.OverrideMods) > 0 {
		fmt.Printf("OverrideMods (%d):\n", len(res.OverrideMods))
		for _, m := range res.OverrideMods {
			fmt.Printf("  - %s\n", m)
		}
	}
	return nil
}

func runInit(rawArgs []string) error {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	var withLwjgl3ify bool
	fs.BoolVar(&withLwjgl3ify, "lwjgl3ify", true, "Enable lwjgl3ify preset in starter recipe")
	reordered, err := reorderFlagsBeforePositionals(fs, rawArgs)
	if err != nil {
		return err
	}
	if err := fs.Parse(reordered); err != nil {
		return err
	}

	outPath := "cfpatch.json"
	if fs.NArg() >= 1 {
		outPath = fs.Arg(0)
	}

	starter := map[string]any{
		"lwjgl3ify": map[string]any{
			"enabled": withLwjgl3ify,
			"tag":     "latest",
		},
		"manifest": map[string]any{
			"minecraft": map[string]any{
				"recommendedRam": 8192,
			},
		},
		"gitMods": []any{
			"https://github.com/GTNewHorizons/EnderIO",
		},
		"overlays": []string{},
		"mods": map[string]any{
			"add":              []string{},
			"removeOverrides":  []string{},
			"removeProjectIds": []int64{},
			"removeFileIds":    []int64{},
		},
	}

	data, err := json.MarshalIndent(starter, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := os.WriteFile(outPath, data, 0o644); err != nil {
		return err
	}
	fmt.Printf("Created starter recipe: %s\n", outPath)
	return nil
}

func printFetchStatus(kind string, res *github.DownloadResult) {
	status := "downloaded"
	if res.FromCache {
		status = "cached"
	}
	fmt.Printf("[%s] %s/%s@%s -> %s (%s)\n", kind, res.Owner, res.Repo, res.Tag, res.AssetName, status)
}

func printReport(opts patcher.Options, report *patcher.Report) {
	mode := "Patched"
	if opts.DryRun {
		mode = "Dry-run"
	}
	fmt.Printf("\n%s: %s -> %s\n", mode, opts.InputZip, opts.OutputZip)
	fmt.Printf("  manifest.json changed:  %v\n", report.ManifestChanged)
	fmt.Printf("  added files:            %d\n", len(report.AddedFiles))
	fmt.Printf("  overwritten files:      %d\n", len(report.OverwrittenFiles))
	fmt.Printf("  removed override mods:  %d\n", len(report.RemovedOverrideFiles))
	fmt.Printf("  removed manifest mods:  %d\n", report.RemovedManifestFiles)

	for _, f := range report.AddedFiles {
		fmt.Printf("    + %s\n", f)
	}
	for _, f := range report.OverwrittenFiles {
		fmt.Printf("    ~ %s\n", f)
	}
	for _, f := range report.RemovedOverrideFiles {
		fmt.Printf("    - %s\n", f)
	}
}

func defaultOutputPath(inputZip string) string {
	ext := filepath.Ext(inputZip)
	base := strings.TrimSuffix(inputZip, ext)
	if ext == "" {
		ext = ".zip"
	}
	return base + "-patched" + ext
}

// reorderFlagsBeforePositionals moves flags ahead of positional arguments so users can write
// `cfpatch apply input.zip --lwjgl3ify -o out.zip` freely with stdlib flag.FlagSet.
func reorderFlagsBeforePositionals(fs *flag.FlagSet, args []string) ([]string, error) {
	boolFlags := make(map[string]bool)
	fs.VisitAll(func(f *flag.Flag) {
		type boolFlagger interface{ IsBoolFlag() bool }
		if bf, ok := f.Value.(boolFlagger); ok && bf.IsBoolFlag() {
			boolFlags[f.Name] = true
		}
	})

	var flagsPart, posPart []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			posPart = append(posPart, args[i+1:]...)
			break
		}
		if strings.HasPrefix(arg, "-") && arg != "-" {
			flagsPart = append(flagsPart, arg)
			name := strings.TrimLeft(arg, "-")
			if strings.Contains(name, "=") {
				continue
			}
			if !boolFlags[name] && i+1 < len(args) {
				i++
				flagsPart = append(flagsPart, args[i])
			}
		} else {
			posPart = append(posPart, arg)
		}
	}
	return append(flagsPart, posPart...), nil
}
