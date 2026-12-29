package main

import (
	"context"
	"fmt"
	"time"

	"github.com/lxn/walk"
	"github.com/lxn/walk/declarative"
	"github.com/lxn/win"
	"golang.org/x/sys/windows"

	"syncvoice/internal/updates"
)

type windowsUpdateView struct {
	state    updates.Status
	status   *walk.TextLabel
	panel    *walk.Composite
	message  *walk.TextLabel
	changes  *walk.PushButton
	download *walk.PushButton
	install  *walk.PushButton
	// While installing, percent is how much has been downloaded.
	installing bool
	percent    int
	problem    string
	blocked    bool      // Remo-Stu may not write to its folder.
	told       string    // version that a balloon already announced
	automatic  bool      // the update in progress started by itself
	rolledBack bool      // the version on offer did not start on this PC
	wait       time.Time // no automatic attempt before this
}

func (d *desktop) updateWidgets() declarative.Composite {
	d.updateView.state = updates.Initial()
	return declarative.Composite{
		Layout: declarative.VBox{MarginsZero: true, Spacing: 6},
		Children: []declarative.Widget{
			declarative.TextLabel{AssignTo: &d.updateView.status},
			declarative.Composite{
				AssignTo: &d.updateView.panel,
				Layout:   declarative.VBox{MarginsZero: true, Spacing: 6},
				Children: []declarative.Widget{
					declarative.TextLabel{AssignTo: &d.updateView.message},
					declarative.Composite{
						Layout: declarative.HBox{MarginsZero: true, Spacing: 8},
						Children: []declarative.Widget{
							declarative.PushButton{AssignTo: &d.updateView.install, OnClicked: d.installUpdate},
							declarative.PushButton{AssignTo: &d.updateView.changes, OnClicked: func() { d.openUpdateURL(d.updateView.state.ReleaseURL) }},
							declarative.PushButton{AssignTo: &d.updateView.download, OnClicked: func() { d.openUpdateURL(d.updateView.state.DownloadURL) }},
						},
					},
				},
			},
		},
	}
}

const (
	updateInterval = time.Hour
	updateRetry    = time.Hour
	// How often a version on offer looks for a quiet moment.
	updateQuiet = time.Minute
)

// updateDue uses the clock on the wall, because timers stand still while the PC
// sleeps.
func updateDue(now, last time.Time, state updates.State) bool {
	age := now.Round(0).Sub(last.Round(0))
	if state == updates.Unavailable {
		return age >= updateRetry || age < 0
	}
	return state != updates.Development && (age >= updateInterval || age < 0)
}

// checkForUpdates looks at launch and then once an hour.
func (d *desktop) checkForUpdates(ctx context.Context) {
	d.tray.MessageClicked().Attach(func() {
		d.openStudioPage("settings")
	})
	beta := make(chan bool, 1)
	beta <- d.options.Beta
	go func() {
		ticker := time.NewTicker(updateQuiet)
		defer ticker.Stop()
		var last time.Time
		var state updates.State
		for {
			if state == "" || updateDue(time.Now(), last, state) {
				if state != "" {
					d.onUI(func() { beta <- d.options.Beta })
				}
				select {
				case <-ctx.Done():
					return
				case channel := <-beta:
					found := updates.Check(ctx, channel)
					if ctx.Err() != nil {
						return
					}
					state, last = found.State, time.Now()
					d.onUI(func() { d.foundUpdate(found, channel) })
				}
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				d.onUI(d.autoUpdate)
			}
		}
	}()
}

// quiet reports that a restart interrupts nobody. A remembered phone that only
// shows the Board reconnects by itself.
func (d *desktop) quiet() bool {
	hwnd := d.window.Handle()
	if win.IsWindowVisible(hwnd) && win.GetForegroundWindow() == hwnd {
		return false
	}
	if d.server == nil {
		return true
	}
	return !d.server.MovingFiles() && !d.restartInterruptsPhone()
}

// installsAlone reports that the version on offer needs no button. The ad
// filter asks for administrator rights at every start, so somebody must be there.
func (d *desktop) installsAlone() bool {
	return d.updateView.automaticOffer(d.options.AskUpdate, d.options.FailedUpdate) && !d.dnsFilter.State().Automatic
}

func (v *windowsUpdateView) automaticOffer(ask bool, failed string) bool {
	return !ask && !v.installing && !v.blocked && v.state.Package != nil && v.state.Package.Tag != failed
}

// autoUpdate installs the version on offer as soon as that disturbs nobody.
func (d *desktop) autoUpdate() {
	if !time.Now().Before(d.updateView.wait) && d.installsAlone() && d.quiet() {
		d.updateView.wait = time.Now().Add(updateRetry)
		d.updateView.automatic = true
		d.startUpdate()
	}
}

func (d *desktop) foundUpdate(found updates.Status, beta bool) {
	view := &d.updateView
	d.logger().Info("update check", "state", found.State)
	if view.installing || beta != d.options.Beta ||
		// A known version stays on offer while GitHub does not answer.
		found.State == updates.Unavailable && view.state.State == updates.Available {
		return
	}
	view.state = found
	d.renderUpdate()
	if found.State != updates.Available || view.told == found.LatestVersion {
		return
	}
	view.told = found.LatestVersion
	if view.rolledBack && view.state.Package != nil {
		view.rolledBack = false
		d.options.FailedUpdate = view.state.Package.Tag
		d.savePreferences()
	}
	if d.installsAlone() {
		return // It installs by itself. The sidebar shows it until then.
	}
	// The sidebar still shows the version if Windows suppresses the balloon.
	_ = d.tray.ShowInfo("Remo-Stu", fmt.Sprintf(d.text(
		"Đã có Remo-Stu %s. Mở Remo-Stu để cập nhật.",
		"Remo-Stu %s is available. Open Remo-Stu to update."), found.LatestVersion))
}

func (d *desktop) checkUpdatesNow() {
	s, o := &d.studio, &d.dashboard.overview
	if s.checking || d.updateView.installing || o.ctx == nil || d.updateView.state.State == updates.Checking {
		return
	}
	s.checking = true
	beta := d.options.Beta
	go func() {
		status := updates.Check(o.ctx, beta)
		d.onUI(func() {
			s.checking = false
			if d.updateView.installing {
				return
			}
			d.updateView.state, d.updateView.problem = status, ""
			d.renderUpdate()
			s.refresh()
			if beta != d.options.Beta {
				d.checkUpdatesNow() // The channel changed while GitHub answered.
			}
		})
	}()
}

func (d *desktop) renderUpdate() {
	view := &d.updateView
	version := "Remo-Stu " + view.state.CurrentVersion
	var status string
	switch view.state.State {
	case updates.Checking:
		status = version + d.text(" · Đang kiểm tra phiên bản…", " · Checking for updates…")
	case updates.Current:
		status = version + d.text(" · Chưa có bản cập nhật mới.", " · No newer update available.")
	case updates.Unavailable:
		status = version + d.text(" · Chưa kiểm tra được bản mới. Sẽ thử lại sau.",
			" · Could not check for updates. Will try again later.")
	case updates.Development:
		status = d.text("Remo-Stu · Bản phát triển", "Remo-Stu · Development build")
	case updates.Available:
		status = d.text("Đang dùng ", "Running ") + version + "."
	}
	view.status.SetText(status)
	view.panel.SetVisible(view.state.State == updates.Available)
	view.message.SetText(d.updateMessage())
	view.install.SetText(d.text("Cập nhật ngay", "Update now"))
	view.install.SetVisible(view.state.Package != nil)
	view.install.SetEnabled(!view.installing)
	view.download.SetEnabled(!view.installing)
	view.changes.SetText(d.text("Xem thay đổi", "View changes"))
	view.download.SetText(d.text("Tải cập nhật", "Download update"))
	d.studio.refresh()
}

// updateMessage describes the version on offer and how far the update is.
func (d *desktop) updateMessage() string {
	view := &d.updateView
	switch {
	case view.installing && view.percent == 100:
		return fmt.Sprintf(d.text("Đang cập nhật lên %s. Remo-Stu sẽ tự mở lại sau vài giây.",
			"Updating to %s. Remo-Stu opens again in a few seconds."), view.state.LatestVersion)
	case view.installing:
		return fmt.Sprintf(d.text("Đang tải %s… %d%%", "Downloading %s… %d%%"), view.state.LatestVersion, view.percent)
	case view.problem != "":
		return view.problem
	case d.installsAlone():
		return fmt.Sprintf(d.text("Có phiên bản %s. Remo-Stu tự cài khi bạn không dùng, rồi tự mở lại.",
			"Version %s is available. Remo-Stu installs it when you are not using it, then opens again."), view.state.LatestVersion)
	case view.state.Package != nil:
		return fmt.Sprintf(d.text("Có phiên bản %s. Remo-Stu sẽ tự mở lại sau khi cập nhật.",
			"Version %s is available. Remo-Stu opens again after the update."), view.state.LatestVersion)
	}
	return fmt.Sprintf(d.text("Có phiên bản %s. Tải bản mới rồi thoát Remo-Stu để thay bản cũ.",
		"Version %s is available. Download it, then quit Remo-Stu to replace the old version."), view.state.LatestVersion)
}

func (d *desktop) openUpdateURL(address string) {
	if d.updateView.state.State != updates.Available || address == "" {
		return
	}
	err := windows.ShellExecute(windows.Handle(d.window.Handle()), windows.StringToUTF16Ptr("open"),
		windows.StringToUTF16Ptr(address), nil, nil, win.SW_SHOWNORMAL)
	if err != nil {
		walk.MsgBox(d.window, "Remo-Stu", d.text("Không mở được trình duyệt. Hãy tải bản mới tại github.com/StuDuu12/Remo-Stu/releases.",
			"Could not open your browser. Download the update at github.com/StuDuu12/Remo-Stu/releases."), walk.MsgBoxOK|walk.MsgBoxIconError)
	}
}
