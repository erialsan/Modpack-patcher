package main

import (
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"

	"cfpatch/internal/config"
	"cfpatch/internal/gui"
	"cfpatch/internal/patcher"
	"cfpatch/internal/runner"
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
		if err := gui.Run(); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}
		return
	}

	sub := os.Args[1]
	args := os.Args[2:]

	var err error
	switch sub {
	case "gui":
		err = gui.Run()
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
  cfpatch                        Launch GUI
  cfpatch gui                    Launch GUI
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
		outputZip    string
		configPath   string
		lwjgl3ify    bool
		lwjgl3ifyTag string
		gitMods      stringSliceFlag
		patchZips    stringSliceFlag
		overlays     stringSliceFlag
		addMods      stringSliceFlag
		removeMods   stringSliceFlag
		removePIDs   int64SliceFlag
		removeFIDs   int64SliceFlag
		javaVersion  int
		ramMB        int
		packName     string
		packVersion  string
		packAuthor   string
		cacheDir     string
		noCache      bool
		dryRun       bool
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

	var recipe *config.Recipe
	if configPath != "" {
		recipe, err = config.LoadRecipe(configPath)
		if err != nil {
			return err
		}
	}

	res, err := runner.Apply(runner.ApplyRequest{
		InputZip:           fs.Arg(0),
		OutputZip:          outputZip,
		Recipe:             recipe,
		Lwjgl3ify:          lwjgl3ify,
		Lwjgl3ifyTag:       lwjgl3ifyTag,
		GitMods:            gitMods,
		PatchZips:          patchZips,
		Overlays:           overlays,
		AddMods:            addMods,
		RemoveOverrideMods: removeMods,
		RemoveProjectIDs:   removePIDs,
		RemoveFileIDs:      removeFIDs,
		JavaVersion:        javaVersion,
		RAMMB:              ramMB,
		PackName:           packName,
		PackVersion:        packVersion,
		PackAuthor:         packAuthor,
		CacheDir:           cacheDir,
		NoCache:            noCache,
		DryRun:             dryRun,
		Log: func(line string) {
			fmt.Println(line)
		},
	})
	if err != nil {
		return err
	}

	fmt.Print("\n" + runner.FormatReport(res.Options, res.Report))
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

	starter := config.StarterRecipe(withLwjgl3ify)
	if err := config.SaveRecipe(outPath, starter); err != nil {
		return err
	}
	fmt.Printf("Created starter recipe: %s\n", outPath)
	return nil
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
