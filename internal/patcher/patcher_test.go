package patcher

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

func createTestZip(t *testing.T, path string, files map[string]string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestApplyPatchZipAndMods(t *testing.T) {
	dir := t.TempDir()
	inputZip := filepath.Join(dir, "input.zip")
	patchZip := filepath.Join(dir, "lwjgl3ify-curse.zip")
	outputZip := filepath.Join(dir, "output.zip")
	extraMod := filepath.Join(dir, "bogosorter-1.4.2-GTNH.jar")

	if err := os.WriteFile(extraMod, []byte("fake-jar"), 0o644); err != nil {
		t.Fatal(err)
	}

	createTestZip(t, inputZip, map[string]string{
		"manifest.json": `{
  "minecraft": {
    "version": "1.7.10",
    "modLoaders": [{"id": "forge-10.13.4.1614", "primary": true}]
  },
  "manifestType": "minecraftModpack",
  "manifestVersion": 1,
  "name": "TestPack",
  "version": "1.0.0",
  "overrides": "overrides",
  "files": [
    {"projectID": 111, "fileID": 1001, "required": true},
    {"projectID": 222, "fileID": 2002, "required": true}
  ]
}`,
		"overrides/mods/old-mod-1.0.jar": "old",
		"overrides/mods/keep-mod.jar":    "keep",
	})

	createTestZip(t, patchZip, map[string]string{
		"manifest-additions.json": `{
  "minecraft": {
    "javaVersion": 25,
    "patches": [
      "patches/org.lwjgl3.json",
      "patches/net.minecraft.json"
    ]
  }
}`,
		"overrides/patches/org.lwjgl3.json":          `{"+libraries":[]}`,
		"overrides/patches/net.minecraft.json":       `{"-libraries":[]}`,
		"overrides/libraries/lwjgl3ify-forgePatches.jar": "lib",
	})

	report, err := Apply(Options{
		InputZip:  inputZip,
		OutputZip: outputZip,
		PatchZips: []string{patchZip},
		ExtraOverrides: []ExtraOverride{
			{SourcePath: extraMod, RelPath: "mods/bogosorter-1.4.2-GTNH.jar"},
		},
		ManifestPatches: []map[string]any{
			{"minecraft": map[string]any{"recommendedRam": 8192}},
		},
		RemoveOverrideMods: []string{"old-mod-*.jar"},
		RemoveProjectIDs:   []int64{111},
	})
	if err != nil {
		t.Fatalf("Apply failed: %v", err)
	}

	if !report.ManifestChanged {
		t.Fatalf("expected ManifestChanged=true")
	}
	if report.RemovedManifestFiles != 1 {
		t.Fatalf("expected 1 removed manifest file, got %d", report.RemovedManifestFiles)
	}
	if len(report.RemovedOverrideFiles) != 1 || report.RemovedOverrideFiles[0] != "overrides/mods/old-mod-1.0.jar" {
		t.Fatalf("unexpected RemovedOverrideFiles: %v", report.RemovedOverrideFiles)
	}

	// Inspect the resulting zip.
	info, err := Inspect(outputZip)
	if err != nil {
		t.Fatalf("Inspect output failed: %v", err)
	}
	if info.ManifestFiles != 1 {
		t.Fatalf("expected 1 manifest file remaining, got %d", info.ManifestFiles)
	}
	if len(info.Patches) != 2 {
		t.Fatalf("expected 2 patches in manifest, got %v", info.Patches)
	}
	if len(info.OverridePatches) != 2 {
		t.Fatalf("expected 2 override patches, got %v", info.OverridePatches)
	}
	if len(info.OverrideLibs) != 1 {
		t.Fatalf("expected 1 override library, got %v", info.OverrideLibs)
	}
	if len(info.OverrideMods) != 2 {
		t.Fatalf("expected 2 override mods (keep + bogosorter), got %v", info.OverrideMods)
	}
}
