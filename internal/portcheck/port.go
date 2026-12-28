// Package portcheck checks local listeners using the same address and protocol as the service.
package portcheck

import (
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"syscall"
)

func Bind(network, host string, port int) (io.Closer, error) {
	// Some systems allow a wildcard listener to coexist with a loopback listener.
	if host == "" {
		local, err := Bind(network, "127.0.0.1", port)
		if err != nil {
			return nil, err
		}
		local.Close()
	}
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	if network == "udp" {
		return net.ListenPacket(network, addr)
	}
	return net.Listen(network, addr)
}

func Suggest(network, host string, port int) (int, error) {
	// Keep suggestions close to the requested port and avoid privileged ports.
	candidate := port
	if port < 1024 {
		candidate = 8442
	}
	for attempt := 0; attempt < 100; attempt++ {
		candidate++
		if candidate > 65535 {
			candidate = 1024
		}
		listener, err := Bind(network, host, candidate)
		if errors.Is(err, syscall.EADDRINUSE) {
			continue
		}
		if err != nil {
			return 0, err
		}
		listener.Close()
		return candidate, nil
	}
	return 0, fmt.Errorf("не удалось подобрать свободный порт")
}

type Conflict struct {
	Port        int
	Alternative int
}

func (c *Conflict) Error() string {
	return fmt.Sprintf("UDP %d занят. В разделе «Подключение» выберите другой порт, например %d", c.Port, c.Alternative)
}

func CheckUDP(port int) error {
	listener, err := Bind("udp", "", port)
	if err == nil {
		return listener.Close()
	}
	if !errors.Is(err, syscall.EADDRINUSE) {
		return fmt.Errorf("проверка UDP %d: %w", port, err)
	}
	alternative, err := Suggest("udp", "", port)
	if err != nil {
		return fmt.Errorf("UDP %d занят, выберите другой порт", port)
	}
	return &Conflict{Port: port, Alternative: alternative}
}
