//go:build !unix

package dns

import (
	"net"
)

const reusePortSupported = false

func listenUDP(addr string, _ bool, bufBytes int) (net.PacketConn, error) {
	pc, err := net.ListenPacket("udp", addr)
	if err != nil {
		return nil, err
	}
	if uc, ok := pc.(*net.UDPConn); ok && bufBytes > 0 {
		_ = uc.SetReadBuffer(bufBytes)
		_ = uc.SetWriteBuffer(bufBytes)
	}
	return pc, nil
}
