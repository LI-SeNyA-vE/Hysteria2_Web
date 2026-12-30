//go:build !linux

package cluster

import "net"

func tcpRTTMicros(net.Conn) uint32 { return 0 }
