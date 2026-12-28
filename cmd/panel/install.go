package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"strconv"
	"syscall"

	"gopkg.in/yaml.v3"
	"hysteria2-web/internal/config"
	"hysteria2-web/internal/models"
	"hysteria2-web/internal/portcheck"
)

func prepareInstall(c *config.Config) error {
	// stdin may contain the installer itself (curl | bash).
	var input *bufio.Scanner
	if tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0); err == nil {
		defer tty.Close()
		input = bufio.NewScanner(tty)
	}
	if c.IsNode() {
		main, err := url.Parse(c.Main.URL)
		if err != nil || main.Hostname() == "" || main.User != nil || (main.Scheme != "https" && main.Scheme != "http") {
			return errors.New("проверьте PANEL_MAIN_URL")
		}
		if main.Scheme == "http" && main.Hostname() != "localhost" && !net.ParseIP(main.Hostname()).IsLoopback() {
			fmt.Fprintln(os.Stderr, "Соединение с Main по HTTP. Используйте защищённую сеть, HTTPS или SSH-туннель для передачи токена.")
		}
	}
	if err := choosePorts(c, input, os.Stderr); err != nil {
		return err
	}
	return yaml.NewEncoder(os.Stdout).Encode(c)
}

func choosePorts(c *config.Config, input *bufio.Scanner, out io.Writer) error {
	// Hold the listeners until all checks finish so the panel cannot conflict with itself.
	var held []io.Closer
	defer func() {
		for _, l := range held {
			l.Close()
		}
	}()
	choose := func(label, env, network, host string, port *int) error {
		for {
			listener, err := portcheck.Bind(network, host, *port)
			if err == nil {
				held = append(held, listener)
				fmt.Fprintf(out, "%s — %d/%s\n", label, *port, network)
				return nil
			}
			if !errors.Is(err, syscall.EADDRINUSE) {
				return fmt.Errorf("%s: %w", label, err)
			}
			suggestion, err := portcheck.Suggest(network, host, *port)
			if err != nil {
				return fmt.Errorf("%s: %w", label, err)
			}
			fmt.Fprintf(out, "%s — %d/%s занят. ", label, *port, network)
			if input == nil {
				return fmt.Errorf("задайте другой порт через %s, например %d", env, suggestion)
			}
			for {
				fmt.Fprintf(out, "Введите другой порт, Enter — %d, q — отмена: ", suggestion)
				if !input.Scan() || input.Text() == "q" {
					return errors.New("установка отменена")
				}
				if input.Text() == "" {
					*port = suggestion
					break
				}
				n, err := strconv.ParseUint(input.Text(), 10, 16)
				if err == nil && n > 0 {
					*port = int(n)
					break
				}
				fmt.Fprintln(out, "Нужен номер от 1 до 65535.")
			}
		}
	}
	host, raw, err := net.SplitHostPort(c.HTTPAddr)
	if err != nil {
		return err
	}
	httpPort, err := strconv.Atoi(raw)
	if err != nil || httpPort < 1 || httpPort > 65535 {
		return errors.New("PANEL_HTTP_ADDR: нужен порт от 1 до 65535")
	}
	if err := choose("Панель", "PANEL_HTTP_ADDR", "tcp", host, &httpPort); err != nil {
		return err
	}
	c.HTTPAddr = net.JoinHostPort(host, strconv.Itoa(httpPort))
	fmt.Fprintln(out, "HTTP:", c.HTTPAddr)
	if !c.RunsHysteria() {
		return nil
	}
	if err := choose("Hysteria", "PANEL_HY2_PORT", "udp", "", &c.Hy2.Port); err != nil {
		return err
	}
	if err := choose("Статистика", "PANEL_STATS_PORT", "tcp", "127.0.0.1", &c.Hy2.StatsPort); err != nil {
		return err
	}
	if c.Role != models.RoleNode2 {
		if err := choose("SOCKS5 каскада", "PANEL_SOCKS_PORT", "tcp", "127.0.0.1", &c.Hy2.SocksPort); err != nil {
			return err
		}
	}
	if c.Role == models.RoleMainNode1 {
		if addr := c.SubscriptionHTTPSAddr(); addr != "" {
			_, raw, _ := net.SplitHostPort(addr)
			port, _ := strconv.Atoi(raw)
			if err := choose("HTTPS подписок", "PANEL_PUBLIC_URL", "tcp", "", &port); err != nil {
				return err
			}
			if strconv.Itoa(port) != raw {
				origin, _ := url.Parse(c.SubscriptionOrigin())
				origin.Host = net.JoinHostPort(origin.Hostname(), strconv.Itoa(port))
				c.PublicURL = origin.String()
			}
		}
		if l, err := portcheck.Bind("tcp", "", 80); err == nil {
			l.Close()
		} else {
			fmt.Fprintln(out, "TCP 80 недоступен. Для выпуска и продления сертификата HTTP-01 потребуется освободить этот порт.")
		}
	}
	return nil
}
