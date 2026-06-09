//go:build !unix

package process

import (
	"fmt"
	"os/exec"
)

func Configure(*exec.Cmd)       {}
func Terminate(*exec.Cmd) error { return fmt.Errorf("process groups unsupported on this platform") }
func Kill(*exec.Cmd) error      { return fmt.Errorf("process groups unsupported on this platform") }
