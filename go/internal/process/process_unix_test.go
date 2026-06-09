//go:build unix

package process

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestTimeoutKillsDescendantProcessGroup(t *testing.T) {
	d := t.TempDir()
	pidfile := filepath.Join(d, "pid")
	_, err := Run(context.Background(), Spec{Name: "sh", Args: []string{"-c", "trap '' TERM; sleep 30 & echo $! > '" + pidfile + "'; wait"}, Timeout: 40 * time.Millisecond, Grace: 30 * time.Millisecond, ReapTimeout: time.Second}, 100)
	if err == nil {
		t.Fatal("expected timeout")
	}
	b, e := os.ReadFile(pidfile)
	if e != nil {
		t.Fatal(e)
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if e = syscall.Kill(pid, 0); e == syscall.ESRCH {
			return
		}
		if stat, readErr := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid)); readErr == nil && strings.Contains(string(stat), ") Z ") {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("descendant %d still alive", pid)
}
