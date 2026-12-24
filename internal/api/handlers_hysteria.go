package api

import (
	"net/http"
)

func (s *Server) hysteriaGuard(w http.ResponseWriter) bool {
	if s.manager == nil {
		writeErr(w, http.StatusNotImplemented, "hysteria manager недоступен для этой роли")
		return false
	}
	return true
}

func (s *Server) handleHysteriaStatus(w http.ResponseWriter, r *http.Request) {
	if !s.hysteriaGuard(w) {
		return
	}
	st := s.manager.Status()
	writeJSON(w, http.StatusOK, hysteriaStatusDTO{
		Installed: st.Installed,
		Running:   st.Running,
		Version:   st.Version,
		Port:      st.Port,
	})
}

func (s *Server) handleHysteriaGetConfig(w http.ResponseWriter, r *http.Request) {
	if !s.hysteriaGuard(w) {
		return
	}
	writeJSON(w, http.StatusOK, s.manager.GetConfig())
}

func (s *Server) handleHysteriaUpdateConfig(w http.ResponseWriter, r *http.Request) {
	if !s.hysteriaGuard(w) {
		return
	}
	server, ok := s.findHysteriaServer(w, r, "main")
	if ok {
		s.saveServerHysteria(w, r, server)
	}
}

func (s *Server) handleHysteriaInstall(w http.ResponseWriter, r *http.Request) {
	if !s.hysteriaGuard(w) {
		return
	}
	if err := s.manager.Install(r.Context()); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleHysteriaStart(w http.ResponseWriter, r *http.Request) {
	if !s.hysteriaGuard(w) {
		return
	}
	if err := s.manager.Start(); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleHysteriaStop(w http.ResponseWriter, r *http.Request) {
	if !s.hysteriaGuard(w) {
		return
	}
	if err := s.manager.StopManually(); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleHysteriaReload(w http.ResponseWriter, r *http.Request) {
	if !s.hysteriaGuard(w) {
		return
	}
	if err := s.manager.ReloadConfig(); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleHysteriaCertRegen(w http.ResponseWriter, r *http.Request) {
	if !s.hysteriaGuard(w) {
		return
	}
	if s.manager.HasExternalTLS() {
		writeErr(w, http.StatusConflict, "сертификат обновляется внешним сервисом")
		return
	}
	pin, err := s.manager.RegenerateCert()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"sha256": pin})
}
