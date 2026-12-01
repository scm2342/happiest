//go:build linux

package login

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"unsafe"
)

func ioctl(fd, req, arg uintptr) error {
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, req, arg); e != 0 {
		return e
	}
	return nil
}

// startInPTY starts cmd with a new pseudo-terminal as its terminal (stdin, stdout, stderr). It returns the master
// side. The terminal is wide, so that a long token is not wrapped over lines.
func startInPTY(cmd *exec.Cmd, cols uint16) (*os.File, error) {
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		return nil, err
	}
	var unlock int32
	if err := ioctl(master.Fd(), syscall.TIOCSPTLCK, uintptr(unsafe.Pointer(&unlock))); err != nil {
		master.Close()
		return nil, fmt.Errorf("unlock pty: %w", err)
	}
	var n uint32
	if err := ioctl(master.Fd(), syscall.TIOCGPTN, uintptr(unsafe.Pointer(&n))); err != nil {
		master.Close()
		return nil, fmt.Errorf("pty number: %w", err)
	}
	ws := struct{ rows, cols, x, y uint16 }{rows: 40, cols: cols}
	_ = ioctl(master.Fd(), syscall.TIOCSWINSZ, uintptr(unsafe.Pointer(&ws)))
	slave, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		master.Close()
		return nil, err
	}
	defer slave.Close()
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	if err := cmd.Start(); err != nil {
		master.Close()
		return nil, err
	}
	return master, nil
}

// makeRaw puts the terminal of fd into raw mode (as cfmakeraw) and returns a function that restores it. It does
// nothing when fd is not a terminal.
func makeRaw(fd uintptr) func() {
	var old syscall.Termios
	if ioctl(fd, syscall.TCGETS, uintptr(unsafe.Pointer(&old))) != nil {
		return func() {}
	}
	raw := old
	raw.Iflag &^= syscall.IGNBRK | syscall.BRKINT | syscall.PARMRK | syscall.ISTRIP | syscall.INLCR | syscall.IGNCR |
		syscall.ICRNL | syscall.IXON
	raw.Oflag &^= syscall.OPOST
	raw.Lflag &^= syscall.ECHO | syscall.ECHONL | syscall.ICANON | syscall.ISIG | syscall.IEXTEN
	raw.Cflag &^= syscall.CSIZE | syscall.PARENB
	raw.Cflag |= syscall.CS8
	raw.Cc[syscall.VMIN], raw.Cc[syscall.VTIME] = 1, 0
	_ = ioctl(fd, syscall.TCSETS, uintptr(unsafe.Pointer(&raw)))
	return func() { _ = ioctl(fd, syscall.TCSETS, uintptr(unsafe.Pointer(&old))) }
}

// noEcho switches off the echo of the terminal of fd and returns a function that restores it.
func noEcho(fd uintptr) func() {
	var old syscall.Termios
	if ioctl(fd, syscall.TCGETS, uintptr(unsafe.Pointer(&old))) != nil {
		return func() {}
	}
	t := old
	t.Lflag &^= syscall.ECHO
	_ = ioctl(fd, syscall.TCSETS, uintptr(unsafe.Pointer(&t)))
	return func() { _ = ioctl(fd, syscall.TCSETS, uintptr(unsafe.Pointer(&old))) }
}
