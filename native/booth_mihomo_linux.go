package main

import (
	"os/exec"
	"syscall"
)

func protectMihomoChild(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
}
