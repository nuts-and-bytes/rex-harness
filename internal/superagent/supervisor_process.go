package superagent

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/nuts-and-bytes/rex-harness/internal/rexctl"
)

type SupervisorConnection struct {
	PID       int       `json:"pid"`
	Connected bool      `json:"connected"`
	CheckedAt time.Time `json:"checked_at"`
	Error     string    `json:"error,omitempty"`
}

func supervisorConnectionPath() string {
	return filepath.Join(filepath.Dir(DefaultSupervisorPIDPath()), "supervisor.connection.json")
}

func ReadSupervisorConnection(pid int) (SupervisorConnection, bool) {
	var status SupervisorConnection
	data, err := os.ReadFile(supervisorConnectionPath())
	if err != nil || json.Unmarshal(data, &status) != nil || status.PID != pid {
		return SupervisorConnection{}, false
	}
	return status, true
}

func writeSupervisorConnection(probeError string) error {
	status := SupervisorConnection{PID: os.Getpid(), CheckedAt: time.Now(), Connected: probeError == "", Error: probeError}
	data, err := json.Marshal(status)
	if err != nil {
		return err
	}
	return atomicWriteFile(supervisorConnectionPath(), data, 0o600)
}

// A supervisor owns its PID and connection files for the duration of this lock.
func claimSupervisor() (func(), error) {
	path := DefaultSupervisorPIDPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	lock, err := os.OpenFile(path+".run.lock", os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = lock.Close()
		return nil, fmt.Errorf("supervisor already owns runtime: %w", err)
	}
	if _, alive := IsSupervisorRunning(); alive {
		_ = lock.Close()
		return nil, fmt.Errorf("a supervisor is already registered")
	}
	if err := atomicWriteFile(path, []byte(strconv.Itoa(os.Getpid())), 0o644); err != nil {
		_ = lock.Close()
		return nil, err
	}
	return func() {
		_ = os.Remove(supervisorConnectionPath())
		_ = os.Remove(path)
		_ = lock.Close()
	}, nil
}

func IsSupervisorRunning() (int, bool) {
	data, err := os.ReadFile(DefaultSupervisorPIDPath())
	if err != nil {
		return 0, false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || pid <= 0 {
		return 0, false
	}
	err = syscall.Kill(pid, 0)
	return pid, err == nil || err == syscall.EPERM
}

func StopSupervisor() bool {
	stopped := false
	_ = withFileLock(DefaultSupervisorPIDPath()+".start.lock", func() error {
		pid, alive := IsSupervisorRunning()
		if !alive {
			return nil
		}
		if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
			return err
		}
		for deadline := time.Now().Add(4 * time.Second); time.Now().Before(deadline); {
			current, alive := IsSupervisorRunning()
			if !alive || current != pid {
				stopped = true
				return nil
			}
			time.Sleep(50 * time.Millisecond)
		}
		return fmt.Errorf("supervisor pid=%d is still exiting", pid)
	})
	return stopped
}

// Starting from a restricted Worker would pass that restriction to a detached child.
// Check both the caller and the child before reporting the supervisor as ready.
func StartSupervisorDaemon(exePath string) (pid int, started bool, err error) {
	err = withFileLock(DefaultSupervisorPIDPath()+".start.lock", func() error {
		if current, alive := IsSupervisorRunning(); alive {
			pid = current
			status, ok := ReadSupervisorConnection(pid)
			if ok && status.Connected {
				return nil
			}
			return fmt.Errorf("supervisor pid=%d has no verified Rex connection %s", pid, status.Error)
		}
		if err := rexctl.New().CheckConnection(); err != nil {
			return fmt.Errorf("this launch context cannot reach Rex: %w", err)
		}
		if exePath == "" {
			var err error
			exePath, err = os.Executable()
			if err != nil {
				return err
			}
		}
		logPath := filepath.Join(filepath.Dir(DefaultSupervisorPIDPath()), "supervisor.log")
		logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
		if err != nil {
			return err
		}
		defer logFile.Close()

		cmd := exec.Command(exePath, "sa", "supervisor", "run")
		cmd.Stdout, cmd.Stderr = logFile, logFile
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		if err := cmd.Start(); err != nil {
			return err
		}
		pid = cmd.Process.Pid
		exited := make(chan error, 1)
		go func() { exited <- cmd.Wait() }()
		timeout := time.NewTimer(8 * time.Second)
		defer timeout.Stop()
		ticker := time.NewTicker(50 * time.Millisecond)
		defer ticker.Stop()

		for {
			if status, ok := ReadSupervisorConnection(pid); ok {
				if status.Connected {
					started = true
					return nil
				}
				_ = cmd.Process.Signal(syscall.SIGTERM)
				return fmt.Errorf("new supervisor could not reach Rex: %s", status.Error)
			}
			select {
			case err := <-exited:
				return fmt.Errorf("supervisor exited before verifying Rex (%v), see %s", err, logPath)
			case <-timeout.C:
				_ = cmd.Process.Signal(syscall.SIGTERM)
				return fmt.Errorf("timed out verifying the new supervisor's Rex connection, see %s", logPath)
			case <-ticker.C:
			}
		}
	})
	return pid, started, err
}
