//go:build unix

package testutil

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"syscall"
	"time"
)

// ReservePort binds addr (an IPv4 host:port) with a socket that does not listen: a connect to it is
// refused, like to a closed port, and no other socket can bind the port. release closes the socket.
func ReservePort(addr string) (release func(), err error) {
	ap, err := netip.ParseAddrPort(addr)
	if err != nil || !ap.Addr().Is4() {
		return nil, fmt.Errorf("reserve %q: not an IPv4 address", addr)
	}
	fd, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_STREAM, 0)
	if err != nil {
		return nil, err
	}
	syscall.CloseOnExec(fd)
	// SO_REUSEADDR lets the bind succeed while connections of the closed listener are in TIME_WAIT.
	if err := syscall.SetsockoptInt(fd, syscall.SOL_SOCKET, syscall.SO_REUSEADDR, 1); err != nil {
		_ = syscall.Close(fd)
		return nil, err
	}
	sa := &syscall.SockaddrInet4{Port: int(ap.Port()), Addr: ap.Addr().As4()}
	// A process that is being started holds a copy of the closed listener until its exec: wait for it.
	err = syscall.Bind(fd, sa)
	for deadline := time.Now().Add(2 * time.Second); errors.Is(err, syscall.EADDRINUSE) && time.Now().Before(deadline); {
		time.Sleep(time.Millisecond)
		err = syscall.Bind(fd, sa)
	}
	if err != nil {
		_ = syscall.Close(fd)
		return nil, &net.OpError{Op: "bind", Net: "tcp", Err: err}
	}
	// Other sockets that set SO_REUSEADDR could share a bound socket that has it: drop it now.
	_ = syscall.SetsockoptInt(fd, syscall.SOL_SOCKET, syscall.SO_REUSEADDR, 0)
	return func() { _ = syscall.Close(fd) }, nil
}
