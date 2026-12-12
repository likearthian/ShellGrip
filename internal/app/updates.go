package app

import (
	"context"
	"errors"
	"time"

	"github.com/egoist/mygo"
)

type updateState struct {
	ctx        context.Context
	cancel     context.CancelFunc
	timer      *time.Timer
	busy       bool
	installing bool
	ready      bool
	restarting bool
}

func (a *App) startUpdateChecks() {
	ctx, cancel := context.WithCancel(context.Background())
	a.updates = updateState{ctx: ctx, cancel: cancel}
	if !mygo.IsDev() {
		a.scheduleUpdateCheck(10 * time.Second)
	}
}

func (a *App) stopUpdateChecks() {
	if a.updates.cancel != nil {
		a.updates.cancel()
	}
	if a.updates.timer != nil {
		a.updates.timer.Stop()
	}
}

func (a *App) scheduleUpdateCheck(delay time.Duration) {
	state := &a.updates
	if state.timer != nil {
		state.timer.Stop()
	}
	ctx := state.ctx
	state.timer = time.AfterFunc(delay, func() {
		mygo.RunOnMain(func() {
			if ctx.Err() == nil {
				a.checkForUpdates(false)
			}
		})
	})
}

func (a *App) checkForUpdates(manual bool) {
	state := &a.updates
	if a.win == nil || state.ctx == nil || state.ctx.Err() != nil || a.exiting.Load() {
		return
	}
	if state.busy {
		if manual {
			a.updateMessage("An update check or installation is already in progress.", "")
		} else {
			a.scheduleUpdateCheck(10 * time.Minute)
		}
		return
	}
	if state.ready {
		if manual {
			a.confirmUpdateRestart()
		}
		return
	}
	state.busy = true
	ctx, win := state.ctx, a.win
	go func() {
		check, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		update, err := mygo.Updater.Check(check)
		win.Update(func() {
			if ctx.Err() != nil || a.exiting.Load() {
				return
			}
			state.busy = false
			if !errors.Is(err, mygo.ErrUpdatesDisabled) {
				a.scheduleUpdateCheck(24 * time.Hour)
			}
			switch {
			case err == nil && update != nil:
				a.offerUpdate(update)
			case !manual:
			case errors.Is(err, mygo.ErrUpdatesDisabled):
				a.updateMessage("Updates are unavailable for this installation.", "Use an updater-enabled ShellGrip release installed in a writable location.")
			case err != nil:
				a.updateMessage("Could not check for updates.", err.Error())
			default:
				a.updateMessage("ShellGrip is up to date.", "")
			}
		})
	}()
}

func (a *App) offerUpdate(update *mygo.Update) {
	state := &a.updates
	state.busy = true
	answer, err := mygo.Dialog.Message(mygo.MessageOptions{
		Parent: a.win, Title: "ShellGrip Updates", Message: "Version " + update.Version + " is available.",
		Detail: update.Notes, Buttons: []string{"Later", "Install Update"},
	})
	if err != nil || answer.Button != 1 || state.ctx.Err() != nil || a.exiting.Load() {
		state.busy = false
		return
	}
	state.installing = true
	ctx, win := state.ctx, a.win
	go func() {
		install, cancel := context.WithTimeout(ctx, 10*time.Minute)
		defer cancel()
		err := update.Install(install, nil)
		win.Update(func() {
			if ctx.Err() != nil || a.exiting.Load() {
				return
			}
			state.busy, state.installing = false, false
			if err != nil {
				a.updateMessage("Could not install the update.", err.Error())
				return
			}
			state.ready = true
			a.confirmUpdateRestart()
		})
	}()
}

func (a *App) confirmUpdateRestart() {
	if summary := a.workSummary(); summary != "" {
		a.updateMessage("The update is ready.", summary+" Finish your work, then choose Restart to Update in the command palette.")
		return
	}
	answer, err := mygo.Dialog.Message(mygo.MessageOptions{
		Parent: a.win, Title: "ShellGrip Updates", Message: "Restart ShellGrip to finish updating?",
		Detail:  "Restarting closes your shells and restores the saved layout with new shells.",
		Buttons: []string{"Later", "Restart Now"},
	})
	if err == nil && answer.Button == 1 && !a.exiting.Load() && !a.confirming {
		a.updates.restarting = true
		mygo.App.Relaunch()
	}
}

func (a *App) updateMessage(message, detail string) {
	_, _ = mygo.Dialog.Message(mygo.MessageOptions{
		Parent: a.win, Title: "ShellGrip Updates", Message: message, Detail: detail,
	})
}

// an install can be writing the app bundle or staging a Windows swap.
func (a *App) updateInstallInProgress() bool {
	if !a.updates.installing {
		return false
	}
	a.err = "Wait for the update to finish installing before quitting."
	a.invalidate()
	return true
}
