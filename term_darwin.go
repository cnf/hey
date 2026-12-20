//go:build darwin

package main

import (
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

// enterRaw puts a terminal into raw mode so bracketed-paste markers (sent by
// the terminal when the user pastes, possibly several lines) reach us instead
// of being interpreted as line ends. It returns a function that restores the
// terminal.
func enterRaw(f *os.File) (restore func(), err error) {
	var old syscall.Termios
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), syscall.TIOCGETA, uintptr(unsafe.Pointer(&old))); e != 0 {
		return nil, fmt.Errorf("reading terminal mode: %w", e)
	}
	raw := old
	raw.Iflag &^= syscall.ICRNL | syscall.INLCR | syscall.IGNCR | syscall.IXON
	raw.Lflag &^= syscall.ICANON | syscall.ECHO | syscall.ISIG | syscall.IEXTEN
	raw.Cc[syscall.VMIN] = 1
	raw.Cc[syscall.VTIME] = 0
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), syscall.TIOCSETA, uintptr(unsafe.Pointer(&raw))); e != 0 {
		return nil, fmt.Errorf("setting raw terminal mode: %w", e)
	}
	return func() {
		_, _, _ = syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), syscall.TIOCSETA, uintptr(unsafe.Pointer(&old)))
	}, nil
}
