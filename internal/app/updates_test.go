package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestUpdateRestartProtectsUnsavedPreview(t *testing.T) {
	t.Setenv("SHELLGRIP_DIR", t.TempDir())
	buffer := ui.NewTextBuffer("saved")
	edit := &previewEdit{buffer: buffer, saved: buffer.Version()}
	buffer.Set("draft")
	a := &App{
		tabs:    []*Tab{{Settings: true, preview: &filePreview{edit: edit}}},
		updates: updateState{ready: true, restarting: true},
	}
	e := &mygo.QuitEvent{}
	a.beforeQuit(e)
	if !e.DefaultPrevented() || a.exiting.Load() || a.updates.restarting || !strings.Contains(a.err, "before restarting") {
		t.Fatal("a restart with an unsaved edit must cancel the relaunch and leave the app running")
	}
}

func TestUpdateInstallProtectsAppFromQuit(t *testing.T) {
	a := &App{updates: updateState{installing: true}}
	e := &mygo.QuitEvent{}
	a.beforeQuit(e)
	if !e.DefaultPrevented() || a.exiting.Load() {
		t.Fatal("quitting could interrupt the update installation")
	}
}
