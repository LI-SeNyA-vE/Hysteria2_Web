package api

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"hysteria2-web/internal/auth"
	"hysteria2-web/internal/cluster"
	"hysteria2-web/internal/db"
	"hysteria2-web/internal/hysteria"
	"hysteria2-web/internal/logbuf"
)

// Server — HTTP-сервер API со всеми зависимостями.
type Server struct {
	auth               *auth.Auth
	db                 *db.DB
	dev                bool
	manager            *hysteria.Manager // nil для ролей без hysteria (pure main)
	registry           *cluster.Registry // nil для ролей node (без БД)
	panelLog           *logbuf.Buffer    // буфер логов самой панели
	subscriptionOrigin string
}

func NewServer(a *auth.Auth, d *db.DB, dev bool, mgr *hysteria.Manager, reg *cluster.Registry, pl *logbuf.Buffer, subscriptionOrigin string) *Server {
	return &Server{auth: a, db: d, dev: dev, manager: mgr, registry: reg, panelLog: pl, subscriptionOrigin: subscriptionOrigin}
}

// Handler строит chi-роутер для всей панели.
func (s *Server) Handler() http.Handler {
	return s.panelHandler(false)
}

func (s *Server) PublicAdminHandler() http.Handler {
	return s.panelHandler(true)
}

func (s *Server) panelHandler(public bool) http.Handler {
	r := chi.NewRouter()
	if s.db == nil {
		return http.NotFoundHandler()
	}
	r.Use(middleware.RequestSize(2 << 20))
	r.Use(middleware.NoCache)
	r.Use(middleware.Recoverer)

	if public {
		r.Use(publicHeaders)
	} else if s.dev {
		r.Use(corsDevMiddleware)
	}

	// Публичные маршруты.
	login := s.handleLogin
	if public {
		login = limitLogin(login)
	}
	r.Post("/api/login", login)

	// Защищённые маршруты (JWT).
	r.Group(func(r chi.Router) {
		r.Use(jwtMiddleware(s.auth))
		r.Put("/api/password", limitLogin(s.handleChangePassword))

		r.Get("/api/proxies", s.listProxies)
		r.Get("/api/proxy-ports", s.listProxyPorts)
		r.Put("/api/servers/{id}/proxy-ports", s.saveProxyPort)
		r.Post("/api/proxies", s.createProxy)
		r.Post("/api/proxies/refresh", s.refreshProxies)
		r.Get("/api/proxies/{id}/access", s.proxyAccess)
		r.Patch("/api/proxies/{id}", s.changeProxy)
		r.Put("/api/proxies/{id}", s.editProxy)
		r.Delete("/api/proxies/{id}", s.changeProxy)
		r.Get("/api/users", s.handleListUsers)
		r.Get("/api/users/{id}/connection", s.handleGetUserConnection)
		r.Post("/api/users", s.handleCreateUser)
		r.Put("/api/users/{id}", s.handleUpdateUser)
		r.Delete("/api/users/{id}", s.handleDeleteUser)

		r.Get("/api/vpn-routes", s.listVPNRoutes)
		r.Put("/api/vpn-routes", s.saveVPNRoute)
		r.Post("/api/vpn-routes/auto-names", s.resetRouteNames)
		r.Post("/api/vpn-routes/refresh", s.refreshVPNRoutes)
		r.Delete("/api/vpn-routes/{id}", s.deleteVPNRoute)
		r.Get("/api/profile-pairs", s.listPairs)
		r.Put("/api/profile-pairs", s.savePair)
		r.Delete("/api/profile-pairs/{id}", s.deletePair)
		r.Get("/api/domains", s.handleDomains)
		r.Get("/api/domains/nodes/dns", s.handleZoneDNS)
		r.Post("/api/domains/nodes", s.handleEnableZone)
		r.Get("/api/servers", s.handleListServers)
		r.Patch("/api/servers/{id}", s.handleUpdateServer)
		r.Put("/api/servers/{id}/route", s.handleRoute)
		r.Get("/api/servers/{id}/logs", s.handleGetServerLogs)
		r.Get("/api/servers/{id}/config", s.handleGetNodeConfig)
		r.Put("/api/servers/{id}/config", s.handleUpdateNodeConfig)
		r.Get("/api/servers/{id}/tls/dns", s.handleCertificateDNS)
		r.Get("/api/servers/{id}/tls/acme", s.handleGetACME)
		r.Post("/api/servers/{id}/tls/acme", s.handleIssueACME)
		r.Delete("/api/servers/{id}", s.handleDeleteServer)
		r.Get("/api/stats", s.handleGetStats)

		r.Get("/api/subscriptions", s.handleListSubscriptions)
		r.Post("/api/subscriptions", s.handleCreateSubscription)
		r.Delete("/api/subscriptions/{id}", s.handleDeleteSubscription)

		r.Get("/api/hysteria/status", s.handleHysteriaStatus)
		r.Get("/api/hysteria/config", s.handleHysteriaGetConfig)
		r.Put("/api/hysteria/config", s.handleHysteriaUpdateConfig)
		r.Post("/api/hysteria/install", s.handleHysteriaInstall)
		r.Post("/api/hysteria/start", s.handleHysteriaStart)
		r.Post("/api/hysteria/stop", s.handleHysteriaStop)
		r.Post("/api/hysteria/reload-config", s.handleHysteriaReload)
		r.Post("/api/hysteria/cert/regenerate", s.handleHysteriaCertRegen)

		if !public {
			r.Get("/api/settings", s.handleGetSettings)
		}
		r.Post("/api/servers/invites", s.handleNodeInvite)

		r.Get("/api/update/version", s.handlePanelVersion)
		r.Get("/api/update/check", s.handleCheckUpdate)
		r.Post("/api/update/apply", s.handleApplyUpdate)
		r.Post("/api/update/push-nodes", s.handlePushNodeUpdate)

		r.Get("/api/logs", s.handleGetLogs)
	})

	r.Post("/api/node/exchange", s.handleNodeExchange)
	r.Group(func(r chi.Router) {
		r.Use(nodeTokenMiddleware(s.auth, public))
		r.Post("/api/node/register", s.handleNodeRegister)
		r.Post("/api/node/acme", s.handleNodeACME)
		r.Post("/api/node/heartbeat", s.handleNodeHeartbeat)
	})

	if s.db != nil {
		r.Get("/sub/{token}", s.handleGetSub)
		r.Head("/sub/{token}", s.handleGetSub)
	}

	// SPA — всё остальное.
	r.NotFound(spaHandler().ServeHTTP)

	return r
}

// SubscriptionHandler exposes subscription downloads without the admin UI or API.
func (s *Server) SubscriptionHandler() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.Recoverer)
	r.Get("/sub/{token}", s.handleGetSub)
	r.Head("/sub/{token}", s.handleGetSub)
	return r
}

func (s *Server) stub(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusNotImplemented)
	_, _ = w.Write([]byte(`{"message":"не реализовано"}`))
}
