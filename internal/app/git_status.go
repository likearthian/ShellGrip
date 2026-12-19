package app

import (
	"time"

	"github.com/egoist/mygo/ui"
)

type gitOperationStatus struct {
	label   string
	running bool
	failed  bool
	until   time.Time
}

func (a *App) gitOperationBusy() bool {
	return a.gitOperation.running || a.gitAuth.open
}

func (a *App) finishGitOperation(label string, failed bool) {
	a.gitOperation = gitOperationStatus{label: label, failed: failed, until: time.Now().Add(5 * time.Second)}
}

func gitOperationLabels(args []string) (progress, success, failure string) {
	switch args[0] {
	case "push":
		return "Pushing changes", "Push complete", "Push failed"
	case "pull":
		return "Pulling changes", "Pull complete", "Pull failed"
	case "commit":
		return "Committing changes", "Commit created", "Commit failed"
	case "add":
		return "Staging changes", "Changes staged", "Staging failed"
	case "restore", "reset", "rm":
		return "Unstaging changes", "Changes unstaged", "Unstaging failed"
	case "switch":
		if len(args) > 1 && args[1] == "-c" {
			return "Creating branch", "Branch created", "Branch creation failed"
		}
		return "Switching branches", "Branch switched", "Branch switch failed"
	case "checkout":
		return "Checking out revision", "Checkout complete", "Checkout failed"
	default:
		return "Running Git", "Git operation complete", "Git operation failed"
	}
}

// gitOperationFeedback stays visible when the branch menu closes or the pane changes.
func (a *App) gitOperationFeedback(c *ui.Context, k *colors) {
	status := a.gitOperation
	label := status.label
	if a.gitAuth.open {
		label = "Waiting for Git credentials…"
	} else if !status.running {
		remaining := time.Until(status.until)
		if remaining <= 0 {
			return
		}
		c.After(remaining)
	}
	ui.Overlay(c, func() {
		ui.Row(c).Absolute().Top(titleH + gap).Left(gap).Right(gap).Justify(ui.Center).PassThrough().Children(func() {
			ui.Row(c).Height(30).Padding(0, 10).Gap(7).AlignItems(ui.Center).Radius(8).
				Background(k.panel).Border(1, k.panelBorder).Shadow(0, 6, 20, 0, k.shadowFocused).
				PassThrough().Children(func() {
				color := k.textMuted
				switch {
				case status.running:
					ui.Spinner(c).Size(13, 13).Label("Git in progress")
				case status.failed:
					color = k.attention
					ui.Icon(c, icon("x")).Size(13, 13).TextColor(color).Shrink(0)
				default:
					ui.Icon(c, icon("git-branch")).Size(13, 13).TextColor(color).Shrink(0)
				}
				ui.Text(c, label).FontSize(12).TextColor(color).SingleLine().Ellipsis("…").MinWidth(0)
			})
		})
	})
}
