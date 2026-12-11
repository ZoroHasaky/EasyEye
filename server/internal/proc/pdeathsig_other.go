//go:build !linux && !windows

package proc

import "os/exec"

func setParentDeathSignal(*exec.Cmd) {}

func bindToParent(*exec.Cmd) {}
