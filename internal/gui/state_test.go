package gui

import (
	"path/filepath"
	"reflect"
	"testing"

	"cfpatch/internal/config"
)

func TestStateRecipeRoundTripPreservesExtraFields(t *testing.T) {
	orig := &config.Recipe{
		Lwjgl3ify: &config.Lwjgl3ifyConfig{
			Enabled: true,
			Repo:    "GTNewHorizons/lwjgl3ify",
			Tag:     "3.1.1",
			Asset:   "lwjgl3ify-*-curse.zip",
		},
		Manifest: map[string]any{
			"name":    "Skyblock",
			"version": "1.2.3",
			"author":  "Tester",
			"custom":  "keep-me",
			"minecraft": map[string]any{
				"javaVersion":    25,
				"recommendedRam": 8192,
				"patches":        []any{"patches/custom.json"},
			},
		},
		GitMods: []config.GitModSpec{
			{URL: "https://github.com/GTNewHorizons/EnderIO"},
			{URL: "https://github.com/GTNewHorizons/EnderCore", Tag: "0.6.1", Asset: "endercore-*.jar"},
		},
		GitHubReleases: []config.GitHubReleaseSpec{
			{Repo: "owner/repo", Tag: "1.0.0", Type: "override", Target: "config/foo.cfg"},
		},
		PatchZips: []string{"./patch.zip"},
		Overlays:  []string{"./overlay"},
		Mods: config.ModsConfig{
			Add:              []string{"./local-mods"},
			RemoveOverrides:  []string{"old-*.jar"},
			RemoveProjectIDs: []int64{111, 222},
			RemoveFileIDs:    []int64{333},
		},
	}

	tmp := filepath.Join(t.TempDir(), "cfpatch.json")
	if err := config.SaveRecipe(tmp, orig); err != nil {
		t.Fatalf("SaveRecipe failed: %v", err)
	}
	loaded, err := config.LoadRecipe(tmp)
	if err != nil {
		t.Fatalf("LoadRecipe failed: %v", err)
	}

	st := stateFromRecipe(loaded, tmp)
	if !st.Lwjgl3ifyEnabled || st.Lwjgl3ifyTag != "3.1.1" {
		t.Fatalf("unexpected lwjgl3ify state: enabled=%v tag=%q", st.Lwjgl3ifyEnabled, st.Lwjgl3ifyTag)
	}
	if st.JavaVersion != "25" || st.RAMMB != "8192" {
		t.Fatalf("unexpected java/ram: java=%q ram=%q", st.JavaVersion, st.RAMMB)
	}
	if st.PackName != "Skyblock" || st.PackVersion != "1.2.3" || st.PackAuthor != "Tester" {
		t.Fatalf("unexpected pack metadata: %q %q %q", st.PackName, st.PackVersion, st.PackAuthor)
	}

	rebuilt, err := st.toRecipe()
	if err != nil {
		t.Fatalf("toRecipe failed: %v", err)
	}
	if rebuilt.Manifest["custom"] != "keep-me" {
		t.Fatalf("lost custom manifest key: %+v", rebuilt.Manifest)
	}
	mc, ok := rebuilt.Manifest["minecraft"].(map[string]any)
	if !ok {
		t.Fatalf("missing minecraft map in rebuilt manifest")
	}
	if mc["javaVersion"] != 25 || mc["recommendedRam"] != 8192 {
		t.Fatalf("unexpected minecraft values: %+v", mc)
	}
	if !reflect.DeepEqual(mc["patches"], []any{"patches/custom.json"}) {
		t.Fatalf("lost minecraft.patches: %+v", mc["patches"])
	}
	if len(rebuilt.GitHubReleases) != 1 || rebuilt.GitHubReleases[0].Target != "config/foo.cfg" {
		t.Fatalf("lost githubReleases: %+v", rebuilt.GitHubReleases)
	}
	if !reflect.DeepEqual(rebuilt.Mods.RemoveProjectIDs, []int64{111, 222}) {
		t.Fatalf("unexpected RemoveProjectIDs: %+v", rebuilt.Mods.RemoveProjectIDs)
	}
}

func TestParseIDList(t *testing.T) {
	got, err := parseIDList("123, 456  789\n1011")
	if err != nil {
		t.Fatalf("parseIDList failed: %v", err)
	}
	want := []int64{123, 456, 789, 1011}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}

	if _, err := parseIDList("abc"); err == nil {
		t.Fatalf("expected error for non-integer input")
	}
	if _, err := parseIDList("0"); err == nil {
		t.Fatalf("expected error for non-positive ID")
	}
}
