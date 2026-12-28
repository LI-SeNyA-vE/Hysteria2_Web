package models

import "fmt"

// ProfilePair assigns two distinct logins to one account on a single entry.
type ProfilePair struct {
	ID          uint   `json:"id"`
	UserID      uint   `json:"userId" gorm:"uniqueIndex:profile_entry"`
	EntryID     uint   `json:"entryId" gorm:"uniqueIndex:profile_entry"`
	ExitID      uint   `json:"exitId"`
	DirectName  string `json:"directName"`
	CascadeName string `json:"cascadeName"`
	DirectID    string `json:"-" gorm:"uniqueIndex"`
	CascadeID   string `json:"-" gorm:"uniqueIndex"`
	DirectKey   string `json:"-"`
	CascadeKey  string `json:"-"`
}

func SupportsACL(version string) bool {
	var major, minor int
	_, err := fmt.Sscanf(version, "v%d.%d", &major, &minor)
	return err == nil && major == 2 && minor >= 14
}
