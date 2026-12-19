package app

import (
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"

	"github.com/egoist/mygo"
)

func (a *App) uploadRemoteTreeFile(s *sftpSession, dir string) {
	win := a.win
	a.runRemoteTreeTransfer(s, "Upload", dir, func(fs remoteFS) (string, error) {
		uploader, ok := fs.(remoteUploadFS)
		if !ok {
			return "", fmt.Errorf("SFTP session does not support uploads")
		}
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: win, Title: "Upload to " + dir})
		if err != nil || len(paths) == 0 {
			return "", err
		}
		return uploadLocalPath(uploader, dir, paths[0])
	})
}

func (a *App) downloadRemoteTreeFile(s *sftpSession, remotePath string) {
	win := a.win
	a.runRemoteTreeTransfer(s, "Download", "", func(fs remoteFS) (string, error) {
		dest, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent: win, Title: "Download " + path.Base(remotePath), DefaultPath: path.Base(remotePath),
		})
		if err != nil || dest == "" {
			return "", err
		}
		return dest, downloadRemoteFile(fs, remotePath, dest)
	})
}

func (a *App) runRemoteTreeTransfer(s *sftpSession, action, uploadDir string, transfer func(remoteFS) (string, error)) {
	if a.win == nil || s.fs == nil || s.transferring {
		return
	}
	fs := s.fs
	s.transferring = true
	s.transferStatus = action + " in progress…"
	go func() {
		dest, err := transfer(fs)
		a.onUI(func() {
			s.transferring = false
			if s.closed {
				return
			}
			s.transferStatus = ""
			if err != nil {
				a.err = action + " failed: " + err.Error()
				return
			}
			if dest == "" {
				return
			}
			s.transferStatus = action + " complete · " + dest
			if tree := a.remoteTree; uploadDir != "" && tree != nil && tree.session == s &&
				(tree.root == uploadDir || tree.expanded[uploadDir]) {
				tree.reload()
			}
		})
	}()
}

func downloadRemoteFile(fs remoteFS, remotePath, dest string) error {
	src, err := fs.Open(remotePath)
	if err != nil {
		return err
	}
	defer src.Close()
	file, err := os.CreateTemp(filepath.Dir(dest), ".shellgrip-download-")
	if err != nil {
		return err
	}
	tmp := file.Name()
	defer os.Remove(tmp)
	_, copyErr := io.Copy(file, src)
	closeErr := file.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp, dest)
}
