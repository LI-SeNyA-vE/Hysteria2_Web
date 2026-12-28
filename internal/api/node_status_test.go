package api

import (
	"testing"
	"time"

	"hysteria2-web/internal/models"
)

func TestConnectionStatus(t *testing.T) {
	now := time.Now()
	for _, role := range []string{models.RoleMain, models.RoleMainNode1} {
		if connectionStatus(models.Server{Role: role}, now) != "online" {
			t.Fatal(role)
		}
	}
	for _, role := range []string{models.RoleNode1, models.RoleNode2} {
		s := models.Server{Role: role}
		if connectionStatus(s, now) != "offline" {
			t.Fatal("missing heartbeat", role)
		}
		for _, tc := range []struct {
			age  time.Duration
			want string
		}{
			{0, "online"}, {30*time.Second - time.Nanosecond, "online"}, {30 * time.Second, "delayed"},
			{time.Minute - time.Nanosecond, "delayed"}, {time.Minute, "offline"}, {10 * time.Second, "online"},
		} {
			seen := now.Add(-tc.age)
			s.LastSeenAt = &seen
			if got := connectionStatus(s, now); got != tc.want {
				t.Errorf("%s %s: got %s, want %s", role, tc.age, got, tc.want)
			}
		}
	}
}
