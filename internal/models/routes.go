package models

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

// A zero exit means direct egress. Exclusions apply only to this route.
type VPNRoute struct {
	ID       uint   `json:"id"`
	AutoName *bool  `json:"autoName"`
	Name     string `json:"name" gorm:"uniqueIndex"`
	EntryID  uint   `json:"entryId" gorm:"uniqueIndex:vpn_path"`
	ExitID   uint   `json:"exitId" gorm:"uniqueIndex:vpn_path"`
	Secret   string `json:"-"`
	Excluded []uint `json:"excluded" gorm:"serializer:json;type:text"`
}

func (r VPNRoute) Login(u User) (string, string) {
	id := fmt.Sprintf("vpnpath_%d_%d", r.ID, u.ID)
	mac := hmac.New(sha256.New, []byte(r.Secret))
	fmt.Fprintf(mac, "%s:%s:%s", id, u.UUID, u.Password)
	return id, hex.EncodeToString(mac.Sum(nil))
}

func (s Server) CanRoute() bool {
	return (s.Role == RoleMainNode1 || s.Role == RoleNode1 && s.SupportsRoutes) && SupportsACL(s.Hy2Version)
}

func RouteName(entry, exit Server) string {
	label := func(s Server) string {
		if s.DisplayName != "" {
			return s.DisplayName
		}
		return s.Name
	}
	if exit.ID == 0 {
		return label(entry) + " · напрямую"
	}
	return label(entry) + " → " + label(exit)
}
