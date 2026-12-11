package proc

import (
	"os/exec"
	"syscall"
)

// setParentDeathSignal 让子进程在 easyeye-server 意外退出时被内核结束，不会残留下来占着端口（docs/08 §9）。
func setParentDeathSignal(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
}

func bindToParent(*exec.Cmd) {}
