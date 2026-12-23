//go:build !darwin

package daemon

import "net"

func VerifyPeerUID(_ net.Conn, _ int) error {
	return nil
}

func wrapPeerCredListener(ln net.Listener) net.Listener {
	return ln
}
