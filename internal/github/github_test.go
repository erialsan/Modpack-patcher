package github

import "testing"

func TestParseSpec(t *testing.T) {
	tests := []struct {
		raw      string
		tagOvr   string
		assetOvr string
		owner    string
		repo     string
		tag      string
		direct   string
	}{
		{
			raw:   "https://github.com/GTNewHorizons/BogoSorter",
			owner: "GTNewHorizons", repo: "BogoSorter", tag: "",
		},
		{
			raw:   "https://github.com/GTNewHorizons/BogoSorter.git",
			owner: "GTNewHorizons", repo: "BogoSorter", tag: "",
		},
		{
			raw:   "https://github.com/GTNewHorizons/EnderIO/releases/tag/2.11.3",
			owner: "GTNewHorizons", repo: "EnderIO", tag: "2.11.3",
		},
		{
			raw:    "https://github.com/GTNewHorizons/Backhand/releases/download/1.9.0/backhand-1.9.0.jar",
			owner:  "GTNewHorizons", repo: "Backhand", tag: "1.9.0",
			direct: "https://github.com/GTNewHorizons/Backhand/releases/download/1.9.0/backhand-1.9.0.jar",
		},
		{
			raw:   "GTNewHorizons/lwjgl3ify@3.1.1",
			owner: "GTNewHorizons", repo: "lwjgl3ify", tag: "3.1.1",
		},
		{
			raw:   "git@github.com:GTNewHorizons/CoreTweaks.git",
			owner: "GTNewHorizons", repo: "CoreTweaks", tag: "",
		},
	}

	for _, tc := range tests {
		spec, err := ParseSpec(tc.raw, tc.tagOvr, tc.assetOvr)
		if err != nil {
			t.Fatalf("ParseSpec(%q) failed: %v", tc.raw, err)
		}
		if spec.Owner != tc.owner || spec.Repo != tc.repo || spec.Tag != tc.tag || spec.DirectURL != tc.direct {
			t.Errorf("ParseSpec(%q) = %+v, want owner=%q repo=%q tag=%q direct=%q",
				tc.raw, spec, tc.owner, tc.repo, tc.tag, tc.direct)
		}
	}
}

func TestSelectAssetModJar(t *testing.T) {
	assets := []Asset{
		{Name: "bogosorter-1.4.2-GTNH-api.jar"},
		{Name: "bogosorter-1.4.2-GTNH-dev.jar"},
		{Name: "bogosorter-1.4.2-GTNH-sources.jar"},
		{Name: "bogosorter-1.4.2-GTNH.jar"},
		{Name: "version.json"},
	}

	got, err := SelectAsset(assets, "", true)
	if err != nil {
		t.Fatalf("SelectAsset failed: %v", err)
	}
	if got.Name != "bogosorter-1.4.2-GTNH.jar" {
		t.Fatalf("got %q, want bogosorter-1.4.2-GTNH.jar", got.Name)
	}

	gotZip, err := SelectAsset([]Asset{
		{Name: "lwjgl3ify-3.1.1.jar"},
		{Name: "lwjgl3ify-3.1.1-curse.zip"},
		{Name: "lwjgl3ify-3.1.1-multimc.zip"},
	}, "lwjgl3ify-*-curse.zip", false)
	if err != nil {
		t.Fatalf("SelectAsset glob failed: %v", err)
	}
	if gotZip.Name != "lwjgl3ify-3.1.1-curse.zip" {
		t.Fatalf("got %q, want lwjgl3ify-3.1.1-curse.zip", gotZip.Name)
	}
}
