package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"os/exec"
	"strings"
	"time"

	"hysteria2-web/internal/config"
	"hysteria2-web/internal/models"
)

// Only expose the public listeners selected during installation.
func firewallPorts(c *config.Config, http01 bool) []string {
	var ports []string
	if c.RunsHysteria() {
		ports = append(ports, fmt.Sprintf("%d/udp", c.Hy2.Port))
	}
	if addr := c.SubscriptionHTTPSAddr(); addr != "" && (c.RunsHysteria() || c.Hy2.TLSCert != "") {
		_, p, _ := net.SplitHostPort(addr)
		ports = append(ports, p+"/tcp")
	}
	_, adminPort, _ := net.SplitHostPort(c.HTTPAddr)
	if c.Role == models.RoleMainNode1 && http01 && adminPort != "80" && c.SubscriptionHTTPSAddr() != ":80" {
		ports = append(ports, "80/tcp")
	}
	return ports
}

type firewallCommand func(string, ...string) (string, error)

func runFirewall(name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = []string{"LC_ALL=C", "PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"}
	output, err := cmd.CombinedOutput()
	result := strings.TrimSpace(string(output))
	if err != nil {
		return result, fmt.Errorf("%s %s: %w %s", name, strings.Join(args, " "), err, result)
	}
	return result, nil
}

func configureFirewall(c *config.Config) error {
	free := false
	if c.Role == models.RoleMainNode1 {
		if ln, err := net.Listen("tcp", ":80"); err == nil {
			ln.Close()
			free = true
		} else {
			log.Print("TCP 80 занят, правило HTTP-01 пропущено")
		}
	}
	ports := firewallPorts(c, free)
	if len(ports) == 0 {
		return nil
	}
	log.Printf("Публичные порты: %s. Проверьте также сетевой экран хостинга.", strings.Join(ports, ", "))
	return allowPorts(ports, runFirewall)
}

func allowPorts(ports []string, run firewallCommand) error {
	status, err := run("ufw", "status")
	if err != nil && !errors.Is(err, exec.ErrNotFound) {
		return err
	}
	ufw := strings.HasPrefix(status, "Status: active")
	state, err := run("firewall-cmd", "--state")
	if err != nil && !errors.Is(err, exec.ErrNotFound) && state != "not running" {
		return err
	}
	firewalld := state == "running"
	if ufw && firewalld {
		return errors.New("активны UFW и firewalld одновременно, настройте правила вручную")
	}
	if ufw {
		for _, port := range ports {
			// Preserve existing source restrictions and explicit deny rules.
			existing := false
			for _, line := range strings.Split(status, "\n") {
				f := strings.Fields(line)
				if len(f) > 1 && (f[0] == port || f[0] == strings.Split(port, "/")[0]) {
					log.Printf("UFW: сохраняю существующее правило %s. Проверьте доступ с нужных IP.", line)
					existing = true
				}
			}
			if existing {
				continue
			}
			if _, err := run("ufw", "allow", port); err != nil {
				return err
			}
			log.Printf("UFW: разрешён %s", port)
		}
		return nil
	}
	if !firewalld {
		log.Print("Активный UFW или firewalld не обнаружен. Проверьте правила других сетевых экранов вручную.")
		return nil
	}
	active, err := run("firewall-cmd", "--get-active-zones")
	if err != nil {
		return err
	}
	var zones []string
	for _, line := range strings.Split(active, "\n") {
		if line != "" && !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") {
			zones = append(zones, strings.Fields(line)[0])
		}
	}
	if len(zones) != 1 {
		return errors.New("не удалось однозначно определить активную зону firewalld, проверьте порты вручную")
	}
	zone := "--zone=" + zones[0]
	scopes := [][]string{{zone}, {"--permanent", zone}}
	// Check both configurations before adding a broad rule to either one.
	for _, scope := range scopes {
		rules, err := run("firewall-cmd", append(scope, "--list-rich-rules")...)
		if err != nil {
			return err
		}
		if rules != "" {
			return errors.New("в зоне firewalld есть специальные правила, проверьте доступ вручную")
		}
	}
	for _, scope := range scopes {
		current, err := run("firewall-cmd", append(scope, "--list-ports")...)
		if err != nil {
			return err
		}
		for _, port := range ports {
			if strings.Contains(" "+current+" ", " "+port+" ") {
				continue
			}
			if _, err := run("firewall-cmd", append(scope, "--add-port="+port)...); err != nil {
				return err
			}
			log.Printf("firewalld %s: разрешён %s", strings.Join(scope, " "), port)
		}
	}
	return nil
}
