package app

import (
	"context"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type terminalSSHTransfer struct {
	pane            *Pane
	args            []string
	conn            sshConnection
	ctx             context.Context
	cancel          context.CancelFunc
	fs              remoteFS
	dir, home       string
	local, localDir string
	selected        string
	rows            []sftpRow
	list            ui.ListState
	open, busy      bool
	passwordNeeded  bool
	password        string
	message         string
	copying         bool
}

func (a *App) openTerminalSSHTransfer(p *Pane, conn sshConnection, local, localDir string) {
	if a.win == nil || a.terminalTransfer != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	t := &terminalSSHTransfer{
		pane: p, args: slices.Clone(p.info.Args), conn: conn, local: local, localDir: localDir,
		ctx: ctx, cancel: cancel, open: true,
	}
	a.terminalTransfer = t
	a.connectTerminalTransfer(t)
}

func (a *App) closeTerminalSSHTransfer() {
	t := a.terminalTransfer
	if t == nil {
		return
	}
	a.terminalTransfer = nil
	t.cancel()
}

func (a *App) connectTerminalTransfer(t *terminalSSHTransfer) {
	password := t.password
	var launcher []string
	if t.pane.profile.WSL {
		launcher = t.pane.profile.Command
	}
	t.busy, t.passwordNeeded, t.message, t.password = true, false, "", ""
	go func() {
		if password == "" && len(launcher) == 0 {
			password = loadSSHPassword(t.conn)
		}
		ctx, cancel := context.WithTimeout(t.ctx, 30*time.Second)
		defer cancel()
		fs, closeFS, err := dialSFTPWithLauncher(ctx, t.conn, password, launcher)
		home := ""
		if err == nil {
			stopClose := context.AfterFunc(t.ctx, closeFS)
			home, err = sftpHome(ctx, fs, closeFS)
			if err == nil && home == "" {
				err = errors.New("Could not determine the remote home directory")
			}
			if err != nil {
				stopClose()
			}
		}
		if err != nil && closeFS != nil {
			closeFS()
		}
		a.post(func() {
			if a.terminalTransfer != t {
				return
			}
			t.busy = false
			if err != nil {
				t.passwordNeeded = len(launcher) == 0 && errors.Is(err, errSSHAuth)
				t.message = err.Error()
				return
			}
			t.fs, t.home = fs, home
			a.readTerminalTransferDir(t, home)
		})
		a.invalidate()
	}()
}

func (a *App) readTerminalTransferDir(t *terminalSSHTransfer, dir string) {
	t.busy, t.message, t.selected = true, "", ""
	go func() {
		infos, err := t.fs.ReadDir(dir)
		rows := sftpRows(infos)
		a.post(func() {
			if a.terminalTransfer != t {
				return
			}
			t.busy = false
			if err != nil {
				t.message = err.Error()
				return
			}
			t.dir, t.rows, t.list = dir, rows, ui.ListState{}
		})
		a.invalidate()
	}()
}

func (a *App) terminalSSHTransferDialog(c *ui.Context, k *colors) {
	t := a.terminalTransfer
	if t == nil {
		return
	}
	_, active := terminalSSHConnection(t.pane)
	if !active || !slices.Equal(t.args, t.pane.info.Args) {
		a.closeTerminalSSHTransfer()
		return
	}
	if t.copying {
		return
	}
	ui.DialogBase(c, &t.open, func(backdrop, panel ui.Element) {
		backdrop.Background(k.backdrop)
		panel.Width(490).MaxWidthPercent(90).Padding(18).Gap(10).Radius(14).
			Background(k.panel).Border(1, k.panelBorder).Shadow(0, 18, 44, -6, k.shadowFocused)
		title, confirm := "Download from "+t.conn.dest(), "Download…"
		if t.local != "" {
			title, confirm = "Upload to "+t.conn.dest(), "Upload Here"
		}
		ui.Text(c, title).FontSize(17).FontWeight(700).TextColor(k.text)
		if t.local != "" {
			ui.Text(c, filepath.Base(t.local)).FontSize(13).TextColor(k.textMuted)
		}
		if t.message != "" {
			ui.Text(c, t.message).FontSize(12).TextColor(k.attention)
		}
		submitPassword := false
		if t.passwordNeeded {
			submitPassword = ui.TextInputBase(c, &t.password).Password().Placeholder("SSH password").Label("SSH password").Submitted()
		}
		if t.busy {
			ui.Text(c, "Working…").FontSize(12).TextColor(k.textMuted)
		}
		if t.dir != "" {
			a.terminalTransferFolder(c, k, t)
		}
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if ui.Button(c, "Cancel").Clicked() {
				t.open = false
			}
			switch {
			case t.passwordNeeded:
				if (ui.Button(c, "Connect").Disabled(t.password == "").Clicked() || submitPassword) && t.password != "" && t.open {
					a.connectTerminalTransfer(t)
				}
			case t.fs == nil && !t.busy:
				if ui.Button(c, "Retry").Clicked() {
					a.connectTerminalTransfer(t)
				}
			case t.dir != "":
				if ui.Button(c, confirm).Disabled(t.busy || t.local == "" && t.selected == "").Clicked() && t.open {
					a.runTerminalSSHTransfer(t)
				}
			}
		})
	})
	if !t.open && !t.copying {
		a.closeTerminalSSHTransfer()
	}
}

func (a *App) terminalTransferFolder(c *ui.Context, k *colors, t *terminalSSHTransfer) {
	ui.Row(c).Gap(7).AlignItems(ui.Center).Children(func() {
		if iconButton(c, k, "arrow-up", "Parent Folder", 24, 14).Disabled(t.busy || path.Dir(t.dir) == t.dir).Clicked() {
			a.readTerminalTransferDir(t, path.Dir(t.dir))
		}
		if ui.Button(c, "Home").Disabled(t.busy || t.dir == t.home).Clicked() {
			a.readTerminalTransferDir(t, t.home)
		}
		ui.Text(c, t.dir).FontSize(12).TextColor(k.textMuted).Grow(1).MinWidth(0).SingleLine().Ellipsis("…").Tooltip(t.dir)
	})
	ui.List(c, &t.list, len(t.rows), func(i int) {
		entry := t.rows[i]
		target := path.Join(t.dir, entry.name)
		row := ui.Row(c.Key(target)).Height(28).Padding(0, 6).AlignItems(ui.Center).
			Radius(4).Role(ui.RoleButton).Label(entry.name).Disabled(t.busy || !entry.dir && t.local != "")
		if t.selected == target {
			row.Background(k.panelSel)
		} else if row.Hovered() {
			row.Background(k.hover)
		}
		row.Children(func() {
			glyph, color := fileTreeGlyph(fileTreeRow{name: entry.name, directory: entry.dir}, k)
			ui.Icon(c, icon(glyph)).Size(17, 17).TextColor(color)
			ui.Text(c, entry.name).Padding(0, 6).SingleLine().Ellipsis("…").TextColor(k.text)
		})
		if row.Clicked() {
			if entry.dir {
				a.readTerminalTransferDir(t, target)
			} else {
				t.selected = target
			}
		}
	}).Height(245).Label("Remote directory")
	if len(t.rows) == 0 && !t.busy {
		ui.Text(c, "Empty folder").FontSize(12).TextColor(k.textMuted)
	}
}

func (a *App) runTerminalSSHTransfer(t *terminalSSHTransfer) {
	win, dir, selected := a.win, t.dir, t.selected
	t.busy, t.copying, t.open = true, true, false
	action := "Download"
	if t.local != "" {
		action = "Upload"
	}
	previous := t.pane.sshFileTransfer
	progress := &fileTransferProgress{action: action}
	t.pane.sshFileTransfer = progress
	go func() {
		var dest string
		var err error
		if t.local != "" {
			if uploader, ok := t.fs.(remoteUploadFS); ok {
				dest, err = uploadFileWithProgress(uploader, dir, t.local, progress)
			} else {
				err = fmt.Errorf("SFTP session does not support uploads")
			}
		} else {
			name := path.Base(selected)
			if !filepath.IsLocal(name) || filepath.Base(name) != name {
				name = "download"
			}
			dest, err = mygo.Dialog.Save(mygo.SaveDialogOptions{
				Parent: win, Title: "Download " + path.Base(selected),
				DefaultPath: filepath.Join(t.localDir, name),
			})
			if err == nil && dest != "" && t.ctx.Err() == nil {
				err = copyRemoteFile(t.fs, selected, dest, progress)
			}
		}
		a.post(func() {
			progress.finished = time.Now()
			switch {
			case err != nil:
				progress.failure = err.Error()
			case t.ctx.Err() != nil:
				progress.failure = t.ctx.Err().Error()
			case dest == "":
				t.pane.sshFileTransfer = previous
				if a.fileTransferDialog == progress {
					a.fileTransferDialog = nil
				}
			default:
				progress.destination = dest
				if tree := a.fileTree; t.local == "" && tree != nil && tree.root == filepath.Dir(dest) {
					tree.next = time.Time{}
					tree.revision++
				}
			}
			if a.terminalTransfer == t {
				a.closeTerminalSSHTransfer()
			}
		})
		a.invalidate()
	}()
}
