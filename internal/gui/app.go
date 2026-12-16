package gui

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"cfpatch/internal/config"
	"cfpatch/internal/patcher"
	"cfpatch/internal/runner"
)

type cfpatchUI struct {
	fyneApp fyne.App
	win     fyne.Window

	state          *patchState
	lastAutoOutput string
	running        bool

	// Top bar
	recipeStatusLabel *widget.Label
	saveRecipeBtn     *widget.Button

	// Main tabs
	mainTabs       *container.AppTabs
	modsTabItem    *container.TabItem
	excludeTabItem *container.TabItem

	// Apply tab widgets
	inputZipEntry   *widget.Entry
	outputZipEntry  *widget.Entry
	lwjglCheck      *widget.Check
	lwjglTagEntry   *widget.Entry
	javaEntry       *widget.Entry
	ramEntry        *widget.Entry
	packNameEntry   *widget.Entry
	packVerEntry    *widget.Entry
	packAuthorEntry *widget.Entry
	noCacheCheck    *widget.Check
	cacheDirEntry   *widget.Entry
	dryRunBtn       *widget.Button
	applyBtn        *widget.Button
	progressBar     *widget.ProgressBarInfinite
	statusLabel     *widget.Label
	logEntry        *widget.Entry

	// Mods & Overlays tab widgets
	modsSubTabs      *container.AppTabs
	gitModsTab       *container.TabItem
	addModsTab       *container.TabItem
	overlaysTab      *container.TabItem
	patchZipsTab     *container.TabItem
	ghReleasesTab    *container.TabItem
	gitModList       *widget.List
	gitModSel        int
	gitModRemoveBtn  *widget.Button
	gitModCountLbl   *widget.Label
	addModsEd        *stringListEditor
	overlaysEd       *stringListEditor
	patchZipsEd      *stringListEditor
	ghRelList        *widget.List
	ghRelSel         int
	ghRelRemoveBtn   *widget.Button
	ghRelCountLbl    *widget.Label

	// Exclusions tab widgets
	removeOverEd   *stringListEditor
	pidList        *widget.List
	pidSel         int
	pidRemoveBtn   *widget.Button
	pidCountLbl    *widget.Label
	fidList        *widget.List
	fidSel         int
	fidRemoveBtn   *widget.Button
	fidCountLbl    *widget.Label

	// Inspect tab widgets
	inspectZipEntry       *widget.Entry
	inspectBtn            *widget.Button
	inspectSummaryLabel   *widget.Label
	inspectResult         *patcher.InspectResult
	inspectSubTabs        *container.AppTabs
	inspectOverTab        *container.TabItem
	inspectManifestTab    *container.TabItem
	inspectPatchesTab     *container.TabItem
	inspectOverFilter     *widget.Entry
	inspectOverFiltered   []string
	inspectOverList       *widget.List
	inspectOverSel        int
	inspectOverExcludeBtn *widget.Button
	inspectMFinderFilter  *widget.Entry
	inspectMFiltered      []patcher.ManifestFileEntry
	inspectMList          *widget.List
	inspectMSel           int
	inspectExcludePIDBtn  *widget.Button
	inspectExcludeFIDBtn  *widget.Button
	inspectPatchesEntry   *widget.Entry
}

// Run starts the Fyne desktop GUI for cfpatch.
func Run() error {
	a := app.NewWithID("io.github.erialsan.cfpatch")
	a.Settings().SetTheme(newJPTheme())

	w := a.NewWindow("cfpatch — CurseForge Modpack パッチャー")
	w.Resize(fyne.NewSize(1020, 740))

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

	w.ShowAndRun()
	return nil
}

func (u *cfpatchUI) build() {
	topBar := u.buildTopBar()

	applyTab := container.NewTabItemWithIcon("パッチ適用", theme.MediaPlayIcon(), u.buildApplyTab())
	u.modsTabItem = container.NewTabItemWithIcon("Mod・オーバーレイ", theme.FolderOpenIcon(), u.buildModsTab())
	u.excludeTabItem = container.NewTabItemWithIcon("除外設定", theme.ContentRemoveIcon(), u.buildExclusionsTab())
	inspectTab := container.NewTabItemWithIcon("インスペクト", theme.SearchIcon(), u.buildInspectTab())

	u.mainTabs = container.NewAppTabs(applyTab, u.modsTabItem, u.excludeTabItem, inspectTab)
	u.mainTabs.SetTabLocation(container.TabLocationTop)

	root := container.NewBorder(
		container.NewVBox(topBar, widget.NewSeparator()),
		nil,
		nil,
		nil,
		u.mainTabs,
	)
	u.win.SetContent(root)
}

func (u *cfpatchUI) buildTopBar() fyne.CanvasObject {
	newBtn := widget.NewButtonWithIcon("新規レシピ", theme.DocumentCreateIcon(), u.onNewRecipe)
	openBtn := widget.NewButtonWithIcon("レシピを開く", theme.FolderOpenIcon(), u.onOpenRecipe)
	u.saveRecipeBtn = widget.NewButtonWithIcon("保存", theme.DocumentSaveIcon(), u.onSaveRecipe)
	saveAsBtn := widget.NewButtonWithIcon("別名保存", theme.DocumentSaveIcon(), u.onSaveRecipeAs)
	previewBtn := widget.NewButtonWithIcon("JSON確認", theme.InfoIcon(), u.onPreviewRecipeJSON)

	u.recipeStatusLabel = widget.NewLabel("レシピ: 未読み込み")
	u.recipeStatusLabel.Truncation = fyne.TextTruncateEllipsis

	left := container.NewHBox(newBtn, openBtn, u.saveRecipeBtn, saveAsBtn, previewBtn)
	return container.NewPadded(container.NewBorder(nil, nil, left, nil, container.NewHBox(layout.NewSpacer(), u.recipeStatusLabel)))
}

func (u *cfpatchUI) buildApplyTab() fyne.CanvasObject {
	// 1. File paths card
	u.inputZipEntry = widget.NewEntry()
	u.inputZipEntry.SetPlaceHolder("パッチを当てる CurseForge Modpack (.zip) を選択")
	u.inputZipEntry.OnChanged = func(val string) {
		trimmed := strings.TrimSpace(val)
		if trimmed == "" {
			return
		}
		curOut := strings.TrimSpace(u.outputZipEntry.Text)
		if curOut == "" || curOut == u.lastAutoOutput {
			auto := runner.DefaultOutputPath(trimmed)
			u.lastAutoOutput = auto
			u.outputZipEntry.SetText(auto)
		}
	}

	pickInputBtn := widget.NewButtonWithIcon("参照...", theme.FileIcon(), func() {
		showOpenFileDialog(u.win, u.inputZipEntry.Text, []string{".zip"}, func(p string) {
			u.inputZipEntry.SetText(p)
			if strings.TrimSpace(u.inspectZipEntry.Text) == "" {
				u.inspectZipEntry.SetText(p)
			}
		})
	})

	u.outputZipEntry = widget.NewEntry()
	u.outputZipEntry.SetPlaceHolder("出力先パス（空欄時は <入力>-patched.zip）")
	pickOutDirBtn := widget.NewButtonWithIcon("フォルダ選択...", theme.FolderOpenIcon(), func() {
		hint := u.outputZipEntry.Text
		if strings.TrimSpace(hint) == "" {
			hint = u.inputZipEntry.Text
		}
		showOpenFolderDialog(u.win, hint, func(dir string) {
			base := filepath.Base(strings.TrimSpace(u.outputZipEntry.Text))
			if base == "" || base == "." || base == "/" {
				if in := strings.TrimSpace(u.inputZipEntry.Text); in != "" {
					base = filepath.Base(runner.DefaultOutputPath(in))
				} else {
					base = "modpack-patched.zip"
				}
			}
			u.outputZipEntry.SetText(filepath.Join(dir, base))
		})
	})

	filesForm := widget.NewForm(
		widget.NewFormItem("入力 Modpack ZIP", container.NewBorder(nil, nil, nil, pickInputBtn, u.inputZipEntry)),
		widget.NewFormItem("出力 Modpack ZIP", container.NewBorder(nil, nil, nil, pickOutDirBtn, u.outputZipEntry)),
	)
	filesCard := widget.NewCard("Modpack ファイル", "", filesForm)

	// 2. lwjgl3ify + manifest metadata card
	u.lwjglCheck = widget.NewCheck("lwjgl3ify を自動取得して適用 (GTNewHorizons/lwjgl3ify)", func(checked bool) {
		u.state.Lwjgl3ifyEnabled = checked
		if checked {
			u.lwjglTagEntry.Enable()
		} else {
			u.lwjglTagEntry.Disable()
		}
	})
	u.lwjglTagEntry = widget.NewEntry()
	u.lwjglTagEntry.SetPlaceHolder("latest（空欄で最新 / 例: 3.1.1）")
	u.lwjglTagEntry.Disable()
	u.lwjglTagEntry.OnChanged = func(v string) {
		u.state.Lwjgl3ifyTag = v
	}

	u.javaEntry = widget.NewEntry()
	u.javaEntry.SetPlaceHolder("例: 25（空欄で変更なし）")
	u.javaEntry.OnChanged = func(v string) { u.state.JavaVersion = v }

	u.ramEntry = widget.NewEntry()
	u.ramEntry.SetPlaceHolder("例: 8192（空欄で変更なし）")
	u.ramEntry.OnChanged = func(v string) { u.state.RAMMB = v }

	u.packNameEntry = widget.NewEntry()
	u.packNameEntry.SetPlaceHolder("空欄で元の名前を維持")
	u.packNameEntry.OnChanged = func(v string) { u.state.PackName = v }

	u.packVerEntry = widget.NewEntry()
	u.packVerEntry.SetPlaceHolder("空欄で元のバージョンを維持")
	u.packVerEntry.OnChanged = func(v string) { u.state.PackVersion = v }

	u.packAuthorEntry = widget.NewEntry()
	u.packAuthorEntry.SetPlaceHolder("空欄で元の作者を維持")
	u.packAuthorEntry.OnChanged = func(v string) { u.state.PackAuthor = v }

	leftMeta := widget.NewForm(
		widget.NewFormItem("Java バージョン", u.javaEntry),
		widget.NewFormItem("推奨 RAM (MB)", u.ramEntry),
	)
	rightMeta := widget.NewForm(
		widget.NewFormItem("Modpack 名", u.packNameEntry),
		widget.NewFormItem("バージョン", u.packVerEntry),
		widget.NewFormItem("作者", u.packAuthorEntry),
	)

	lwjglRow := container.NewBorder(nil, nil, u.lwjglCheck, nil,
		container.NewBorder(nil, nil, widget.NewLabel("タグ:"), nil, u.lwjglTagEntry),
	)

	u.noCacheCheck = widget.NewCheck("GitHub キャッシュを無視して再取得 (--no-cache)", nil)
	u.cacheDirEntry = widget.NewEntry()
	u.cacheDirEntry.SetPlaceHolder("キャッシュ先（空欄でデフォルト ~/.cache/cfpatch）")
	pickCacheBtn := widget.NewButtonWithIcon("選択...", theme.FolderOpenIcon(), func() {
		showOpenFolderDialog(u.win, u.cacheDirEntry.Text, func(dir string) {
			u.cacheDirEntry.SetText(dir)
		})
	})
	cacheRow := container.NewBorder(nil, nil, u.noCacheCheck, pickCacheBtn, u.cacheDirEntry)

	optionsCard := widget.NewCard("パッチ・メタデータ設定", "", container.NewVBox(
		lwjglRow,
		widget.NewSeparator(),
		container.NewGridWithColumns(2, leftMeta, rightMeta),
		widget.NewSeparator(),
		cacheRow,
	))

	// 3. Action bar
	u.dryRunBtn = widget.NewButtonWithIcon("Dry-run（変更プレビュー）", theme.SearchIcon(), func() {
		u.runApply(true)
	})
	u.applyBtn = widget.NewButtonWithIcon("パッチを適用", theme.ConfirmIcon(), func() {
		u.runApply(false)
	})
	u.applyBtn.Importance = widget.HighImportance

	u.progressBar = widget.NewProgressBarInfinite()
	u.progressBar.Hide()
	u.statusLabel = widget.NewLabel("準備完了")

	actionBar := container.NewBorder(
		nil, nil,
		container.NewHBox(u.applyBtn, u.dryRunBtn),
		u.statusLabel,
		u.progressBar,
	)

	topContent := container.NewVBox(filesCard, optionsCard, actionBar)
	topScroll := container.NewVScroll(container.NewPadded(topContent))

	// 4. Execution log
	u.logEntry = widget.NewMultiLineEntry()
	u.logEntry.TextStyle = fyne.TextStyle{Monospace: true}
	u.logEntry.Wrapping = fyne.TextWrapWord
	u.logEntry.SetPlaceHolder("実行ログがここに表示されます...")

	clearLogBtn := widget.NewButtonWithIcon("ログをクリア", theme.ContentClearIcon(), func() {
		u.logEntry.SetText("")
	})
	logHeader := container.NewBorder(nil, nil, widget.NewLabelWithStyle("実行ログ", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}), clearLogBtn)
	logArea := container.NewPadded(container.NewBorder(logHeader, nil, nil, nil, u.logEntry))

	split := container.NewVSplit(topScroll, logArea)
	split.Offset = 0.62
	return split
}

func (u *cfpatchUI) buildModsTab() fyne.CanvasObject {
	// Sub-tab 1: GitHub Mods (gitMods)
	gmURLEntry := widget.NewEntry()
	gmURLEntry.SetPlaceHolder("GitHub URL または owner/repo[@tag]（例: https://github.com/GTNewHorizons/EnderIO）")
	gmTagEntry := widget.NewEntry()
	gmTagEntry.SetPlaceHolder("タグ（任意・空欄で最新）")
	gmAssetEntry := widget.NewEntry()
	gmAssetEntry.SetPlaceHolder("アセット Glob（任意・例: endercore-*.jar）")

	addGitMod := func() {
		rawURL := strings.TrimSpace(gmURLEntry.Text)
		if rawURL == "" {
			dialog.ShowInformation("入力不足", "GitHub URL または owner/repo を入力してください。", u.win)
			return
		}
		spec := config.GitModSpec{
			URL:   rawURL,
			Tag:   strings.TrimSpace(gmTagEntry.Text),
			Asset: strings.TrimSpace(gmAssetEntry.Text),
		}
		u.state.GitMods = append(u.state.GitMods, spec)
		gmURLEntry.SetText("")
		gmTagEntry.SetText("")
		gmAssetEntry.SetText("")
		u.refreshGitModsList()
	}
	gmURLEntry.OnSubmitted = func(_ string) { addGitMod() }
	addGitModBtn := widget.NewButtonWithIcon("追加", theme.ContentAddIcon(), addGitMod)
	addGitModBtn.Importance = widget.HighImportance

	u.gitModCountLbl = widget.NewLabel("登録なし")
	u.gitModRemoveBtn = widget.NewButtonWithIcon("選択項目を削除", theme.DeleteIcon(), func() {
		if u.gitModSel < 0 || u.gitModSel >= len(u.state.GitMods) {
			return
		}
		u.state.GitMods = append(u.state.GitMods[:u.gitModSel], u.state.GitMods[u.gitModSel+1:]...)
		u.gitModSel = -1
		u.gitModList.UnselectAll()
		u.refreshGitModsList()
	})
	u.gitModRemoveBtn.Disable()

	u.gitModList = widget.NewList(
		func() int { return len(u.state.GitMods) },
		func() fyne.CanvasObject {
			lbl := widget.NewLabel("gitmod")
			lbl.Truncation = fyne.TextTruncateEllipsis
			return lbl
		},
		func(id widget.ListItemID, obj fyne.CanvasObject) {
			if id >= 0 && id < len(u.state.GitMods) {
				obj.(*widget.Label).SetText(formatGitMod(u.state.GitMods[id]))
			}
		},
	)
	u.gitModList.OnSelected = func(id widget.ListItemID) {
		u.gitModSel = id
		u.gitModRemoveBtn.Enable()
	}
	u.gitModList.OnUnselected = func(id widget.ListItemID) {
		u.gitModSel = -1
		u.gitModRemoveBtn.Disable()
	}

	gmTop := container.NewVBox(
		container.NewBorder(nil, nil, nil, addGitModBtn, gmURLEntry),
		container.NewGridWithColumns(2, gmTagEntry, gmAssetEntry),
	)
	gmFooter := container.NewBorder(nil, nil, u.gitModCountLbl, u.gitModRemoveBtn)
	gmCard := widget.NewCard(
		"GitHub Mod (gitMods)",
		"CurseForge 外の Mod を GitHub Release から自動取得し overrides/mods/ へ追加します（-sources/-dev/-api 等は自動除外）。",
		container.NewBorder(gmTop, gmFooter, nil, nil, u.gitModList),
	)

	// Sub-tab 2: Local Mods (mods.add)
	u.addModsEd = newStringListEditor(&u.state.AddMods, u.updateTabBadges)
	localModEntry := widget.NewEntry()
	localModEntry.SetPlaceHolder("ローカルの .jar ファイルまたはフォルダパス")
	addLocalModText := func() {
		if u.addModsEd.addUnique(localModEntry.Text) {
			localModEntry.SetText("")
		}
	}
	localModEntry.OnSubmitted = func(_ string) { addLocalModText() }
	addLocalModBtn := widget.NewButtonWithIcon("追加", theme.ContentAddIcon(), addLocalModText)
	pickJarBtn := widget.NewButtonWithIcon("JAR を選択...", theme.FileIcon(), func() {
		showOpenFileDialog(u.win, u.state.BaseDir, []string{".jar"}, func(p string) {
			u.addModsEd.addUnique(p)
		})
	})
	pickModDirBtn := widget.NewButtonWithIcon("フォルダを選択...", theme.FolderOpenIcon(), func() {
		showOpenFolderDialog(u.win, u.state.BaseDir, func(p string) {
			u.addModsEd.addUnique(p)
		})
	})
	addModsTop := container.NewVBox(
		container.NewBorder(nil, nil, nil, addLocalModBtn, localModEntry),
		container.NewHBox(pickJarBtn, pickModDirBtn),
	)
	addModsCard := u.addModsEd.card(
		"ローカル Mod (mods.add)",
		"指定した .jar ファイル、またはフォルダ直下の .jar 一式を overrides/mods/ に追加します。",
		addModsTop,
	)

	// Sub-tab 3: Overlays (overlays)
	u.overlaysEd = newStringListEditor(&u.state.Overlays, u.updateTabBadges)
	overlayEntry := widget.NewEntry()
	overlayEntry.SetPlaceHolder("オーバーレイフォルダパス（config や scripts 等を overrides/ にマージ）")
	addOverlayText := func() {
		if u.overlaysEd.addUnique(overlayEntry.Text) {
			overlayEntry.SetText("")
		}
	}
	overlayEntry.OnSubmitted = func(_ string) { addOverlayText() }
	addOverlayBtn := widget.NewButtonWithIcon("追加", theme.ContentAddIcon(), addOverlayText)
	pickOverlayBtn := widget.NewButtonWithIcon("フォルダを選択...", theme.FolderOpenIcon(), func() {
		showOpenFolderDialog(u.win, u.state.BaseDir, func(p string) {
			u.overlaysEd.addUnique(p)
		})
	})
	overlaysTop := container.NewBorder(nil, nil, nil, container.NewHBox(addOverlayBtn, pickOverlayBtn), overlayEntry)
	overlaysCard := u.overlaysEd.card(
		"オーバーレイフォルダ (overlays)",
		"フォルダ内のファイル（および manifest-additions.json）を overrides/ に統合します。",
		overlaysTop,
	)

	// Sub-tab 4: Local Patch ZIPs (patchZips)
	u.patchZipsEd = newStringListEditor(&u.state.PatchZips, u.updateTabBadges)
	patchZipEntry := widget.NewEntry()
	patchZipEntry.SetPlaceHolder("ローカルの CurseForge パッチ ZIP（manifest-additions.json / overrides/ を含む）")
	addPatchZipText := func() {
		if u.patchZipsEd.addUnique(patchZipEntry.Text) {
			patchZipEntry.SetText("")
		}
	}
	patchZipEntry.OnSubmitted = func(_ string) { addPatchZipText() }
	addPatchZipBtn := widget.NewButtonWithIcon("追加", theme.ContentAddIcon(), addPatchZipText)
	pickPatchZipBtn := widget.NewButtonWithIcon("ZIP を選択...", theme.FileIcon(), func() {
		showOpenFileDialog(u.win, u.state.BaseDir, []string{".zip"}, func(p string) {
			u.patchZipsEd.addUnique(p)
		})
	})
	patchZipsTop := container.NewBorder(nil, nil, nil, container.NewHBox(addPatchZipBtn, pickPatchZipBtn), patchZipEntry)
	patchZipsCard := u.patchZipsEd.card(
		"ローカルパッチ ZIP (patchZips)",
		"lwjgl3ify-*-curse.zip のようなパッチ ZIP を適用します。",
		patchZipsTop,
	)

	// Sub-tab 5: Advanced GitHub Releases (githubReleases)
	ghRepoEntry := widget.NewEntry()
	ghRepoEntry.SetPlaceHolder("owner/repo または GitHub URL")
	ghTagEntry := widget.NewEntry()
	ghTagEntry.SetPlaceHolder("タグ（空欄で latest）")
	ghAssetEntry := widget.NewEntry()
	ghAssetEntry.SetPlaceHolder("アセット Glob（例: *-curse.zip）")
	ghTargetEntry := widget.NewEntry()
	ghTargetEntry.SetPlaceHolder("配置先（type=override 時のみ）")
	ghTypeSelect := widget.NewSelect([]string{"mod", "patch-zip", "override"}, nil)
	ghTypeSelect.PlaceHolder = "種類を選択"
	ghTypeSelect.SetSelected("mod")

	addGHRel := func() {
		repo := strings.TrimSpace(ghRepoEntry.Text)
		if repo == "" {
			dialog.ShowInformation("入力不足", "リポジトリ (owner/repo または URL) を入力してください。", u.win)
			return
		}
		u.state.GitHubReleases = append(u.state.GitHubReleases, config.GitHubReleaseSpec{
			Repo:   repo,
			Tag:    strings.TrimSpace(ghTagEntry.Text),
			Asset:  strings.TrimSpace(ghAssetEntry.Text),
			Type:   ghTypeSelect.Selected,
			Target: strings.TrimSpace(ghTargetEntry.Text),
		})
		ghRepoEntry.SetText("")
		ghTagEntry.SetText("")
		ghAssetEntry.SetText("")
		ghTargetEntry.SetText("")
		u.refreshGHReleasesList()
	}
	addGHRelBtn := widget.NewButtonWithIcon("追加", theme.ContentAddIcon(), addGHRel)

	u.ghRelCountLbl = widget.NewLabel("登録なし")
	u.ghRelRemoveBtn = widget.NewButtonWithIcon("選択項目を削除", theme.DeleteIcon(), func() {
		if u.ghRelSel < 0 || u.ghRelSel >= len(u.state.GitHubReleases) {
			return
		}
		u.state.GitHubReleases = append(u.state.GitHubReleases[:u.ghRelSel], u.state.GitHubReleases[u.ghRelSel+1:]...)
		u.ghRelSel = -1
		u.ghRelList.UnselectAll()
		u.refreshGHReleasesList()
	})
	u.ghRelRemoveBtn.Disable()

	u.ghRelList = widget.NewList(
		func() int { return len(u.state.GitHubReleases) },
		func() fyne.CanvasObject {
			lbl := widget.NewLabel("ghrel")
			lbl.Truncation = fyne.TextTruncateEllipsis
			return lbl
		},
		func(id widget.ListItemID, obj fyne.CanvasObject) {
			if id >= 0 && id < len(u.state.GitHubReleases) {
				obj.(*widget.Label).SetText(formatGitHubRelease(u.state.GitHubReleases[id]))
			}
		},
	)
	u.ghRelList.OnSelected = func(id widget.ListItemID) {
		u.ghRelSel = id
		u.ghRelRemoveBtn.Enable()
	}
	u.ghRelList.OnUnselected = func(id widget.ListItemID) {
		u.ghRelSel = -1
		u.ghRelRemoveBtn.Disable()
	}

	ghRelTop := container.NewVBox(
		container.NewBorder(nil, nil, nil, container.NewHBox(ghTypeSelect, addGHRelBtn), ghRepoEntry),
		container.NewGridWithColumns(3, ghTagEntry, ghAssetEntry, ghTargetEntry),
	)
	ghRelFooter := container.NewBorder(nil, nil, u.ghRelCountLbl, u.ghRelRemoveBtn)
	ghRelCard := widget.NewCard(
		"GitHub Releases (詳細設定)",
		"任意の GitHub Release アセットを patch-zip / mod / override として取得・適用します。",
		container.NewBorder(ghRelTop, ghRelFooter, nil, nil, u.ghRelList),
	)

	u.gitModsTab = container.NewTabItem("GitHub Mod (0)", container.NewPadded(gmCard))
	u.addModsTab = container.NewTabItem("ローカル Mod (0)", container.NewPadded(addModsCard))
	u.overlaysTab = container.NewTabItem("オーバーレイ (0)", container.NewPadded(overlaysCard))
	u.patchZipsTab = container.NewTabItem("パッチ ZIP (0)", container.NewPadded(patchZipsCard))
	u.ghReleasesTab = container.NewTabItem("GitHub Releases (0)", container.NewPadded(ghRelCard))

	u.modsSubTabs = container.NewAppTabs(
		u.gitModsTab,
		u.addModsTab,
		u.overlaysTab,
		u.patchZipsTab,
		u.ghReleasesTab,
	)
	return u.modsSubTabs
}

func (u *cfpatchUI) buildExclusionsTab() fyne.CanvasObject {
	tip := widget.NewLabel("ヒント: 「インスペクト」タブで Modpack を解析すると、同梱 Mod や CurseForge projectID/fileID をワンクリックでここへ追加できます。")
	tip.Wrapping = fyne.TextWrapWord

	// 1. Override mod patterns
	u.removeOverEd = newStringListEditor(&u.state.RemoveOverrides, u.updateTabBadges)
	overEntry := widget.NewEntry()
	overEntry.SetPlaceHolder("Glob / 部分一致（例: old-mod-*.jar）")
	addOver := func() {
		if u.removeOverEd.addUnique(overEntry.Text) {
			overEntry.SetText("")
		}
	}
	overEntry.OnSubmitted = func(_ string) { addOver() }
	overAddBtn := widget.NewButtonWithIcon("追加", theme.ContentAddIcon(), addOver)
	overCard := u.removeOverEd.card(
		"Override Mod 除外",
		"overrides/mods/ から一致ファイルを除外",
		container.NewBorder(nil, nil, nil, overAddBtn, overEntry),
	)

	// 2. CurseForge projectIDs
	pidEntry := widget.NewEntry()
	pidEntry.SetPlaceHolder("projectID（カンマ区切り可）")
	addPIDs := func() {
		ids, err := parseIDList(pidEntry.Text)
		if err != nil {
			dialog.ShowError(err, u.win)
			return
		}
		for _, id := range ids {
			u.addRemoveProjectID(id)
		}
		pidEntry.SetText("")
	}
	pidEntry.OnSubmitted = func(_ string) { addPIDs() }
	pidAddBtn := widget.NewButtonWithIcon("追加", theme.ContentAddIcon(), addPIDs)

	u.pidCountLbl = widget.NewLabel("登録なし")
	u.pidRemoveBtn = widget.NewButtonWithIcon("選択項目を削除", theme.DeleteIcon(), func() {
		if u.pidSel < 0 || u.pidSel >= len(u.state.RemoveProjectIDs) {
			return
		}
		u.state.RemoveProjectIDs = append(u.state.RemoveProjectIDs[:u.pidSel], u.state.RemoveProjectIDs[u.pidSel+1:]...)
		u.pidSel = -1
		u.pidList.UnselectAll()
		u.refreshPIDList()
	})
	u.pidRemoveBtn.Disable()

	u.pidList = widget.NewList(
		func() int { return len(u.state.RemoveProjectIDs) },
		func() fyne.CanvasObject { return widget.NewLabel("0") },
		func(id widget.ListItemID, obj fyne.CanvasObject) {
			if id >= 0 && id < len(u.state.RemoveProjectIDs) {
				obj.(*widget.Label).SetText(strconv.FormatInt(u.state.RemoveProjectIDs[id], 10))
			}
		},
	)
	u.pidList.OnSelected = func(id widget.ListItemID) {
		u.pidSel = id
		u.pidRemoveBtn.Enable()
	}
	u.pidList.OnUnselected = func(id widget.ListItemID) {
		u.pidSel = -1
		u.pidRemoveBtn.Disable()
	}

	pidCard := widget.NewCard(
		"projectID 除外",
		"manifest.json の files から除外",
		container.NewBorder(
			container.NewBorder(nil, nil, nil, pidAddBtn, pidEntry),
			container.NewBorder(nil, nil, u.pidCountLbl, u.pidRemoveBtn),
			nil, nil, u.pidList,
		),
	)

	// 3. CurseForge fileIDs
	fidEntry := widget.NewEntry()
	fidEntry.SetPlaceHolder("fileID（カンマ区切り可）")
	addFIDs := func() {
		ids, err := parseIDList(fidEntry.Text)
		if err != nil {
			dialog.ShowError(err, u.win)
			return
		}
		for _, id := range ids {
			u.addRemoveFileID(id)
		}
		fidEntry.SetText("")
	}
	fidEntry.OnSubmitted = func(_ string) { addFIDs() }
	fidAddBtn := widget.NewButtonWithIcon("追加", theme.ContentAddIcon(), addFIDs)

	u.fidCountLbl = widget.NewLabel("登録なし")
	u.fidRemoveBtn = widget.NewButtonWithIcon("選択項目を削除", theme.DeleteIcon(), func() {
		if u.fidSel < 0 || u.fidSel >= len(u.state.RemoveFileIDs) {
			return
		}
		u.state.RemoveFileIDs = append(u.state.RemoveFileIDs[:u.fidSel], u.state.RemoveFileIDs[u.fidSel+1:]...)
		u.fidSel = -1
		u.fidList.UnselectAll()
		u.refreshFIDList()
	})
	u.fidRemoveBtn.Disable()

	u.fidList = widget.NewList(
		func() int { return len(u.state.RemoveFileIDs) },
		func() fyne.CanvasObject { return widget.NewLabel("0") },
		func(id widget.ListItemID, obj fyne.CanvasObject) {
			if id >= 0 && id < len(u.state.RemoveFileIDs) {
				obj.(*widget.Label).SetText(strconv.FormatInt(u.state.RemoveFileIDs[id], 10))
			}
		},
	)
	u.fidList.OnSelected = func(id widget.ListItemID) {
		u.fidSel = id
		u.fidRemoveBtn.Enable()
	}
	u.fidList.OnUnselected = func(id widget.ListItemID) {
		u.fidSel = -1
		u.fidRemoveBtn.Disable()
	}

	fidCard := widget.NewCard(
		"fileID 除外",
		"manifest.json の files から除外",
		container.NewBorder(
			container.NewBorder(nil, nil, nil, fidAddBtn, fidEntry),
			container.NewBorder(nil, nil, u.fidCountLbl, u.fidRemoveBtn),
			nil, nil, u.fidList,
		),
	)

	grid := container.NewGridWithColumns(3, overCard, pidCard, fidCard)
	return container.NewPadded(container.NewBorder(tip, nil, nil, nil, grid))
}

func (u *cfpatchUI) buildInspectTab() fyne.CanvasObject {
	u.inspectZipEntry = widget.NewEntry()
	u.inspectZipEntry.SetPlaceHolder("解析する Modpack (.zip) を選択")

	pickBtn := widget.NewButtonWithIcon("参照...", theme.FileIcon(), func() {
		hint := u.inspectZipEntry.Text
		if strings.TrimSpace(hint) == "" {
			hint = u.inputZipEntry.Text
		}
		showOpenFileDialog(u.win, hint, []string{".zip"}, func(p string) {
			u.inspectZipEntry.SetText(p)
			u.runInspect()
		})
	})
	useInputBtn := widget.NewButton("入力ZIPを使用", func() {
		if in := strings.TrimSpace(u.inputZipEntry.Text); in != "" {
			u.inspectZipEntry.SetText(in)
			u.runInspect()
		} else {
			dialog.ShowInformation("入力ZIP未設定", "「パッチ適用」タブで入力 Modpack ZIP を先に選択してください。", u.win)
		}
	})
	u.inspectBtn = widget.NewButtonWithIcon("解析する", theme.SearchIcon(), u.runInspect)
	u.inspectBtn.Importance = widget.HighImportance

	topBar := container.NewBorder(nil, nil, nil, container.NewHBox(pickBtn, useInputBtn, u.inspectBtn), u.inspectZipEntry)

	u.inspectSummaryLabel = widget.NewLabel("Modpack ZIP を選択して「解析する」を押すと、manifest と同梱ファイル一覧を表示します。")
	u.inspectSummaryLabel.Wrapping = fyne.TextWrapWord
	summaryCard := widget.NewCard("基本情報", "", u.inspectSummaryLabel)

	// Sub-tab 1: Override Mods
	u.inspectOverFilter = widget.NewEntry()
	u.inspectOverFilter.SetPlaceHolder("Override Mod を絞り込み...")
	u.inspectOverFilter.OnChanged = func(_ string) { u.applyInspectFilters() }

	u.inspectOverExcludeBtn = widget.NewButtonWithIcon("選択 Mod を除外リストへ追加", theme.ContentRemoveIcon(), func() {
		if u.inspectOverSel < 0 || u.inspectOverSel >= len(u.inspectOverFiltered) {
			return
		}
		name := u.inspectOverFiltered[u.inspectOverSel]
		added := u.removeOverEd.addUnique(name)
		if added {
			dialog.ShowInformation("除外リストへ追加", fmt.Sprintf("Override Mod 除外リストに追加しました:\n%s", name), u.win)
		} else {
			dialog.ShowInformation("登録済み", fmt.Sprintf("すでに除外リストに登録されています:\n%s", name), u.win)
		}
	})
	u.inspectOverExcludeBtn.Disable()

	u.inspectOverList = widget.NewList(
		func() int { return len(u.inspectOverFiltered) },
		func() fyne.CanvasObject {
			lbl := widget.NewLabel("mod.jar")
			lbl.Truncation = fyne.TextTruncateEllipsis
			return lbl
		},
		func(id widget.ListItemID, obj fyne.CanvasObject) {
			if id >= 0 && id < len(u.inspectOverFiltered) {
				obj.(*widget.Label).SetText(u.inspectOverFiltered[id])
			}
		},
	)
	u.inspectOverList.OnSelected = func(id widget.ListItemID) {
		u.inspectOverSel = id
		u.inspectOverExcludeBtn.Enable()
	}
	u.inspectOverList.OnUnselected = func(id widget.ListItemID) {
		u.inspectOverSel = -1
		u.inspectOverExcludeBtn.Disable()
	}

	overPane := container.NewBorder(
		container.NewBorder(nil, nil, nil, u.inspectOverExcludeBtn, u.inspectOverFilter),
		nil, nil, nil, u.inspectOverList,
	)

	// Sub-tab 2: Manifest Mods (CurseForge projectID / fileID)
	u.inspectMFinderFilter = widget.NewEntry()
	u.inspectMFinderFilter.SetPlaceHolder("projectID / fileID で絞り込み...")
	u.inspectMFinderFilter.OnChanged = func(_ string) { u.applyInspectFilters() }

	u.inspectExcludePIDBtn = widget.NewButtonWithIcon("projectID を除外", theme.ContentRemoveIcon(), func() {
		if u.inspectMSel < 0 || u.inspectMSel >= len(u.inspectMFiltered) {
			return
		}
		pid := u.inspectMFiltered[u.inspectMSel].ProjectID
		if u.addRemoveProjectID(pid) {
			dialog.ShowInformation("除外リストへ追加", fmt.Sprintf("projectID %d を除外リストに追加しました。", pid), u.win)
		} else {
			dialog.ShowInformation("登録済み", fmt.Sprintf("projectID %d はすでに除外リストに登録されています。", pid), u.win)
		}
	})
	u.inspectExcludePIDBtn.Disable()

	u.inspectExcludeFIDBtn = widget.NewButtonWithIcon("fileID を除外", theme.ContentRemoveIcon(), func() {
		if u.inspectMSel < 0 || u.inspectMSel >= len(u.inspectMFiltered) {
			return
		}
		fid := u.inspectMFiltered[u.inspectMSel].FileID
		if u.addRemoveFileID(fid) {
			dialog.ShowInformation("除外リストへ追加", fmt.Sprintf("fileID %d を除外リストに追加しました。", fid), u.win)
		} else {
			dialog.ShowInformation("登録済み", fmt.Sprintf("fileID %d はすでに除外リストに登録されています。", fid), u.win)
		}
	})
	u.inspectExcludeFIDBtn.Disable()

	u.inspectMList = widget.NewList(
		func() int { return len(u.inspectMFiltered) },
		func() fyne.CanvasObject {
			lbl := widget.NewLabel("projectID / fileID")
			lbl.TextStyle = fyne.TextStyle{Monospace: true}
			return lbl
		},
		func(id widget.ListItemID, obj fyne.CanvasObject) {
			if id >= 0 && id < len(u.inspectMFiltered) {
				m := u.inspectMFiltered[id]
				reqStr := "任意"
				if m.Required {
					reqStr = "必須"
				}
				obj.(*widget.Label).SetText(fmt.Sprintf("projectID: %-10d  fileID: %-10d  (%s)", m.ProjectID, m.FileID, reqStr))
			}
		},
	)
	u.inspectMList.OnSelected = func(id widget.ListItemID) {
		u.inspectMSel = id
		u.inspectExcludePIDBtn.Enable()
		u.inspectExcludeFIDBtn.Enable()
	}
	u.inspectMList.OnUnselected = func(id widget.ListItemID) {
		u.inspectMSel = -1
		u.inspectExcludePIDBtn.Disable()
		u.inspectExcludeFIDBtn.Disable()
	}

	manifestPane := container.NewBorder(
		container.NewBorder(nil, nil, nil, container.NewHBox(u.inspectExcludePIDBtn, u.inspectExcludeFIDBtn), u.inspectMFinderFilter),
		nil, nil, nil, u.inspectMList,
	)

	// Sub-tab 3: Patches & Libraries
	u.inspectPatchesEntry = widget.NewMultiLineEntry()
	u.inspectPatchesEntry.TextStyle = fyne.TextStyle{Monospace: true}
	u.inspectPatchesEntry.Wrapping = fyne.TextWrapWord
	u.inspectPatchesEntry.SetPlaceHolder("パッチやライブラリ情報は解析後に表示されます。")

	u.inspectOverTab = container.NewTabItem("Override Mods (0)", container.NewPadded(overPane))
	u.inspectManifestTab = container.NewTabItem("CurseForge Mods (0)", container.NewPadded(manifestPane))
	u.inspectPatchesTab = container.NewTabItem("パッチ・ライブラリ", container.NewPadded(u.inspectPatchesEntry))

	u.inspectSubTabs = container.NewAppTabs(u.inspectOverTab, u.inspectManifestTab, u.inspectPatchesTab)

	return container.NewPadded(container.NewBorder(
		container.NewVBox(topBar, summaryCard),
		nil, nil, nil,
		u.inspectSubTabs,
	))
}

// --- Recipe actions ---

func (u *cfpatchUI) onNewRecipe() {
	starter := config.StarterRecipe(true)
	u.state = stateFromRecipe(starter, "")
	u.syncAllFromState()
	u.appendLog("新規テンプレートレシピを作成しました（lwjgl3ify 有効）。")
}

func (u *cfpatchUI) onOpenRecipe() {
	showOpenFileDialog(u.win, u.state.RecipePath, []string{".json"}, func(p string) {
		r, err := config.LoadRecipe(p)
		if err != nil {
			dialog.ShowError(err, u.win)
			return
		}
		u.state = stateFromRecipe(r, p)
		u.syncAllFromState()
		u.appendLog(fmt.Sprintf("レシピを読み込みました: %s", p))
	})
}

func (u *cfpatchUI) onSaveRecipe() {
	if strings.TrimSpace(u.state.RecipePath) == "" {
		u.onSaveRecipeAs()
		return
	}
	recipe, err := u.state.toRecipe()
	if err != nil {
		dialog.ShowError(err, u.win)
		return
	}
	if err := config.SaveRecipe(u.state.RecipePath, recipe); err != nil {
		dialog.ShowError(err, u.win)
		return
	}
	u.state.BaseDir = recipe.BaseDir
	u.updateRecipeStatusLabel()
	u.appendLog(fmt.Sprintf("レシピを保存しました: %s", u.state.RecipePath))
	dialog.ShowInformation("保存完了", fmt.Sprintf("レシピを保存しました:\n%s", u.state.RecipePath), u.win)
}

func (u *cfpatchUI) onSaveRecipeAs() {
	recipe, err := u.state.toRecipe()
	if err != nil {
		dialog.ShowError(err, u.win)
		return
	}
	defName := "cfpatch.json"
	if u.state.RecipePath != "" {
		defName = filepath.Base(u.state.RecipePath)
	}
	showSaveFileDialog(u.win, u.state.RecipePath, defName, []string{".json"}, func(p string, w fyne.URIWriteCloser) {
		defer w.Close()
		data, err := json.MarshalIndent(recipe, "", "  ")
		if err != nil {
			dialog.ShowError(err, u.win)
			return
		}
		data = append(data, '\n')
		if _, err := w.Write(data); err != nil {
			dialog.ShowError(err, u.win)
			return
		}
		u.state.RecipePath = p
		if abs, err := filepath.Abs(p); err == nil {
			u.state.BaseDir = filepath.Dir(abs)
		}
		u.updateRecipeStatusLabel()
		u.appendLog(fmt.Sprintf("レシピを別名保存しました: %s", p))
	})
}

func (u *cfpatchUI) onPreviewRecipeJSON() {
	recipe, err := u.state.toRecipe()
	if err != nil {
		dialog.ShowError(err, u.win)
		return
	}
	data, err := json.MarshalIndent(recipe, "", "  ")
	if err != nil {
		dialog.ShowError(err, u.win)
		return
	}
	preview := widget.NewMultiLineEntry()
	preview.TextStyle = fyne.TextStyle{Monospace: true}
	preview.SetText(string(data))

	d := dialog.NewCustom("現在のレシピ JSON プレビュー", "閉じる", container.NewScroll(preview), u.win)
	d.Resize(fyne.NewSize(680, 500))
	d.Show()
}

// --- Apply execution ---

func (u *cfpatchUI) runApply(dryRun bool) {
	if u.running {
		return
	}
	inputZip := strings.TrimSpace(u.inputZipEntry.Text)
	if inputZip == "" {
		dialog.ShowInformation("入力ZIP未選択", "「入力 Modpack ZIP」を選択してください。", u.win)
		return
	}
	outputZip := strings.TrimSpace(u.outputZipEntry.Text)
	if outputZip == "" {
		outputZip = runner.DefaultOutputPath(inputZip)
		u.lastAutoOutput = outputZip
		u.outputZipEntry.SetText(outputZip)
	}

	req, err := u.state.toApplyRequest(
		inputZip,
		outputZip,
		u.cacheDirEntry.Text,
		u.noCacheCheck.Checked,
		dryRun,
		func(line string) {
			fyne.Do(func() {
				u.appendLog(line)
			})
		},
	)
	if err != nil {
		dialog.ShowError(err, u.win)
		return
	}

	u.setRunning(true, dryRun)
	modeLabel := "パッチ適用"
	if dryRun {
		modeLabel = "Dry-run"
	}
	u.appendLog(fmt.Sprintf("=== %s 開始 (%s) ===", modeLabel, time.Now().Format("15:04:05")))

	go func() {
		res, runErr := runner.Apply(req)
		fyne.Do(func() {
			u.setRunning(false, dryRun)
			if runErr != nil {
				u.appendLog(fmt.Sprintf("エラー: %v", runErr))
				u.statusLabel.SetText("エラー終了")
				dialog.ShowError(runErr, u.win)
				return
			}
			u.appendLog(runner.FormatReport(res.Options, res.Report))
			if dryRun {
				u.statusLabel.SetText("Dry-run 完了")
				dialog.ShowInformation(
					"Dry-run 完了",
					fmt.Sprintf("追加: %d件 / 上書き: %d件 / 除外(override): %d件 / 除外(manifest): %d件\nmanifest.json 変更: %v",
						len(res.Report.AddedFiles),
						len(res.Report.OverwrittenFiles),
						len(res.Report.RemovedOverrideFiles),
						res.Report.RemovedManifestFiles,
						res.Report.ManifestChanged,
					),
					u.win,
				)
			} else {
				u.statusLabel.SetText("パッチ適用完了")
				dialog.ShowInformation(
					"パッチ適用完了",
					fmt.Sprintf("出力しました:\n%s\n\n追加: %d件 / 上書き: %d件 / 除外(override): %d件 / 除外(manifest): %d件",
						res.Options.OutputZip,
						len(res.Report.AddedFiles),
						len(res.Report.OverwrittenFiles),
						len(res.Report.RemovedOverrideFiles),
						res.Report.RemovedManifestFiles,
					),
					u.win,
				)
			}
		})
	}()
}

func (u *cfpatchUI) setRunning(active, dryRun bool) {
	u.running = active
	if active {
		u.applyBtn.Disable()
		u.dryRunBtn.Disable()
		u.progressBar.Show()
		u.progressBar.Start()
		if dryRun {
			u.statusLabel.SetText("Dry-run 実行中...")
		} else {
			u.statusLabel.SetText("パッチ適用中...")
		}
	} else {
		u.progressBar.Stop()
		u.progressBar.Hide()
		u.applyBtn.Enable()
		u.dryRunBtn.Enable()
	}
}

func (u *cfpatchUI) appendLog(line string) {
	if u.logEntry.Text == "" {
		u.logEntry.SetText(line)
	} else {
		u.logEntry.SetText(u.logEntry.Text + "\n" + line)
	}
	u.logEntry.CursorRow = strings.Count(u.logEntry.Text, "\n")
}

// --- Inspect execution ---

func (u *cfpatchUI) runInspect() {
	zipPath := strings.TrimSpace(u.inspectZipEntry.Text)
	if zipPath == "" {
		dialog.ShowInformation("ZIP未選択", "解析する Modpack ZIP を選択してください。", u.win)
		return
	}
	u.inspectBtn.Disable()
	u.inspectSummaryLabel.SetText("解析中...")

	go func() {
		res, err := patcher.Inspect(zipPath)
		fyne.Do(func() {
			u.inspectBtn.Enable()
			if err != nil {
				u.inspectSummaryLabel.SetText("解析に失敗しました。")
				dialog.ShowError(err, u.win)
				return
			}
			u.inspectResult = res
			u.renderInspectResult(res)
		})
	}()
}

func (u *cfpatchUI) renderInspectResult(res *patcher.InspectResult) {
	var lines []string
	lines = append(lines, fmt.Sprintf("Modpack: %s  (Version: %s%s)",
		nonEmpty(res.Name, "-"),
		nonEmpty(res.Version, "-"),
		formatAuthorSuffix(res.Author),
	))
	lines = append(lines, fmt.Sprintf("Minecraft: %s  |  ModLoaders: %s",
		nonEmpty(res.MCVersion, "-"),
		nonEmpty(strings.Join(res.ModLoaders, ", "), "-"),
	))
	lines = append(lines, fmt.Sprintf("Java: %s  |  推奨 RAM: %s  |  Overrides: %s",
		formatAny(res.JavaVersion, "未設定"),
		formatRAM(res.RecommendedRAM),
		nonEmpty(res.OverridesDir, "overrides"),
	))
	lines = append(lines, fmt.Sprintf("CurseForge Mods: %d 件  |  Override Mods: %d 件  |  ZIP総エントリ: %d 件",
		res.ManifestFiles,
		len(res.OverrideMods),
		res.TotalEntries,
	))
	u.inspectSummaryLabel.SetText(strings.Join(lines, "\n"))

	var pb strings.Builder
	fmt.Fprintf(&pb, "Manifest Patches (%d):\n", len(res.Patches))
	for _, p := range res.Patches {
		fmt.Fprintf(&pb, "  - %s\n", p)
	}
	fmt.Fprintf(&pb, "\nOverride Patches (%d):\n", len(res.OverridePatches))
	for _, p := range res.OverridePatches {
		fmt.Fprintf(&pb, "  - %s\n", p)
	}
	fmt.Fprintf(&pb, "\nOverride Libraries (%d):\n", len(res.OverrideLibs))
	for _, l := range res.OverrideLibs {
		fmt.Fprintf(&pb, "  - %s\n", l)
	}
	u.inspectPatchesEntry.SetText(pb.String())

	u.inspectOverTab.Text = fmt.Sprintf("Override Mods (%d)", len(res.OverrideMods))
	u.inspectManifestTab.Text = fmt.Sprintf("CurseForge Mods (%d)", len(res.ManifestFileEntries))
	u.inspectPatchesTab.Text = fmt.Sprintf("パッチ・ライブラリ (%d)", len(res.Patches)+len(res.OverridePatches)+len(res.OverrideLibs))
	u.inspectSubTabs.Refresh()

	u.applyInspectFilters()
}

func (u *cfpatchUI) applyInspectFilters() {
	if u.inspectResult == nil {
		u.inspectOverFiltered = nil
		u.inspectMFiltered = nil
		u.inspectOverList.Refresh()
		u.inspectMList.Refresh()
		return
	}

	qOver := strings.ToLower(strings.TrimSpace(u.inspectOverFilter.Text))
	u.inspectOverFiltered = u.inspectOverFiltered[:0]
	for _, m := range u.inspectResult.OverrideMods {
		if qOver == "" || strings.Contains(strings.ToLower(m), qOver) {
			u.inspectOverFiltered = append(u.inspectOverFiltered, m)
		}
	}
	u.inspectOverSel = -1
	u.inspectOverList.UnselectAll()
	u.inspectOverExcludeBtn.Disable()
	u.inspectOverList.Refresh()

	qM := strings.ToLower(strings.TrimSpace(u.inspectMFinderFilter.Text))
	u.inspectMFiltered = u.inspectMFiltered[:0]
	for _, e := range u.inspectResult.ManifestFileEntries {
		if qM == "" ||
			strings.Contains(strconv.FormatInt(e.ProjectID, 10), qM) ||
			strings.Contains(strconv.FormatInt(e.FileID, 10), qM) {
			u.inspectMFiltered = append(u.inspectMFiltered, e)
		}
	}
	u.inspectMSel = -1
	u.inspectMList.UnselectAll()
	u.inspectExcludePIDBtn.Disable()
	u.inspectExcludeFIDBtn.Disable()
	u.inspectMList.Refresh()
}

// --- State <-> Widget synchronization ---

func (u *cfpatchUI) syncAllFromState() {
	// Re-bind stringListEditors to current state slices.
	u.addModsEd.items = &u.state.AddMods
	u.overlaysEd.items = &u.state.Overlays
	u.patchZipsEd.items = &u.state.PatchZips
	u.removeOverEd.items = &u.state.RemoveOverrides

	u.lwjglCheck.SetChecked(u.state.Lwjgl3ifyEnabled)
	if u.state.Lwjgl3ifyEnabled {
		u.lwjglTagEntry.Enable()
	} else {
		u.lwjglTagEntry.Disable()
	}
	u.lwjglTagEntry.SetText(u.state.Lwjgl3ifyTag)
	u.javaEntry.SetText(u.state.JavaVersion)
	u.ramEntry.SetText(u.state.RAMMB)
	u.packNameEntry.SetText(u.state.PackName)
	u.packVerEntry.SetText(u.state.PackVersion)
	u.packAuthorEntry.SetText(u.state.PackAuthor)

	u.gitModSel = -1
	u.ghRelSel = -1
	u.pidSel = -1
	u.fidSel = -1

	u.addModsEd.refresh()
	u.overlaysEd.refresh()
	u.patchZipsEd.refresh()
	u.removeOverEd.refresh()
	u.refreshGitModsList()
	u.refreshGHReleasesList()
	u.refreshPIDList()
	u.refreshFIDList()
	u.updateRecipeStatusLabel()
}

func (u *cfpatchUI) refreshGitModsList() {
	u.gitModList.Refresh()
	if len(u.state.GitMods) == 0 {
		u.gitModCountLbl.SetText("登録なし")
	} else {
		u.gitModCountLbl.SetText(formatCount(len(u.state.GitMods)))
	}
	if u.gitModSel < 0 || u.gitModSel >= len(u.state.GitMods) {
		u.gitModSel = -1
		u.gitModRemoveBtn.Disable()
	}
	u.updateTabBadges()
}

func (u *cfpatchUI) refreshGHReleasesList() {
	u.ghRelList.Refresh()
	if len(u.state.GitHubReleases) == 0 {
		u.ghRelCountLbl.SetText("登録なし")
	} else {
		u.ghRelCountLbl.SetText(formatCount(len(u.state.GitHubReleases)))
	}
	if u.ghRelSel < 0 || u.ghRelSel >= len(u.state.GitHubReleases) {
		u.ghRelSel = -1
		u.ghRelRemoveBtn.Disable()
	}
	u.updateTabBadges()
}

func (u *cfpatchUI) refreshPIDList() {
	u.pidList.Refresh()
	if len(u.state.RemoveProjectIDs) == 0 {
		u.pidCountLbl.SetText("登録なし")
	} else {
		u.pidCountLbl.SetText(formatCount(len(u.state.RemoveProjectIDs)))
	}
	if u.pidSel < 0 || u.pidSel >= len(u.state.RemoveProjectIDs) {
		u.pidSel = -1
		u.pidRemoveBtn.Disable()
	}
	u.updateTabBadges()
}

func (u *cfpatchUI) refreshFIDList() {
	u.fidList.Refresh()
	if len(u.state.RemoveFileIDs) == 0 {
		u.fidCountLbl.SetText("登録なし")
	} else {
		u.fidCountLbl.SetText(formatCount(len(u.state.RemoveFileIDs)))
	}
	if u.fidSel < 0 || u.fidSel >= len(u.state.RemoveFileIDs) {
		u.fidSel = -1
		u.fidRemoveBtn.Disable()
	}
	u.updateTabBadges()
}

func (u *cfpatchUI) addRemoveProjectID(id int64) bool {
	if containsInt64(u.state.RemoveProjectIDs, id) {
		return false
	}
	u.state.RemoveProjectIDs = append(u.state.RemoveProjectIDs, id)
	u.refreshPIDList()
	return true
}

func (u *cfpatchUI) addRemoveFileID(id int64) bool {
	if containsInt64(u.state.RemoveFileIDs, id) {
		return false
	}
	u.state.RemoveFileIDs = append(u.state.RemoveFileIDs, id)
	u.refreshFIDList()
	return true
}

func (u *cfpatchUI) updateTabBadges() {
	if u.modsSubTabs != nil {
		u.gitModsTab.Text = fmt.Sprintf("GitHub Mod (%d)", len(u.state.GitMods))
		u.addModsTab.Text = fmt.Sprintf("ローカル Mod (%d)", len(u.state.AddMods))
		u.overlaysTab.Text = fmt.Sprintf("オーバーレイ (%d)", len(u.state.Overlays))
		u.patchZipsTab.Text = fmt.Sprintf("パッチ ZIP (%d)", len(u.state.PatchZips))
		u.ghReleasesTab.Text = fmt.Sprintf("GitHub Releases (%d)", len(u.state.GitHubReleases))
		u.modsSubTabs.Refresh()
	}
	if u.mainTabs != nil {
		totalMods := len(u.state.GitMods) + len(u.state.AddMods) + len(u.state.Overlays) + len(u.state.PatchZips) + len(u.state.GitHubReleases)
		if totalMods > 0 {
			u.modsTabItem.Text = fmt.Sprintf("Mod・オーバーレイ (%d)", totalMods)
		} else {
			u.modsTabItem.Text = "Mod・オーバーレイ"
		}
		totalExcl := len(u.state.RemoveOverrides) + len(u.state.RemoveProjectIDs) + len(u.state.RemoveFileIDs)
		if totalExcl > 0 {
			u.excludeTabItem.Text = fmt.Sprintf("除外設定 (%d)", totalExcl)
		} else {
			u.excludeTabItem.Text = "除外設定"
		}
		u.mainTabs.Refresh()
	}
}

func (u *cfpatchUI) updateRecipeStatusLabel() {
	if strings.TrimSpace(u.state.RecipePath) == "" {
		u.recipeStatusLabel.SetText("レシピ: 未保存（新規）")
	} else {
		u.recipeStatusLabel.SetText("レシピ: " + filepath.Base(u.state.RecipePath))
	}
}

func nonEmpty(s, fallback string) string {
	if strings.TrimSpace(s) == "" {
		return fallback
	}
	return s
}

func formatAuthorSuffix(author string) string {
	if strings.TrimSpace(author) == "" {
		return ""
	}
	return ", 作者: " + author
}

func formatAny(v any, fallback string) string {
	if v == nil {
		return fallback
	}
	return fmt.Sprintf("%v", v)
}

func formatRAM(v any) string {
	if v == nil {
		return "未設定"
	}
	return fmt.Sprintf("%v MB", v)
}
