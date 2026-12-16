package gui

import (
	"os"
	"path/filepath"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// setDialogInitialDir sets the starting directory of a Fyne file dialog based on hintPath (or cwd).
func setDialogInitialDir(d *dialog.FileDialog, hintPath string) {
	dir := ""
	if p := strings.TrimSpace(hintPath); p != "" {
		if info, err := os.Stat(p); err == nil {
			if info.IsDir() {
				dir = p
			} else {
				dir = filepath.Dir(p)
			}
		} else {
			parent := filepath.Dir(p)
			if info, err := os.Stat(parent); err == nil && info.IsDir() {
				dir = parent
			}
		}
	}
	if dir == "" {
		if wd, err := os.Getwd(); err == nil {
			dir = wd
		}
	}
	if dir == "" {
		return
	}
	uri := storage.NewFileURI(dir)
	if lister, err := storage.ListerForURI(uri); err == nil {
		d.SetLocation(lister)
	}
}

func showOpenFileDialog(win fyne.Window, hintPath string, exts []string, onPick func(path string)) {
	d := dialog.NewFileOpen(func(r fyne.URIReadCloser, err error) {
		if err != nil {
			dialog.ShowError(err, win)
			return
		}
		if r == nil {
			return
		}
		picked := r.URI().Path()
		_ = r.Close()
		onPick(picked)
	}, win)
	if len(exts) > 0 {
		d.SetFilter(storage.NewExtensionFileFilter(exts))
	}
	setDialogInitialDir(d, hintPath)
	d.Resize(fyne.NewSize(760, 520))
	d.Show()
}

func showSaveFileDialog(win fyne.Window, hintPath, defaultFileName string, exts []string, onSave func(path string, w fyne.URIWriteCloser)) {
	d := dialog.NewFileSave(func(w fyne.URIWriteCloser, err error) {
		if err != nil {
			dialog.ShowError(err, win)
			return
		}
		if w == nil {
			return
		}
		onSave(w.URI().Path(), w)
	}, win)
	if len(exts) > 0 {
		d.SetFilter(storage.NewExtensionFileFilter(exts))
	}
	if defaultFileName != "" {
		d.SetFileName(defaultFileName)
	}
	setDialogInitialDir(d, hintPath)
	d.Resize(fyne.NewSize(760, 520))
	d.Show()
}

func showOpenFolderDialog(win fyne.Window, hintPath string, onPick func(dirPath string)) {
	d := dialog.NewFolderOpen(func(uri fyne.ListableURI, err error) {
		if err != nil {
			dialog.ShowError(err, win)
			return
		}
		if uri == nil {
			return
		}
		onPick(uri.Path())
	}, win)
	setDialogInitialDir(d, hintPath)
	d.Resize(fyne.NewSize(760, 520))
	d.Show()
}

// stringListEditor manages an editable slice of strings rendered as a selectable Fyne list.
type stringListEditor struct {
	items       *[]string
	selectedIdx int
	list        *widget.List
	removeBtn   *widget.Button
	countLabel  *widget.Label
	onChanged   func()
}

func newStringListEditor(items *[]string, onChanged func()) *stringListEditor {
	ed := &stringListEditor{
		items:       items,
		selectedIdx: -1,
		countLabel:  widget.NewLabel(""),
		onChanged:   onChanged,
	}

	ed.list = widget.NewList(
		func() int {
			return len(*ed.items)
		},
		func() fyne.CanvasObject {
			lbl := widget.NewLabel("item")
			lbl.Truncation = fyne.TextTruncateEllipsis
			return lbl
		},
		func(id widget.ListItemID, obj fyne.CanvasObject) {
			if id >= 0 && id < len(*ed.items) {
				obj.(*widget.Label).SetText((*ed.items)[id])
			}
		},
	)
	ed.list.OnSelected = func(id widget.ListItemID) {
		ed.selectedIdx = id
		ed.removeBtn.Enable()
	}
	ed.list.OnUnselected = func(id widget.ListItemID) {
		ed.selectedIdx = -1
		ed.removeBtn.Disable()
	}

	ed.removeBtn = widget.NewButtonWithIcon("選択項目を削除", theme.DeleteIcon(), func() {
		if ed.selectedIdx < 0 || ed.selectedIdx >= len(*ed.items) {
			return
		}
		s := *ed.items
		*ed.items = append(s[:ed.selectedIdx], s[ed.selectedIdx+1:]...)
		ed.selectedIdx = -1
		ed.list.UnselectAll()
		ed.removeBtn.Disable()
		ed.refresh()
		if ed.onChanged != nil {
			ed.onChanged()
		}
	})
	ed.removeBtn.Disable()
	ed.refresh()

	return ed
}

func (e *stringListEditor) addUnique(val string) bool {
	val = strings.TrimSpace(val)
	if val == "" || containsString(*e.items, val) {
		return false
	}
	*e.items = append(*e.items, val)
	e.refresh()
	if e.onChanged != nil {
		e.onChanged()
	}
	return true
}

func (e *stringListEditor) refresh() {
	e.list.Refresh()
	if len(*e.items) == 0 {
		e.countLabel.SetText("登録なし")
	} else {
		e.countLabel.SetText(formatCount(len(*e.items)))
	}
	if e.selectedIdx < 0 || e.selectedIdx >= len(*e.items) {
		e.selectedIdx = -1
		e.removeBtn.Disable()
	}
}

func (e *stringListEditor) card(title, subtitle string, topControls fyne.CanvasObject) fyne.CanvasObject {
	footer := container.NewBorder(nil, nil, e.countLabel, e.removeBtn)
	body := container.NewBorder(topControls, footer, nil, nil, e.list)
	return widget.NewCard(title, subtitle, body)
}

func formatCount(n int) string {
	return widgetCountString(n)
}

func widgetCountString(n int) string {
	if n == 0 {
		return "0 件"
	}
	return stringInt(n) + " 件"
}

func stringInt(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
