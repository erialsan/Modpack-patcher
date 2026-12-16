package gui

import (
	"image/color"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
)

// jpTheme wraps Fyne's default theme and supplies a CJK-capable font
// so Japanese UI labels and logs render cleanly without tofu boxes.
type jpTheme struct {
	base    fyne.Theme
	regular fyne.Resource
	mono    fyne.Resource
}

func newJPTheme() fyne.Theme {
	t := &jpTheme{
		base: theme.DefaultTheme(),
	}
	regPath, monoPath := findJapaneseFonts()
	if regPath != "" {
		if res, err := fyne.LoadResourceFromPath(regPath); err == nil {
			t.regular = res
		}
	}
	if monoPath != "" {
		if res, err := fyne.LoadResourceFromPath(monoPath); err == nil {
			t.mono = res
		}
	}
	if t.mono == nil {
		t.mono = t.regular
	}
	return t
}

func (t *jpTheme) Color(name fyne.ThemeColorName, variant fyne.ThemeVariant) color.Color {
	return t.base.Color(name, variant)
}

func (t *jpTheme) Icon(name fyne.ThemeIconName) fyne.Resource {
	return t.base.Icon(name)
}

func (t *jpTheme) Size(name fyne.ThemeSizeName) float32 {
	return t.base.Size(name)
}

func (t *jpTheme) Font(style fyne.TextStyle) fyne.Resource {
	if style.Monospace {
		if t.mono != nil {
			return t.mono
		}
		return t.base.Font(style)
	}
	if t.regular != nil {
		return t.regular
	}
	return t.base.Font(style)
}

func findJapaneseFonts() (regularPath, monoPath string) {
	// 1. Explicit environment overrides (also set by Nix wrapper via --set-default).
	for _, envName := range []string{"CFPATCH_FONT", "FYNE_FONT"} {
		if p := strings.TrimSpace(os.Getenv(envName)); p != "" && fileExists(p) {
			regularPath = p
			break
		}
	}
	if p := strings.TrimSpace(os.Getenv("CFPATCH_MONO_FONT")); p != "" && fileExists(p) {
		monoPath = p
	}
	if regularPath != "" && monoPath != "" {
		return regularPath, monoPath
	}

	// 2. Query fontconfig on Unix systems (prefer standalone .ttf/.otf gothic fonts).
	if runtime.GOOS != "windows" {
		if reg, mono := findFontsViaFontconfig(); reg != "" || mono != "" {
			if regularPath == "" {
				regularPath = reg
			}
			if monoPath == "" {
				monoPath = mono
			}
		}
	}
	if regularPath != "" {
		if monoPath == "" {
			monoPath = regularPath
		}
		return regularPath, monoPath
	}

	// 3. Fallback static paths per OS.
	candidates := staticJapaneseFontCandidates()
	for _, p := range candidates {
		if fileExists(p) {
			regularPath = p
			break
		}
	}
	if monoPath == "" {
		monoPath = regularPath
	}
	return regularPath, monoPath
}

func findFontsViaFontconfig() (regularPath, monoPath string) {
	fcList, err := exec.LookPath("fc-list")
	if err != nil {
		return "", ""
	}
	out, err := exec.Command(fcList, ":lang=ja", "file").Output()
	if err != nil {
		return "", ""
	}

	var files []string
	seen := make(map[string]bool)
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		p := strings.TrimSuffix(line, ":")
		if idx := strings.Index(p, ":"); idx != -1 {
			p = strings.TrimSpace(p[:idx])
		}
		if p == "" || seen[p] || !fileExists(p) {
			continue
		}
		lower := strings.ToLower(p)
		if !strings.HasSuffix(lower, ".ttf") && !strings.HasSuffix(lower, ".otf") {
			continue
		}
		seen[p] = true
		files = append(files, p)
	}

	regularPrefs := []string{
		"notosansjp-regular",
		"notosanscjkjp-regular",
		"ipagp.ttf",
		"migu-1p-regular",
		"vl-pgothic",
		"takaopgothic",
		"biz-udpgothic",
		"koruri-regular",
		"ipag.ttf",
		"migu-1m-regular",
		"gothic",
		"sans",
	}
	monoPrefs := []string{
		"ipag.ttf",
		"migu-1m-regular",
		"notosansmonocjkjp",
		"vl-gothic",
		"takaogothic",
		"biz-udgothic",
		"mono",
	}

	regularPath = pickPreferredFont(files, regularPrefs)
	monoPath = pickPreferredFont(files, monoPrefs)
	if regularPath == "" && len(files) > 0 {
		regularPath = files[0]
	}
	return regularPath, monoPath
}

func pickPreferredFont(files []string, prefs []string) string {
	for _, pref := range prefs {
		for _, f := range files {
			base := strings.ToLower(filepath.Base(f))
			if strings.Contains(base, pref) && !strings.Contains(base, "bold") && !strings.Contains(base, "italic") {
				return f
			}
		}
	}
	for _, pref := range prefs {
		for _, f := range files {
			base := strings.ToLower(filepath.Base(f))
			if strings.Contains(base, pref) {
				return f
			}
		}
	}
	return ""
}

func staticJapaneseFontCandidates() []string {
	switch runtime.GOOS {
	case "darwin":
		return []string{
			"/System/Library/Fonts/ヒラギノ角ゴシック W3.ttc",
			"/Library/Fonts/Osaka.ttf",
			"/System/Library/Fonts/AppleSDGothicNeo.ttc",
		}
	case "windows":
		winDir := os.Getenv("WINDIR")
		if winDir == "" {
			winDir = `C:\Windows`
		}
		fontsDir := filepath.Join(winDir, "Fonts")
		return []string{
			filepath.Join(fontsDir, "BIZ-UDGothicR.ttc"),
			filepath.Join(fontsDir, "YuGothM.ttc"),
			filepath.Join(fontsDir, "meiryo.ttc"),
			filepath.Join(fontsDir, "msgothic.ttc"),
		}
	default:
		return []string{
			"/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc",
			"/usr/share/fonts/noto-cjk/NotoSansCJK-Regular.ttc",
			"/usr/share/fonts/truetype/fonts-japanese-gothic.ttf",
			"/usr/share/fonts/truetype/ipafont-gothic/ipagp.ttf",
			"/usr/share/fonts/truetype/vlgothic/VL-PGothic-Regular.ttf",
		}
	}
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
