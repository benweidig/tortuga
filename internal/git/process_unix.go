//go:build unix

package git

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// detach runs cmd in its own session. Without a terminal, git and ssh fail
// instead of waiting for a password behind the table. Ctrl-C reaches only
// tortuga, which then stops the command itself.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Cancel = func() error {
		// The negative pid includes children such as ssh and hooks.
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
}
