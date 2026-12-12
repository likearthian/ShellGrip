package app

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"golang.org/x/text/encoding/charmap"
)

type previewTextFormat struct {
	digest                 [32]byte
	bom, crlf, windows1252 bool
}

type previewEdit struct {
	buffer *ui.TextBuffer
	saved  uint64
	format previewTextFormat
	scroll ui.ScrollState
	saving bool
	err    string
}

func (p *filePreview) blocksClose() bool {
	return p != nil && p.edit != nil && (p.edit.saving || p.edit.buffer.Version() != p.edit.saved)
}

func (a *App) canClosePreview(t *Tab) bool {
	if !t.preview.blocksClose() {
		return true
	}
	a.err = "Finish saving, or save or discard your file edits before leaving the editor."
	return false
}

func (a *App) previewEditor(c *ui.Context, k *colors, t *Tab, p *filePreview) {
	edit := p.edit
	area := ui.TextAreaBufferBase(c.Key("file-editor"), edit.buffer).Label("File editor").
		AutoFocus().TrackScroll(&edit.scroll).Grow(1).MinWidth(0).MinHeight(0).
		Padding(12, 14).Font(defaultFontFamily).FontSize(12).FixedLineHeight(21).
		TextColor(k.text).ReadOnly(edit.saving)
	mod := ui.Ctrl | ui.Shift
	if runtime.GOOS == "darwin" {
		mod = ui.Super
	}
	if !a.paletteOpen && area.Shortcut(mod, ui.KeyS) {
		a.later(c, func() { a.savePreviewEdit(t, p) })
	}
}

func (a *App) savePreviewEdit(t *Tab, p *filePreview) {
	edit := p.edit
	if t.preview != p || edit == nil || !p.blocksClose() || edit.saving {
		return
	}
	edit.saving, edit.err = true, ""
	snapshot, format := edit.buffer.Snapshot(), edit.format
	go func() {
		data, err := format.encode(snapshot)
		if err == nil {
			// two drafts for the same file must check and replace in order.
			a.previewSaveMu.Lock()
			if p.source == "" {
				err = saveLocalPreview(p.path, data, format.digest)
			} else {
				err = saveRemotePreview(p.remote, p.source, data, format.digest)
			}
			a.previewSaveMu.Unlock()
		}
		a.post(func() {
			edit.saving = false
			if err != nil {
				edit.err = "Could not save: " + err.Error()
				return
			}
			edit.saved = snapshot.Version()
			edit.format.digest = sha256.Sum256(data)
		})
		a.invalidate()
	}()
}

func (f previewTextFormat) encode(snapshot ui.TextSnapshot) ([]byte, error) {
	if snapshot.LineCount() > 20001 || snapshot.ByteLen() > 3*maxPreviewText {
		return nil, fmt.Errorf("file exceeds the editor size limit")
	}
	value := snapshot.String()
	if f.crlf {
		value = strings.ReplaceAll(strings.ReplaceAll(value, "\r\n", "\n"), "\n", "\r\n")
	}
	data := []byte(value)
	if f.windows1252 {
		var err error
		data, err = charmap.Windows1252.NewEncoder().Bytes(data)
		if err != nil {
			return nil, fmt.Errorf("some characters cannot be saved in Windows-1252")
		}
	}
	if f.bom {
		data = append([]byte{0xef, 0xbb, 0xbf}, data...)
	}
	if len(data) > maxPreviewText {
		return nil, fmt.Errorf("file exceeds the 2 MiB editor limit")
	}
	return data, nil
}

func editablePreviewText(raw []byte) ([]byte, previewTextFormat, bool) {
	data, ok := decodePreviewText(raw)
	if !ok {
		return nil, previewTextFormat{}, false
	}
	bom := []byte{0xef, 0xbb, 0xbf}
	format := previewTextFormat{
		digest:      sha256.Sum256(raw),
		bom:         bytes.HasPrefix(raw, bom),
		crlf:        bytes.Contains(raw, []byte("\r\n")) && bytes.Count(raw, []byte("\r\n")) == bytes.Count(raw, []byte("\n")),
		windows1252: !utf8.Valid(raw),
	}
	return bytes.ReplaceAll(bytes.TrimPrefix(data, bom), []byte("\r\n"), []byte("\n")), format, true
}

func checkPreviewSave(open func(string) (io.ReadCloser, error), name string, digest [32]byte) error {
	f, err := open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxPreviewText+1))
	if err != nil {
		return err
	}
	if sha256.Sum256(data) != digest {
		return fmt.Errorf("file changed outside ShellGrip. Copy your edits before discarding and reopening the file")
	}
	return nil
}

func saveLocalPreview(name string, data []byte, digest [32]byte) error {
	target, err := filepath.EvalSymlinks(name)
	if err != nil {
		return err
	}
	info, err := os.Stat(target)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0222 == 0 {
		return fmt.Errorf("file is read only or is no longer a regular file")
	}
	writable, err := os.OpenFile(target, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	if err := writable.Close(); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(target), ".shellgrip-edit-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Chmod(info.Mode().Perm())
	}
	return finishPreviewSave(tmp, err, func() error {
		if err := checkPreviewSave(func(name string) (io.ReadCloser, error) { return os.Open(name) }, target, digest); err != nil {
			return err
		}
		return os.Rename(tmp.Name(), target)
	})
}

func saveRemotePreview(fs sftpRemote, name string, data []byte, digest [32]byte) error {
	if _, ok := fs.HasExtension("posix-rename@openssh.com"); !ok {
		return fmt.Errorf("the SFTP server does not support atomic replacement")
	}
	target, err := fs.RealPath(name)
	if err != nil {
		return err
	}
	info, err := fs.Lstat(target)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0222 == 0 {
		return fmt.Errorf("file is read only or is no longer a regular file")
	}
	writable, err := fs.OpenFile(target, os.O_WRONLY)
	if err != nil {
		return err
	}
	if err := writable.Close(); err != nil {
		return err
	}
	tmp := path.Join(path.Dir(target), ".shellgrip-edit-"+rand.Text())
	f, err := fs.CreateUpload(tmp)
	if err != nil {
		return err
	}
	defer fs.Remove(tmp)
	if err = fs.Chmod(tmp, 0600); err == nil {
		_, err = f.Write(data)
	}
	if err == nil {
		err = fs.Chmod(tmp, info.Mode().Perm())
	}
	return finishPreviewSave(f, err, func() error {
		if err := checkPreviewSave(fs.Open, target, digest); err != nil {
			return err
		}
		return fs.PosixRename(tmp, target)
	})
}

func finishPreviewSave(file io.Closer, err error, replace func() error) error {
	closeErr := file.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return replace()
}

func (a *App) previewSaveInProgress() bool {
	for _, t := range a.tabs {
		if p := t.preview; p != nil && p.edit != nil && p.edit.saving {
			a.err = "Wait for the file to finish saving before quitting."
			return true
		}
	}
	return false
}

func (a *App) previewEditActions(c *ui.Context, k *colors, t *Tab, p *filePreview) {
	edit := p.edit
	dirty := p.blocksClose()
	if dirty {
		label := "Unsaved changes"
		if edit.saving {
			label = "Saving…"
		}
		ui.Text(c, label).FontSize(11).TextColor(k.textMuted).Shrink(0)
	}
	if ui.Button(c, "Save").Height(26).Disabled(!dirty || edit.saving).Clicked() {
		a.later(c, func() { a.savePreviewEdit(t, p) })
	}
	label := "Preview"
	if dirty {
		label = "Discard edits"
	}
	if ui.Button(c, label).Height(26).Disabled(edit.saving).Clicked() {
		a.later(c, func() {
			if t.preview != p || edit.saving {
				return
			}
			p.edit = nil
			if p.source == "" {
				a.loadFilePreview(t, p)
			} else {
				p.remoteStamp = previewFileStamp{}
				p.nextFileCheck = time.Time{}
			}
		})
	}
}
