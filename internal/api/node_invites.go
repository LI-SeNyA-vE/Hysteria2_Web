package api

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"time"

	"hysteria2-web/internal/models"
)

func nodeDigest(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

func (s *Server) handleNodeInvite(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Role      string
		Installed bool
	}
	if json.NewDecoder(r.Body).Decode(&req) != nil || (req.Role != models.RoleNode1 && req.Role != models.RoleNode2) {
		writeErr(w, 400, "Выберите роль ноды")
		return
	}
	token := "invite_" + rand.Text()
	if req.Installed {
		token = "node_" + rand.Text()
	}
	now := time.Now()
	s.db.Where("expires_at <= ?", now).Delete(&models.NodeInvite{})
	invite := models.NodeInvite{Digest: nodeDigest(token), Role: req.Role, Ready: req.Installed, ExpiresAt: now.Add(15 * time.Minute)}
	if err := s.db.Create(&invite).Error; err != nil {
		writeErr(w, 500, "Не удалось создать приглашение")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]string{"token": token})
}

// Swap the one-time command secret for a different key kept by the agent.
func (s *Server) handleNodeExchange(w http.ResponseWriter, r *http.Request) {
	key := "node_" + rand.Text()
	now := time.Now()
	result := s.db.Model(&models.NodeInvite{}).Where("digest = ? AND ready = ? AND expires_at > ?", nodeDigest(r.Header.Get("X-Node-Invite")), false, now).
		Updates(map[string]any{"digest": nodeDigest(key), "ready": true, "expires_at": now.Add(30 * time.Minute)})
	if result.Error != nil || result.RowsAffected != 1 {
		writeErr(w, 403, "Приглашение недействительно или уже использовано")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/plain")
	_, _ = w.Write([]byte(key))
}
