//go:build windows

package process

import "os/exec"

func SetProcessGroup(cmd *exec.Cmd) {}
