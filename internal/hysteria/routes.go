package hysteria

import (
	"encoding/json"
	"fmt"
	"maps"
	"net"
	"path/filepath"
	"slices"
	"strconv"
)

type localRoute struct {
	exit   uint
	id     uint
	addr   string
	client *supervisor // dedicated client, nil for direct routes and the shared cascade
	users  map[string]string
}

// Check every destination before rewriting any client configuration.
func validateRouteClients(nc NodeConfig) error {
	validate := func(c *NodeCascadeClient) error {
		if c == nil {
			return nil
		}
		host, port, err := net.SplitHostPort(c.ServerAddr)
		n, parseErr := strconv.ParseUint(port, 10, 16)
		if err != nil || host == "" || parseErr != nil || n == 0 {
			return fmt.Errorf("неверный адрес выхода %d", c.ExitID)
		}
		return nil
	}
	if err := validate(nc.Cascade); err != nil {
		return err
	}
	for _, path := range nc.Routes {
		if err := validate(path.Client); err != nil {
			return err
		}
	}
	return nil
}

// Reserve distinct loopback ports while preparing the complete set of clients.
func (m *Manager) prepareRoutes(nc NodeConfig) (*outboundCfg, []*supervisor, error) {
	if nc.Cascade == nil && len(nc.Routes) == 0 {
		return nil, nil, nil
	}
	ob := &outboundCfg{DefaultDirect: true}
	if c := nc.Cascade; c != nil {
		ob.Addr = m.socksAddr
		ob.Exceptions = c.Exceptions
		ob.DefaultDirect = c.DefaultDirect
		ob.ExitID = c.ExitID
	}
	var clients []*supervisor
	for _, path := range nc.Routes {
		local := localRoute{id: path.ID, users: path.Users}
		if c := path.Client; c != nil {
			local.exit = c.ExitID
			if ob.Addr != "" && c.ExitID == ob.ExitID {
				local.addr = ob.Addr
			} else {
				l, err := net.Listen("tcp4", "127.0.0.1:0")
				if err != nil {
					return nil, nil, err
				}
				defer l.Close()
				local.addr = l.Addr().String()
				if local.addr == m.socksAddr || local.addr == m.statsAddr {
					return nil, nil, fmt.Errorf("порт каскада занят")
				}
				file := filepath.Join(m.dataDir, fmt.Sprintf("client-route-%d.yaml", path.ID))
				if err := writeClient(*c, local.addr, file); err != nil {
					return nil, nil, err
				}
				local.client = newClientSupervisor(m.binaryPath(), file, local.addr, m.logBuf)
				clients = append(clients, local.client)
			}
		}
		ob.routes = append(ob.routes, local)
	}
	return ob, clients, nil
}

func (c *serverYAML) addRoutes(out *outboundCfg) {
	if len(out.routes) == 0 {
		return
	}
	users := maps.Clone(c.Auth.UserPass)
	if users == nil {
		users = map[string]string{}
	}
	var rules []aclRule
	for _, route := range out.routes {
		if len(route.users) == 0 {
			continue
		}
		name := "direct"
		if route.addr != "" {
			name = fmt.Sprintf("route%d", route.id)
			c.Outbounds = append(c.Outbounds, outboundYAML{Name: name, Type: "socks5", Socks5: &socks5YAML{Addr: route.addr}})
		}
		ids := slices.Sorted(maps.Keys(route.users))
		for _, id := range ids {
			users[id] = route.users[id]
		}
		encoded, _ := json.Marshal(ids)
		rules = append(rules, aclRule{Outbound: name, Match: "auth.id in " + string(encoded)})
	}
	c.Auth.UserPass = users
	if c.ACL != nil && len(c.ACL.Rules) > 0 {
		rules = append(rules, c.ACL.Rules...)
	} else {
		fallback := "direct"
		if out.Addr != "" && !out.DefaultDirect {
			fallback = "cascade"
		}
		rules = append(rules, aclRule{Outbound: fallback})
	}
	c.ACL = &aclYAML{Rules: rules}
}

// A user edit can reload Main between two route synchronizations.
func (out *outboundCfg) filterActive(valid map[string]string) {
	out.routes = slices.Clone(out.routes)
	for i, r := range out.routes {
		ids := maps.Clone(r.users)
		maps.DeleteFunc(ids, func(id, key string) bool { return valid[id] != key })
		out.routes[i].users = ids
	}
}

func (m *Manager) ShutdownClients() {
	m.applyMu.Lock()
	defer m.applyMu.Unlock()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopClientsLocked()
}

func (m *Manager) stopClientsLocked() {
	if m.clientSrv != nil {
		m.clientSrv.stop()
	}
	for _, c := range m.routeClients {
		c.stop()
	}
	m.clientSrv = nil
	m.routeClients = nil
	m.currentCascade = nil
}

// RouteSOCKS only returns a tunnel belonging to this exact entry path.
func (m *Manager) RouteSOCKS(id, exit uint) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.currentCascade == nil || id == 0 || exit == 0 {
		return ""
	}
	for _, r := range m.currentCascade.routes {
		if r.id != id || r.exit != exit {
			continue
		}
		if client := m.routeClientLocked(r); client != nil && client.socksState.Load() == socksReady {
			return r.addr
		}
	}
	return ""
}

func (m *Manager) routeClientLocked(r localRoute) *supervisor {
	client := r.client
	if r.addr == m.currentCascade.Addr && r.exit == m.currentCascade.ExitID {
		client = m.clientSrv
	}
	if client == nil || client.socksAddr != r.addr {
		return nil
	}
	return client
}
