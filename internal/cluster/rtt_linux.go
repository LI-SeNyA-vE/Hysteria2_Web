package cluster

import (
	"crypto/tls"
	"net"

	"golang.org/x/sys/unix"
)

// TCP_INFO exposes the smoothed RTT of the existing HTTPS socket in µs.
func tcpRTTMicros(conn net.Conn) uint32 {
	if secured, ok := conn.(*tls.Conn); ok {
		conn = secured.NetConn()
	}
	tcp, ok := conn.(*net.TCPConn)
	if !ok {
		return 0
	}
	raw, err := tcp.SyscallConn()
	if err != nil {
		return 0
	}
	var micros uint32
	if err := raw.Control(func(fd uintptr) {
		if info, err := unix.GetsockoptTCPInfo(int(fd), unix.IPPROTO_TCP, unix.TCP_INFO); err == nil {
			micros = info.Rtt
		}
	}); err != nil {
		return 0
	}
	return micros
}
