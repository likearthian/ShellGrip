package app

import (
	"crypto/sha256"
	"net"
	"os"
	"runtime"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/pkg/sftp"
)

func TestPreviewEditorSavesAndProtectsDraft(t *testing.T) {
	registerFonts()
	name := previewFixture(t, t.TempDir(), "notes.md", []byte("# Caf\xe9\r\n"))
	p := &filePreview{path: name, content: loadPreview(name)}
	tab := &Tab{preview: p}
	a := &App{tabs: []*Tab{tab}}
	tt := ui.NewTester(a.view, 1000, 620)

	tt.Frame()
	if err := tt.Click("Edit"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if p.edit == nil {
		t.Fatal("editor did not open")
	}
	if err := tt.Click("File editor"); err != nil {
		t.Fatal(err)
	}
	mod := ui.Ctrl
	save := ui.Ctrl | ui.Shift
	if runtime.GOOS == "darwin" {
		mod, save = ui.Super, ui.Super
	}
	tt.Key(mod, ui.KeyA)
	tt.Type("# Thé\n")
	tt.Frame()
	a.closeFilePreview(tab)
	if tab.preview != p {
		t.Fatal("closing discarded an unsaved draft")
	}
	tt.Key(save, ui.KeyS)
	tt.Frame()
	waitFor(t, tt, "save to finish", func() bool { return !p.blocksClose() })
	got, err := os.ReadFile(name)
	if err != nil || string(got) != "# Th\xe9\r\n" {
		t.Fatalf("saved file = %q, err = %v", got, err)
	}
	if err := os.WriteFile(name, []byte("# External change\n"), 0600); err != nil {
		t.Fatal(err)
	}
	p.edit.buffer.Set("# Draft\n")
	a.savePreviewEdit(tab, p)
	waitFor(t, tt, "conflict error", func() bool { return strings.Contains(p.edit.err, "changed outside ShellGrip") })
	got, err = os.ReadFile(name)
	if err != nil || string(got) != "# External change\n" || p.edit.buffer.String() != "# Draft\n" {
		t.Fatalf("conflict changed the file or draft: file %q, draft %q, err %v", got, p.edit.buffer.String(), err)
	}
}

func TestPreviewEditorSavesOverSFTP(t *testing.T) {
	dir := t.TempDir()
	name := previewFixture(t, dir, "settings.txt", []byte("original"))
	serverConn, clientConn := net.Pipe()
	defer serverConn.Close()
	defer clientConn.Close()
	server, err := sftp.NewServer(serverConn, sftp.WithServerWorkingDirectory(dir))
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	go server.Serve()
	client, err := sftp.NewClientPipe(clientConn, clientConn)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	fs := sftpRemote{client}
	digest := sha256.Sum256([]byte("original"))
	if err := saveRemotePreview(fs, "settings.txt", []byte("updated"), digest); err != nil {
		t.Fatal(err)
	}
	if err := saveRemotePreview(fs, "settings.txt", []byte("stale draft"), digest); err == nil {
		t.Fatal("stale draft could overwrite a remote update")
	}
	got, err := os.ReadFile(name)
	if err != nil || string(got) != "updated" {
		t.Fatalf("remote file = %q, err = %v", got, err)
	}
}
