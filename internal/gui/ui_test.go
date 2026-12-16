package gui

import (
	"testing"

	"fyne.io/fyne/v2/test"

	"cfpatch/internal/patcher"
)

func TestUIBuildAndInteractions(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()

	a.Settings().SetTheme(newJPTheme())
	w := a.NewWindow("test")

	ui := &cfpatchUI{
		fyneApp:        a,
		win:            w,
		state:          newEmptyState(),
		gitModSel:      -1,
		ghRelSel:       -1,
		pidSel:         -1,
		fidSel:         -1,
		inspectOverSel: -1,
		inspectMSel:    -1,
	}

	ui.build()
	ui.syncAllFromState()

	// Create starter recipe and verify state & widget sync.
	ui.onNewRecipe()
	if !ui.lwjglCheck.Checked {
		t.Fatalf("expected lwjglCheck to be checked after onNewRecipe")
	}
	if ui.ramEntry.Text != "8192" {
		t.Fatalf("expected ramEntry=8192, got %q", ui.ramEntry.Text)
	}
	if len(ui.state.GitMods) != 1 {
		t.Fatalf("expected 1 starter gitMod, got %d", len(ui.state.GitMods))
	}

	// Render a synthetic InspectResult and test filtering + exclusion helpers.
	ui.inspectResult = &patcher.InspectResult{
		Name:           "TestPack",
		Version:        "0.1.0",
		MCVersion:      "1.7.10",
		ModLoaders:     []string{"forge-10.13.4.1614"},
		OverridesDir:   "overrides",
		ManifestFiles:  2,
		TotalEntries:   10,
		OverrideMods:   []string{"alpha-1.0.jar", "beta-2.0.jar"},
		Patches:        []string{"patches/org.lwjgl3.json"},
		OverrideLibs:   []string{"lwjgl3ify-forgePatches.jar"},
		ManifestFileEntries: []patcher.ManifestFileEntry{
			{ProjectID: 1001, FileID: 2001, Required: true},
			{ProjectID: 1002, FileID: 2002, Required: false},
		},
	}
	ui.renderInspectResult(ui.inspectResult)

	if len(ui.inspectOverFiltered) != 2 {
		t.Fatalf("expected 2 override mods, got %d", len(ui.inspectOverFiltered))
	}
	ui.inspectOverFilter.SetText("beta")
	if len(ui.inspectOverFiltered) != 1 || ui.inspectOverFiltered[0] != "beta-2.0.jar" {
		t.Fatalf("unexpected filtered override mods: %v", ui.inspectOverFiltered)
	}

	ui.inspectMFinderFilter.SetText("1002")
	if len(ui.inspectMFiltered) != 1 || ui.inspectMFiltered[0].ProjectID != 1002 {
		t.Fatalf("unexpected filtered manifest entries: %+v", ui.inspectMFiltered)
	}

	if !ui.addRemoveProjectID(1002) {
		t.Fatalf("expected addRemoveProjectID to return true")
	}
	if ui.addRemoveProjectID(1002) {
		t.Fatalf("expected duplicate addRemoveProjectID to return false")
	}
}
