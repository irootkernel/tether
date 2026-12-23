//go:build darwin

package daemon

import (
	"fmt"
	"net"
	"os"
	"syscall"
)

const (
	solLocal      = 0
	localPeerCred = 0x001
	xucredVersion = 0
)

// VerifyPeerUID enforces macOS LOCAL_PEERCRED same-UID authentication on an accepted UDS connection.
func VerifyPeerUID(conn net.Conn, expectedUID int) error {
	unixConn, ok := conn.(*net.UnixConn)
	if !ok {
		return fmt.Errorf("expected *net.UnixConn for LOCAL_PEERCRED check, got %T", conn)
	}
	rawConn, err := unixConn.SyscallConn()
	if err != nil {
		return fmt.Errorf("unix syscall conn: %w", err)
	}

	var (
		filt    *syscall.ICMPv6Filter
		sockErr error
	)
	if ctrlErr := rawConn.Control(func(fd uintptr) {
		// struct xucred starts with { cr_version uint32, cr_uid uint32, ... }; XNU soptcopyout copies the first 32 bytes.
		filt, sockErr = syscall.GetsockoptICMPv6Filter(int(fd), solLocal, localPeerCred)
	}); ctrlErr != nil {
		return fmt.Errorf("control unix fd: %w", ctrlErr)
	}
	if sockErr != nil {
		return fmt.Errorf("getsockopt LOCAL_PEERCRED: %w", sockErr)
	}
	if filt == nil || filt.Filt[0] != xucredVersion {
		return fmt.Errorf("unexpected xucred layout version")
	}
	peerUID := int(filt.Filt[1])
	if peerUID != expectedUID {
		return fmt.Errorf("peer uid %d does not match daemon uid %d", peerUID, expectedUID)
	}
	return nil
}

type uidCheckedListener struct {
	net.Listener
	expectedUID int
}

func wrapPeerCredListener(ln net.Listener) net.Listener {
	return &uidCheckedListener{
		Listener:    ln,
		expectedUID: os.Geteuid(),
	}
}

func (l *uidCheckedListener) Accept() (net.Conn, error) {
	for {
		conn, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		if err := VerifyPeerUID(conn, l.expectedUID); err != nil {
			_ = conn.Close()
			continue
		}
		return conn, nil
	}
}
