package patcher

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// ExtraOverride maps a local source file to a relative path inside the modpack's overrides directory.
type ExtraOverride struct {
	SourcePath string
	RelPath    string // e.g. "mods/bogosorter-1.4.2-GTNH.jar" or "libraries/foo.jar"
}

// Options configures a single modpack patch run.
type Options struct {
	InputZip           string
	OutputZip          string
	PatchZips          []string
	Overlays           []string
	AddMods            []string
	ExtraOverrides     []ExtraOverride
	ManifestPatches    []map[string]any
	RemoveOverrideMods []string
	RemoveProjectIDs   []int64
	RemoveFileIDs      []int64
	DryRun             bool
}

// Report summarizes all changes made (or planned in DryRun) by Apply.
type Report struct {
	OverridesDir         string
	AddedFiles           []string
	OverwrittenFiles     []string
	RemovedOverrideFiles []string
	RemovedManifestFiles int
	ManifestChanged      bool
	FinalManifest        map[string]any
}

type stagedFile struct {
	// Either data is non-nil (in-memory) or diskPath / zipFile is set.
	data     []byte
	diskPath string
	zipSrc   *zip.File
	modTime  time.Time
}

// Apply patches InputZip according to opts and writes the result to OutputZip (unless DryRun).
func Apply(opts Options) (*Report, error) {
	inReader, err := zip.OpenReader(opts.InputZip)
	if err != nil {
		return nil, fmt.Errorf("open input zip %s: %w", opts.InputZip, err)
	}
	defer inReader.Close()

	// Locate and parse manifest.json.
	var origManifestBytes []byte
	existingPaths := make(map[string]bool, len(inReader.File))
	for _, f := range inReader.File {
		clean := normalizeZipPath(f.Name)
		if clean == "" || f.FileInfo().IsDir() {
			continue
		}
		existingPaths[clean] = true
		if clean == "manifest.json" {
			rc, err := f.Open()
			if err != nil {
				return nil, fmt.Errorf("open manifest.json in %s: %w", opts.InputZip, err)
			}
			origManifestBytes, err = io.ReadAll(rc)
			rc.Close()
			if err != nil {
				return nil, fmt.Errorf("read manifest.json in %s: %w", opts.InputZip, err)
			}
		}
	}
	if origManifestBytes == nil {
		return nil, fmt.Errorf("manifest.json not found in %s", opts.InputZip)
	}

	origManifest, err := ParseManifestJSON(origManifestBytes)
	if err != nil {
		return nil, fmt.Errorf("parse manifest.json: %w", err)
	}
	manifest := deepCopyValue(origManifest).(map[string]any)
	overridesDir := strings.Trim(normalizeZipPath(GetOverridesDir(manifest)), "/")
	if overridesDir == "" {
		overridesDir = "overrides"
	}

	// Keep patch zip readers open until output zip is written.
	var patchZipReaders []*zip.ReadCloser
	defer func() {
		for _, r := range patchZipReaders {
			_ = r.Close()
		}
	}()

	staged := make(map[string]stagedFile)

	// 1. Apply patch zips (e.g. lwjgl3ify-*-curse.zip).
	for _, pzPath := range opts.PatchZips {
		zr, err := zip.OpenReader(pzPath)
		if err != nil {
			return nil, fmt.Errorf("open patch zip %s: %w", pzPath, err)
		}
		patchZipReaders = append(patchZipReaders, zr)

		hasOverridesPrefix := false
		for _, f := range zr.File {
			c := normalizeZipPath(f.Name)
			if strings.HasPrefix(c, "overrides/") || c == "manifest-additions.json" {
				hasOverridesPrefix = true
				break
			}
		}

		for _, f := range zr.File {
			if f.FileInfo().IsDir() {
				continue
			}
			clean := normalizeZipPath(f.Name)
			if clean == "" {
				continue
			}
			if clean == "manifest-additions.json" {
				rc, err := f.Open()
				if err != nil {
					return nil, fmt.Errorf("open manifest-additions.json in %s: %w", pzPath, err)
				}
				b, err := io.ReadAll(rc)
				rc.Close()
				if err != nil {
					return nil, fmt.Errorf("read manifest-additions.json in %s: %w", pzPath, err)
				}
				additions, err := ParseManifestJSON(b)
				if err != nil {
					return nil, fmt.Errorf("parse manifest-additions.json in %s: %w", pzPath, err)
				}
				DeepMerge(manifest, additions)
				continue
			}

			var targetPath string
			if hasOverridesPrefix {
				if strings.HasPrefix(clean, "overrides/") {
					rel := strings.TrimPrefix(clean, "overrides/")
					targetPath = path.Join(overridesDir, rel)
				} else {
					// Skip non-override metadata files in patch zip.
					continue
				}
			} else {
				targetPath = path.Join(overridesDir, clean)
			}

			staged[targetPath] = stagedFile{
				zipSrc:  f,
				modTime: f.Modified,
			}
		}
	}

	// 2. Apply local overlay directories.
	for _, overlayDir := range opts.Overlays {
		additionsPath := filepath.Join(overlayDir, "manifest-additions.json")
		if b, err := os.ReadFile(additionsPath); err == nil {
			additions, err := ParseManifestJSON(b)
			if err != nil {
				return nil, fmt.Errorf("parse %s: %w", additionsPath, err)
			}
			DeepMerge(manifest, additions)
		}

		walkRoot := overlayDir
		if info, err := os.Stat(filepath.Join(overlayDir, "overrides")); err == nil && info.IsDir() {
			walkRoot = filepath.Join(overlayDir, "overrides")
		}

		err := filepath.WalkDir(walkRoot, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			rel, err := filepath.Rel(walkRoot, p)
			if err != nil {
				return err
			}
			relSlash := filepath.ToSlash(rel)
			if walkRoot == overlayDir && (relSlash == "manifest-additions.json" || relSlash == "cfpatch.json") {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			targetPath := path.Join(overridesDir, normalizeZipPath(relSlash))
			staged[targetPath] = stagedFile{
				diskPath: p,
				modTime:  info.ModTime(),
			}
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("walk overlay %s: %w", overlayDir, err)
		}
	}

	// 3. Apply local AddMods (files or directories of .jar files).
	for _, modPath := range opts.AddMods {
		info, err := os.Stat(modPath)
		if err != nil {
			return nil, fmt.Errorf("stat mod path %s: %w", modPath, err)
		}
		if info.IsDir() {
			entries, err := os.ReadDir(modPath)
			if err != nil {
				return nil, fmt.Errorf("read mod dir %s: %w", modPath, err)
			}
			for _, e := range entries {
				if e.IsDir() {
					continue
				}
				name := e.Name()
				if !strings.HasSuffix(strings.ToLower(name), ".jar") {
					continue
				}
				full := filepath.Join(modPath, name)
				fi, err := e.Info()
				if err != nil {
					return nil, err
				}
				targetPath := path.Join(overridesDir, "mods", name)
				staged[targetPath] = stagedFile{
					diskPath: full,
					modTime:  fi.ModTime(),
				}
			}
		} else {
			targetPath := path.Join(overridesDir, "mods", filepath.Base(modPath))
			staged[targetPath] = stagedFile{
				diskPath: modPath,
				modTime:  info.ModTime(),
			}
		}
	}

	// 4. Apply ExtraOverrides (e.g. GitHub-downloaded mod jars or custom overrides).
	for _, extra := range opts.ExtraOverrides {
		info, err := os.Stat(extra.SourcePath)
		if err != nil {
			return nil, fmt.Errorf("stat extra override %s: %w", extra.SourcePath, err)
		}
		rel := normalizeZipPath(extra.RelPath)
		if rel == "" {
			return nil, fmt.Errorf("invalid override relative path %q", extra.RelPath)
		}
		targetPath := path.Join(overridesDir, rel)
		staged[targetPath] = stagedFile{
			diskPath: extra.SourcePath,
			modTime:  info.ModTime(),
		}
	}

	// 5. Apply explicit manifest patches (recipe manifest + CLI flags).
	for _, mp := range opts.ManifestPatches {
		if len(mp) > 0 {
			DeepMerge(manifest, mp)
		}
	}

	// 6. Filter manifest.json files list.
	rmPIDs := make(map[int64]bool, len(opts.RemoveProjectIDs))
	for _, id := range opts.RemoveProjectIDs {
		rmPIDs[id] = true
	}
	rmFIDs := make(map[int64]bool, len(opts.RemoveFileIDs))
	for _, id := range opts.RemoveFileIDs {
		rmFIDs[id] = true
	}
	removedManifestFiles := FilterManifestFiles(manifest, rmPIDs, rmFIDs)

	// 7. Determine override mods to remove from the input zip.
	modsPrefix := overridesDir + "/mods/"
	removedOverrideSet := make(map[string]bool)
	var removedOverrideList []string
	if len(opts.RemoveOverrideMods) > 0 {
		for p := range existingPaths {
			if !strings.HasPrefix(p, modsPrefix) {
				continue
			}
			filename := strings.TrimPrefix(p, modsPrefix)
			if strings.Contains(filename, "/") {
				continue
			}
			if matchesAnyPattern(filename, opts.RemoveOverrideMods) {
				removedOverrideSet[p] = true
				removedOverrideList = append(removedOverrideList, p)
			}
		}
		sort.Strings(removedOverrideList)
	}

	// 8. Finalize manifest.json bytes.
	manifestChanged := !ManifestEqual(origManifest, manifest)
	finalManifestBytes, err := MarshalManifestJSON(manifest)
	if err != nil {
		return nil, fmt.Errorf("marshal manifest.json: %w", err)
	}
	staged["manifest.json"] = stagedFile{
		data:    finalManifestBytes,
		modTime: time.Now(),
	}

	// Compute report.
	report := &Report{
		OverridesDir:         overridesDir,
		RemovedOverrideFiles: removedOverrideList,
		RemovedManifestFiles: removedManifestFiles,
		ManifestChanged:      manifestChanged,
		FinalManifest:        manifest,
	}
	for p := range staged {
		if p == "manifest.json" {
			continue
		}
		if existingPaths[p] && !removedOverrideSet[p] {
			report.OverwrittenFiles = append(report.OverwrittenFiles, p)
		} else {
			report.AddedFiles = append(report.AddedFiles, p)
		}
	}
	sort.Strings(report.AddedFiles)
	sort.Strings(report.OverwrittenFiles)

	if opts.DryRun {
		return report, nil
	}

	if err := writePatchedZip(inReader, staged, removedOverrideSet, opts.OutputZip); err != nil {
		return nil, err
	}
	return report, nil
}

func writePatchedZip(inReader *zip.ReadCloser, staged map[string]stagedFile, removed map[string]bool, outputZip string) error {
	outDir := filepath.Dir(outputZip)
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return fmt.Errorf("create output directory %s: %w", outDir, err)
	}

	tmpFile, err := os.CreateTemp(outDir, ".cfpatch-*.zip.tmp")
	if err != nil {
		return fmt.Errorf("create temp zip: %w", err)
	}
	tmpPath := tmpFile.Name()
	success := false
	defer func() {
		if !success {
			_ = tmpFile.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	zw := zip.NewWriter(tmpFile)

	// Copy unmodified files from input zip.
	written := make(map[string]bool, len(inReader.File)+len(staged))
	for _, f := range inReader.File {
		if f.FileInfo().IsDir() {
			continue
		}
		clean := normalizeZipPath(f.Name)
		if clean == "" {
			continue
		}
		if removed[clean] {
			continue
		}
		if _, isStaged := staged[clean]; isStaged {
			continue
		}
		if written[clean] {
			continue
		}
		written[clean] = true

		hdr := f.FileHeader
		hdr.Name = clean
		if hdr.Method == 0 {
			hdr.Method = zip.Deflate
		}
		w, err := zw.CreateHeader(&hdr)
		if err != nil {
			return fmt.Errorf("create zip entry %s: %w", clean, err)
		}
		rc, err := f.Open()
		if err != nil {
			return fmt.Errorf("open input entry %s: %w", clean, err)
		}
		_, copyErr := io.Copy(w, rc)
		rc.Close()
		if copyErr != nil {
			return fmt.Errorf("copy input entry %s: %w", clean, copyErr)
		}
	}

	// Write staged files in deterministic sorted order.
	stagedPaths := make([]string, 0, len(staged))
	for p := range staged {
		stagedPaths = append(stagedPaths, p)
	}
	sort.Strings(stagedPaths)

	for _, p := range stagedPaths {
		sf := staged[p]
		hdr := &zip.FileHeader{
			Name:     p,
			Method:   zip.Deflate,
			Modified: sf.modTime,
		}
		if hdr.Modified.IsZero() {
			hdr.Modified = time.Now()
		}
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			return fmt.Errorf("create staged entry %s: %w", p, err)
		}

		switch {
		case sf.data != nil:
			if _, err := io.Copy(w, bytes.NewReader(sf.data)); err != nil {
				return fmt.Errorf("write staged bytes %s: %w", p, err)
			}
		case sf.zipSrc != nil:
			rc, err := sf.zipSrc.Open()
			if err != nil {
				return fmt.Errorf("open patch zip entry %s: %w", p, err)
			}
			_, copyErr := io.Copy(w, rc)
			rc.Close()
			if copyErr != nil {
				return fmt.Errorf("copy patch zip entry %s: %w", p, copyErr)
			}
		case sf.diskPath != nilString():
			f, err := os.Open(sf.diskPath)
			if err != nil {
				return fmt.Errorf("open staged file %s: %w", sf.diskPath, err)
			}
			_, copyErr := io.Copy(w, f)
			f.Close()
			if copyErr != nil {
				return fmt.Errorf("copy staged file %s: %w", sf.diskPath, copyErr)
			}
		}
	}

	if err := zw.Close(); err != nil {
		return fmt.Errorf("finalize zip: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("close temp zip: %w", err)
	}
	if err := os.Rename(tmpPath, outputZip); err != nil {
		return fmt.Errorf("move output zip to %s: %w", outputZip, err)
	}
	success = true
	return nil
}

func nilString() string { return "" }

func normalizeZipPath(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	p = strings.TrimLeft(p, "/")
	if p == "" {
		return ""
	}
	c := path.Clean(p)
	if c == "." || c == ".." || strings.HasPrefix(c, "../") {
		return ""
	}
	return c
}

func matchesAnyPattern(filename string, patterns []string) bool {
	lowerName := strings.ToLower(filename)
	for _, pat := range patterns {
		if pat == "" {
			continue
		}
		if matched, err := path.Match(strings.ToLower(pat), lowerName); err == nil && matched {
			return true
		}
		if !strings.ContainsAny(pat, "*?[") && strings.Contains(lowerName, strings.ToLower(pat)) {
			return true
		}
	}
	return false
}

// ManifestFileEntry represents a CurseForge file entry in manifest.json.
type ManifestFileEntry struct {
	ProjectID int64
	FileID    int64
	Required  bool
}

// InspectResult holds summary metadata for a CurseForge modpack zip.
type InspectResult struct {
	Name                string
	Version             string
	Author              string
	MCVersion           string
	ModLoaders          []string
	JavaVersion         any
	RecommendedRAM      any
	Patches             []string
	OverridesDir        string
	ManifestFiles       int
	ManifestFileEntries []ManifestFileEntry
	OverrideMods        []string
	OverridePatches     []string
	OverrideLibs        []string
	TotalEntries        int
}

// Inspect reads a CurseForge modpack zip and summarizes its manifest and overrides.
func Inspect(zipPath string) (*InspectResult, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, fmt.Errorf("open zip %s: %w", zipPath, err)
	}
	defer zr.Close()

	var manifestBytes []byte
	for _, f := range zr.File {
		if normalizeZipPath(f.Name) == "manifest.json" {
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			manifestBytes, err = io.ReadAll(rc)
			rc.Close()
			if err != nil {
				return nil, err
			}
			break
		}
	}
	if manifestBytes == nil {
		return nil, fmt.Errorf("manifest.json not found in %s", zipPath)
	}

	m, err := ParseManifestJSON(manifestBytes)
	if err != nil {
		return nil, err
	}

	res := &InspectResult{
		OverridesDir: strings.Trim(normalizeZipPath(GetOverridesDir(m)), "/"),
	}
	if s, ok := m["name"].(string); ok {
		res.Name = s
	}
	if s, ok := m["version"].(string); ok {
		res.Version = s
	}
	if s, ok := m["author"].(string); ok {
		res.Author = s
	}
	if files, ok := m["files"].([]any); ok {
		res.ManifestFiles = len(files)
		for _, entry := range files {
			fm, ok := entry.(map[string]any)
			if !ok {
				continue
			}
			pid, _ := toInt64(fm["projectID"])
			fid, _ := toInt64(fm["fileID"])
			req, _ := fm["required"].(bool)
			res.ManifestFileEntries = append(res.ManifestFileEntries, ManifestFileEntry{
				ProjectID: pid,
				FileID:    fid,
				Required:  req,
			})
		}
	}
	if mc, ok := m["minecraft"].(map[string]any); ok {
		if s, ok := mc["version"].(string); ok {
			res.MCVersion = s
		}
		res.JavaVersion = mc["javaVersion"]
		res.RecommendedRAM = mc["recommendedRam"]
		if loaders, ok := mc["modLoaders"].([]any); ok {
			for _, l := range loaders {
				if lm, ok := l.(map[string]any); ok {
					if id, ok := lm["id"].(string); ok {
						res.ModLoaders = append(res.ModLoaders, id)
					}
				}
			}
		}
		if patches, ok := mc["patches"].([]any); ok {
			for _, p := range patches {
				if ps, ok := p.(string); ok {
					res.Patches = append(res.Patches, ps)
				}
			}
		}
	}

	modsPrefix := res.OverridesDir + "/mods/"
	patchesPrefix := res.OverridesDir + "/patches/"
	libsPrefix := res.OverridesDir + "/libraries/"
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		res.TotalEntries++
		c := normalizeZipPath(f.Name)
		switch {
		case strings.HasPrefix(c, modsPrefix):
			res.OverrideMods = append(res.OverrideMods, strings.TrimPrefix(c, modsPrefix))
		case strings.HasPrefix(c, patchesPrefix):
			res.OverridePatches = append(res.OverridePatches, strings.TrimPrefix(c, patchesPrefix))
		case strings.HasPrefix(c, libsPrefix):
			res.OverrideLibs = append(res.OverrideLibs, strings.TrimPrefix(c, libsPrefix))
		}
	}
	sort.Strings(res.OverrideMods)
	sort.Strings(res.OverridePatches)
	sort.Strings(res.OverrideLibs)

	return res, nil
}
