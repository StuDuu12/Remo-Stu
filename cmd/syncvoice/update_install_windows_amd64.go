package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/lxn/walk"
	"github.com/lxn/win"
	"golang.org/x/sys/windows"

	"syncvoice/internal/updates"
)

const (
	// The new version signals the event in this argument once it works.
	updatedArgument      = "--updated="
	updateFailedArgument = "--update-failed"
	// The window was closed before an automatic update, so it stays closed.
	updatedQuietArgument = "--updated-quiet="
	updateEventPrefix    = `Local\Remo-Stu-updated-`
	// A crash within this time brings the old version back.
	updateTrial   = 5 * time.Second
	updateTimeout = 2 * time.Minute
)

type launchOptions struct {
	background   bool
	updated      string // event name, set when an update just started this process
	updateFailed bool
}

func readLaunchOptions(arguments []string) launchOptions {
	if len(arguments) != 1 {
		return launchOptions{}
	}
	for _, argument := range []string{updatedArgument, updatedQuietArgument} {
		event, updated := strings.CutPrefix(arguments[0], argument)
		if updated && strings.HasPrefix(event, updateEventPrefix) {
			return launchOptions{updated: event, background: argument == updatedQuietArgument}
		}
	}
	return launchOptions{background: arguments[0] == backgroundArgument, updateFailed: arguments[0] == updateFailedArgument}
}

// installUpdate downloads and checks the new version while Remo-Stu stays in use.
func (d *desktop) installUpdate() {
	if !d.updateView.installing {
		d.updateView.automatic = false
		d.startUpdate()
	}
}

func (d *desktop) startUpdate() {
	view, o := &d.updateView, &d.dashboard.overview
	offer := view.state.Package
	if view.installing || offer == nil || o.ctx == nil {
		return
	}
	program, err := os.Executable()
	if err != nil {
		d.updateProblem(err)
		return
	}
	view.installing, view.percent, view.problem = true, 0, ""
	d.studio.feedback = ""
	d.renderUpdate()
	d.logger().Info("update download started", "version", offer.Tag)
	ctx := o.ctx
	go func() {
		next, err := offer.Prepare(ctx, program, func(percent int) {
			d.onUI(func() {
				view.percent = percent
				d.renderUpdate()
			})
		})
		if ctx.Err() != nil {
			if next != nil {
				next.Discard()
			}
			return
		}
		d.onUI(func() {
			if err != nil {
				d.updateProblem(err)
				return
			}
			// Somebody may have started to use Remo-Stu during the download.
			if view.automatic && !d.quiet() || !view.automatic && !d.confirmUpdateRestart() {
				next.Discard()
				view.installing = false
				d.renderUpdate()
				return
			}
			d.logger().Info("update ready", "version", offer.Tag, "automatic", view.automatic)
			next.Hidden = !win.IsWindowVisible(d.window.Handle())
			d.quitThen(next)
		})
	}()
}

func (d *desktop) updateProblem(err error) {
	d.logger().Warn("update failed", "error", err)
	d.updateView.installing = false
	d.updateView.problem = d.text("Chưa cập nhật được. Hãy thử lại hoặc bấm Tải cập nhật.",
		"Could not update. Try again or choose Download update.")
	d.updateView.blocked = errors.Is(err, updates.ErrFolder)
	if d.updateView.blocked {
		d.updateView.problem = d.text("Không ghi được vào thư mục chứa Remo-Stu. Hãy bấm Tải cập nhật rồi thay tệp.",
			"Remo-Stu cannot write to its folder. Choose Download update, then replace the file.")
	}
	d.studio.feedback = d.updateView.problem // The page in use may not be Settings.
	d.renderUpdate()
}

// confirmUpdateRestart asks only when the restart would interrupt something.
func (d *desktop) confirmUpdateRestart() bool {
	if d.server == nil || !d.restartInterruptsPhone() {
		return true
	}
	return walk.MsgBox(d.window, "Remo-Stu", d.text(
		"Đã tải xong bản mới. Remo-Stu sẽ đóng rồi tự mở lại, nên việc đang làm trên điện thoại sẽ dừng. Điện thoại chưa được ghi nhớ cần quét lại mã QR.\n\nCập nhật ngay?",
		"The new version is ready. Remo-Stu will close and open again, which stops what your phone is doing. A phone that is not remembered must scan the QR code again.\n\nUpdate now?"),
		walk.MsgBoxYesNo|walk.MsgBoxIconQuestion) == walk.DlgCmdYes
}

func (d *desktop) restartInterruptsPhone() bool {
	if d.server.RemoteControlActive() {
		return true
	}
	for _, device := range d.server.Devices() {
		// A phone without Remember needs a new QR code after the restart.
		if connection, ok := d.server.DeviceConnection(device.ID); ok && connection.Online && !connection.Remembered {
			return true
		}
	}
	return false
}

// afterLaunch reports the result of an update and removes the old version.
func (d *desktop) afterLaunch(ctx context.Context, launch launchOptions) {
	program, err := os.Executable()
	if err != nil {
		return
	}
	if launch.updated == "" {
		go updates.CleanUp(program)
	}
	switch {
	case launch.updateFailed:
		d.updateView.rolledBack = true
		d.logger().Error("the new version did not start; the old one is back")
		d.onUI(func() {
			walk.MsgBox(d.window, "Remo-Stu", fmt.Sprintf(d.text(
				"Bản mới chưa chạy được trên máy này. Remo-Stu đã quay về %s, mọi thiết lập vẫn như cũ.",
				"The new version does not work on this PC yet. Remo-Stu returned to %s and your settings are unchanged."), updates.Version),
				walk.MsgBoxOK|walk.MsgBoxIconWarning)
		})
	case launch.updated != "":
		go func() {
			select {
			case <-ctx.Done():
				return
			case <-time.After(updateTrial):
			}
			// Ask the window, because a frozen one is not a working version.
			d.onUI(func() {
				if err := signalUpdated(launch.updated); err != nil {
					d.logger().Warn("update event", "error", err)
				}
				d.logger().Info("update finished", "version", updates.Version)
				_ = d.tray.ShowInfo("Remo-Stu", fmt.Sprintf(d.text("Đã cập nhật lên %s.", "Updated to %s."), updates.Version))
				go func() {
					// The old version still closes, and it cannot be deleted while it runs.
					for range 60 {
						select {
						case <-ctx.Done():
							return
						case <-time.After(2 * time.Second):
						}
						if !updates.CleanUp(program) {
							return
						}
					}
				}()
			})
		}()
	}
}

func signalUpdated(name string) error {
	path, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	event, err := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, path)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(event)
	return windows.SetEvent(event)
}

// finishUpdate runs after Remo-Stu has closed everything. It puts the new
// version in place, waits until it works, and otherwise returns to this one.
func finishUpdate(next *updates.Replacement, trial time.Duration) {
	err := next.Apply()
	if err == nil {
		if err = startUpdated(startProgram(next.Program()), next.Hidden, trial); err == nil {
			return
		}
		if undo := next.Rollback(); undo != nil {
			walk.MsgBox(nil, "Remo-Stu", "Remo-Stu chưa cập nhật được. Hãy tải lại tại github.com/StuDuu12/Remo-Stu/releases. Mọi thiết lập vẫn còn.\n"+
				"The update failed. Download Remo-Stu again at github.com/StuDuu12/Remo-Stu/releases. Your settings are safe.\n\n"+
				errors.Join(err, undo).Error(), walk.MsgBoxOK|walk.MsgBoxIconError)
			return
		}
	}
	_ = startProgram(next.Program(), updateFailedArgument).Start()
}

func startProgram(program string, arguments ...string) *exec.Cmd {
	command := exec.Command(program, arguments...)
	command.Dir = filepath.Dir(program)
	return command
}

// startUpdated starts the new version and waits until it works.
func startUpdated(command *exec.Cmd, hidden bool, timeout time.Duration) error {
	name := updateEventPrefix + rand.Text()
	path, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	event, err := windows.CreateEvent(nil, 1, 0, path)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(event)
	argument := updatedArgument
	if hidden {
		argument = updatedQuietArgument
	}
	command.Args = append(command.Args, argument+name)
	if err := command.Start(); err != nil {
		return err
	}
	// The new window may come to the front, as after a normal launch.
	allowSetForegroundWindow.Call(uintptr(command.Process.Pid))
	ended := make(chan error, 1)
	go func() { ended <- command.Wait() }()
	works := make(chan struct{})
	go func() {
		if result, err := windows.WaitForSingleObject(event, uint32(timeout.Milliseconds())); err == nil && result == windows.WAIT_OBJECT_0 {
			close(works)
		}
	}()
	select {
	case <-works:
		return nil
	case err := <-ended:
		return err // Someone may also have closed the new version, which is fine.
	case <-time.After(timeout):
		return nil // It still runs, for example on a very slow PC.
	}
}
