package hyconfig

// A nil client explicitly means a direct route.
type Route struct {
	ID     uint                 `json:"id"`
	Users  map[string]string    `json:"users"`
	Client *CascadeClientConfig `json:"client,omitempty"`
}

type CascadeClientConfig struct {
	Exceptions    []string `json:"exceptions,omitempty"`
	DefaultDirect bool     `json:"defaultDirect,omitempty"`
	ExitID        uint     `json:"exitId,omitempty"`
	ServerAddr    string   `json:"serverAddr"`
	UserName      string   `json:"userName"`
	Password      string   `json:"password"`
	ObfsPassword  string   `json:"obfsPassword"`
	PinSHA256     string   `json:"pinSha256"`
	SNI           string   `json:"sni,omitempty"`
}
