//go:build !windows

package receiver

import "syscall"

const tcpResetError = syscall.ECONNRESET

func setReceiveBuffer(fd uintptr, size int) error {
	return syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_RCVBUF, size)
}
