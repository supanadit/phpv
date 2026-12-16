//go:build windows

package repository

import "os/exec"

func SetProcessGroup(cmd *exec.Cmd) {}
