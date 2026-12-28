package app

import (
	"fmt"
	"io"
	"math"
	"os"
	"path"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type remoteTreeUpload struct {
	dir, localPath string
}

func (a *App) uploadRemoteTreeFiles(s *sftpSession, dir string) {
	if a.win == nil || s.fs == nil || s.uploadPicking {
		return
	}
	win := a.win
	connection := s.watchCtx
	s.uploadPicking = true
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: win, Title: "Upload to " + dir, Multiple: true})
		a.onUI(func() {
			s.uploadPicking = false
			if s.closed || s.fs == nil || (connection != nil && connection.Err() != nil) {
				return
			}
			if err != nil {
				a.err = "Upload failed: " + err.Error()
				return
			}
			if len(paths) > 0 {
				a.queueRemoteTreeUploads(s, dir, paths)
			}
		})
	}()
}

func (a *App) queueRemoteTreeUploads(s *sftpSession, dir string, paths []string) {
	for _, localPath := range paths {
		s.uploadQueue = append(s.uploadQueue, remoteTreeUpload{dir, localPath})
	}
	if s.transferring {
		s.transfer.queued = len(s.uploadQueue)
	}
	a.startRemoteTreeUpload(s)
}

func (a *App) startRemoteTreeUpload(s *sftpSession) {
	if s.closed || s.fs == nil || s.transferring || len(s.uploadQueue) == 0 {
		return
	}
	job := s.uploadQueue[0]
	s.uploadQueue[0] = remoteTreeUpload{}
	s.uploadQueue = s.uploadQueue[1:]
	a.runRemoteTreeTransfer(s, "Upload", job.dir, func(fs remoteFS, progress *fileTransferProgress) (string, error) {
		uploader, ok := fs.(remoteUploadFS)
		if !ok {
			return "", fmt.Errorf("SFTP session does not support uploads")
		}
		return uploadFileWithProgress(uploader, job.dir, job.localPath, progress)
	})
}

func (a *App) downloadRemoteTreeFile(s *sftpSession, remotePath string) {
	win := a.win
	if win == nil {
		return
	}
	a.runRemoteTreeTransfer(s, "Download", "", func(fs remoteFS, progress *fileTransferProgress) (string, error) {
		dest, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent: win, Title: "Download " + path.Base(remotePath), DefaultPath: path.Base(remotePath),
		})
		if err != nil || dest == "" {
			return "", err
		}
		return dest, copyRemoteFile(fs, remotePath, dest, progress)
	})
}

func (a *App) runRemoteTreeTransfer(s *sftpSession, action, uploadDir string, transfer func(remoteFS, *fileTransferProgress) (string, error)) {
	if s.closed || s.fs == nil || s.transferring {
		return
	}
	fs := s.fs
	s.transferring = true
	progress := &fileTransferProgress{action: action, queued: len(s.uploadQueue)}
	if a.fileTransferDialog != nil && a.fileTransferDialog == s.transfer {
		a.fileTransferDialog = progress
	}
	s.transfer = progress
	go func() {
		dest, err := transfer(fs, progress)
		a.onUI(func() {
			s.transferring = false
			progress.queued = 0
			progress.finished = time.Now()
			defer a.startRemoteTreeUpload(s)
			if err != nil {
				progress.failure = err.Error()
				if !s.closed {
					a.err = action + " failed: " + err.Error()
				}
				return
			}
			if dest == "" {
				s.transfer = nil
				if a.fileTransferDialog == progress {
					a.fileTransferDialog = nil
				}
				return
			}
			progress.destination = dest
			if tree := a.remoteTree; uploadDir != "" && tree != nil && tree.session == s &&
				(tree.root == uploadDir || tree.expanded[uploadDir]) {
				tree.reload()
			}
		})
	}()
}

func uploadFileWithProgress(uploader remoteUploadFS, dir, localPath string, progress *fileTransferProgress) (string, error) {
	total := int64(-1)
	if info, err := os.Stat(localPath); err == nil && info.Mode().IsRegular() {
		total = info.Size()
	}
	progress.details.Store(&fileTransferDetails{localPath, dir, total, time.Now()})
	return uploadLocalPath(progressUploadFS{uploader, progress}, dir, localPath)
}

func copyRemoteFile(fs remoteFS, remotePath, dest string, progress *fileTransferProgress) error {
	total := int64(-1)
	if statter, ok := fs.(interface {
		Stat(string) (os.FileInfo, error)
	}); ok {
		if info, err := statter.Stat(remotePath); err == nil && info.Mode().IsRegular() {
			total = info.Size()
		}
	}
	progress.details.Store(&fileTransferDetails{remotePath, dest, total, time.Now()})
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
	_, copyErr := io.Copy(transferWriter{file, progress}, src)
	closeErr := file.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp, dest)
}

// fileTransferProgress keeps worker updates atomic and dialog state on the UI thread.
type fileTransferProgress struct {
	action         string
	details        atomic.Pointer[fileTransferDetails]
	bytes          atomic.Int64
	queued         int
	finished       time.Time
	destination    string
	failure        string
	sampledAt      time.Time
	sampledBytes   int64
	bytesPerSecond float64
}

type fileTransferDetails struct {
	source, destination string
	total               int64
	started             time.Time
}

type transferWriter struct {
	io.Writer
	progress *fileTransferProgress
}

func (w transferWriter) Write(data []byte) (int, error) {
	n, err := w.Writer.Write(data)
	w.progress.bytes.Add(int64(n))
	return n, err
}

type progressUploadFS struct {
	remoteUploadFS
	progress *fileTransferProgress
}

type progressUploadFile struct {
	io.WriteCloser
	progress *fileTransferProgress
}

func (f progressUploadFile) ReadFrom(r io.Reader) (int64, error) {
	return copyUpload(f.WriteCloser, transferReader{r, f.progress})
}

type transferReader struct {
	io.Reader
	progress *fileTransferProgress
}

func (r transferReader) Read(data []byte) (int, error) {
	n, err := r.Reader.Read(data)
	r.progress.bytes.Add(int64(n))
	return n, err
}

func (f progressUploadFS) CreateUpload(name string) (io.WriteCloser, error) {
	file, err := f.remoteUploadFS.CreateUpload(name)
	if err != nil {
		return nil, err
	}
	return progressUploadFile{file, f.progress}, nil
}

func (t *fileTransferProgress) status() (string, float64) {
	switch {
	case t.failure != "":
		return t.action + " failed", -1
	case !t.finished.IsZero():
		return t.action + " complete", 100
	case t.details.Load() == nil:
		return t.action + " - Preparing...", -1
	}
	if details := t.details.Load(); details.total > 0 {
		percent := math.Min(99, 100*float64(t.bytes.Load())/float64(details.total))
		return fmt.Sprintf("%s - %d%%", t.action, int(percent)), percent
	}
	return fmt.Sprintf("%s - %d bytes", t.action, t.bytes.Load()), -1
}

// sampleRate measures bytes written over the last sampling interval.
func (t *fileTransferProgress) sampleRate(now time.Time) {
	details := t.details.Load()
	if details == nil || !t.finished.IsZero() {
		return
	}
	if t.sampledAt.IsZero() {
		t.sampledAt = details.started
	}
	interval := now.Sub(t.sampledAt)
	if interval < time.Second {
		return
	}
	written := t.bytes.Load()
	t.bytesPerSecond = float64(written-t.sampledBytes) / interval.Seconds()
	t.sampledAt, t.sampledBytes = now, written
}

func transferRateLabel(rate float64) string {
	switch {
	case rate >= 1024*1024:
		return fmt.Sprintf("%.1f MiB/s", rate/(1024*1024))
	case rate >= 1024:
		return fmt.Sprintf("%.1f KiB/s", rate/1024)
	default:
		return fmt.Sprintf("%.0f B/s", rate)
	}
}

func (a *App) transferProgressFooter(c *ui.Context, k *colors, t *fileTransferProgress) {
	if t == nil {
		return
	}
	status, percent := t.status()
	if t.finished.IsZero() {
		t.sampleRate(time.Now())
		c.After(150 * time.Millisecond)
	}
	row := ui.Row(c.Key("sftp-transfer-progress")).Height(30).Shrink(0).Padding(0, 10).
		Gap(6).AlignItems(ui.Center).Label("Transfer Progress").Tooltip("Show transfer details")
	if row.Hovered() {
		row.Background(k.hover)
	}
	if row.Clicked() {
		a.fileTransferDialog = t
		a.fileTransferOpen = true
	}
	row.Children(func() {
		if percent < 0 && t.finished.IsZero() {
			ui.Spinner(c).Size(12, 12)
		}
		ui.Text(c, status).FontSize(12).TextColor(k.text).SingleLine().Ellipsis("...").MinWidth(0)
		if t.queued > 0 {
			ui.Text(c, fmt.Sprintf("%d queued", t.queued)).FontSize(12).TextColor(k.textMuted).Shrink(0)
		}
	})
	if percent >= 0 {
		ui.Box(c).Height(3).Shrink(0).Background(k.panelBorder).Children(func() {
			ui.Box(c).Height(3).WidthPercent(float32(percent)).Background(k.textMuted)
		})
	}
}

func (a *App) transferProgressDialog(c *ui.Context, k *colors) {
	t := a.fileTransferDialog
	if t == nil || !a.fileTransferOpen {
		a.fileTransferDialog = nil
		a.fileTransferOpen = false
		return
	}
	ui.DialogBase(c, &a.fileTransferOpen, func(backdrop, panel ui.Element) {
		backdrop.Background(k.backdrop)
		panel.Width(490).MaxWidthPercent(90).Padding(18).Gap(10).Radius(14).
			Background(k.panel).Border(1, k.panelBorder).Shadow(0, 18, 44, -6, k.shadowFocused)
		status, _ := t.status()
		ui.Text(c, status).FontSize(17).FontWeight(700).TextColor(k.text)
		if t.queued > 0 {
			ui.Text(c, fmt.Sprintf("%d uploads queued", t.queued)).FontSize(13).TextColor(k.textMuted)
		}
		if details := t.details.Load(); details != nil {
			destination := details.destination
			if t.destination != "" {
				destination = t.destination
			}
			active := t.finished.IsZero()
			end := t.finished
			if active {
				end = time.Now()
			}
			count := fmt.Sprintf("%d bytes transferred", t.bytes.Load())
			if details.total >= 0 {
				count = fmt.Sprintf("%d of %d bytes transferred", t.bytes.Load(), details.total)
			}
			for _, line := range []string{"From: " + details.source, "To: " + destination,
				count, "Elapsed: " + end.Sub(details.started).Round(time.Second).String()} {
				ui.Text(c, line).FontSize(13).TextColor(k.textMuted)
			}
			if active {
				t.sampleRate(end)
				speed, remaining := "Measuring...", "Unavailable"
				if t.sampledAt.After(details.started) {
					speed = transferRateLabel(t.bytesPerSecond)
				}
				bytesLeft := details.total - t.bytes.Load()
				if details.total >= 0 && bytesLeft <= 0 {
					remaining = "Finishing..."
				} else if details.total > 0 && t.bytesPerSecond > 0 {
					seconds := math.Ceil(float64(bytesLeft) / t.bytesPerSecond)
					if seconds < float64(math.MaxInt64/int64(time.Second)) {
						remaining = (time.Duration(seconds) * time.Second).String()
					}
				}
				ui.Text(c, "Speed: "+speed).FontSize(13).TextColor(k.textMuted)
				ui.Text(c, "Estimated time remaining: "+remaining).FontSize(13).TextColor(k.textMuted)
			}
		}
		if t.failure != "" {
			ui.Text(c, t.failure).FontSize(13).TextColor(k.attention)
		}
		if ui.Button(c, "Close").Clicked() {
			a.fileTransferOpen = false
		}
	})
	if t.finished.IsZero() {
		c.After(150 * time.Millisecond)
	}
}
