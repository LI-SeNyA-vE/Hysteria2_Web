package hyconfig

import (
	"fmt"
	"math"
	"time"
)

// Transport defines optional Hysteria 2 server settings for one node.
type Transport struct {
	QUIC                    *QUIC       `json:"quic,omitempty" yaml:"quic,omitempty"`
	Congestion              *Congestion `json:"congestion,omitempty" yaml:"congestion,omitempty"`
	IgnoreClientBandwidth   bool        `json:"ignoreClientBandwidth,omitempty" yaml:"ignoreClientBandwidth,omitempty"`
	DisableLossCompensation bool        `json:"disableLossCompensation,omitempty" yaml:"-"`
	SpeedTest               bool        `json:"speedTest,omitempty" yaml:"speedTest,omitempty"`
	DisableUDP              bool        `json:"disableUDP,omitempty" yaml:"disableUDP,omitempty"`
	UDPIdleTimeout          string      `json:"udpIdleTimeout,omitempty" yaml:"udpIdleTimeout,omitempty"`
}

type QUIC struct {
	InitStreamReceiveWindow uint64 `json:"initStreamReceiveWindow,omitempty" yaml:"initStreamReceiveWindow,omitempty"`
	MaxStreamReceiveWindow  uint64 `json:"maxStreamReceiveWindow,omitempty" yaml:"maxStreamReceiveWindow,omitempty"`
	InitConnReceiveWindow   uint64 `json:"initConnReceiveWindow,omitempty" yaml:"initConnReceiveWindow,omitempty"`
	MaxConnReceiveWindow    uint64 `json:"maxConnReceiveWindow,omitempty" yaml:"maxConnReceiveWindow,omitempty"`
	MaxIdleTimeout          string `json:"maxIdleTimeout,omitempty" yaml:"maxIdleTimeout,omitempty"`
	MaxIncomingStreams      int64  `json:"maxIncomingStreams,omitempty" yaml:"maxIncomingStreams,omitempty"`
	DisablePathMTUDiscovery bool   `json:"disablePathMTUDiscovery,omitempty" yaml:"disablePathMTUDiscovery,omitempty"`
	DisableStatelessReset   bool   `json:"disableStatelessReset,omitempty" yaml:"disableStatelessReset,omitempty"`
}

type Congestion struct {
	Type       string `json:"type" yaml:"type"`
	BBRProfile string `json:"bbrProfile,omitempty" yaml:"bbrProfile,omitempty"`
}

// Validate checks ranges and combinations before saving an edited configuration.
func (t Transport) Validate(bandwidthUp, bandwidthDown string) error {
	if t.IgnoreClientBandwidth && (hasLimit(bandwidthUp) || hasLimit(bandwidthDown) || t.DisableLossCompensation) {
		return fmt.Errorf("при игнорировании полосы клиента лимиты и компенсация потерь Brutal не действуют")
	}
	if t.DisableUDP && t.UDPIdleTimeout != "" {
		return fmt.Errorf("таймаут UDP применим только при включённой UDP-переадресации")
	}
	if err := validDuration("таймаут UDP", t.UDPIdleTimeout); err != nil {
		return err
	}
	if c := t.Congestion; c != nil {
		if c.Type != "bbr" && c.Type != "reno" {
			return fmt.Errorf("выберите BBR или Reno")
		}
		switch c.BBRProfile {
		case "":
		case "standard", "conservative", "aggressive":
			if c.Type != "bbr" {
				return fmt.Errorf("профиль BBR доступен только с алгоритмом BBR")
			}
		default:
			return fmt.Errorf("неизвестный профиль BBR")
		}
	}
	if q := t.QUIC; q != nil {
		if err := validDuration("таймаут QUIC", q.MaxIdleTimeout); err != nil {
			return err
		}
		if q.MaxIncomingStreams < 0 || q.MaxIncomingStreams > 1<<60 {
			return fmt.Errorf("недопустимый лимит потоков QUIC")
		}
		if err := validWindow("потока", q.InitStreamReceiveWindow, q.MaxStreamReceiveWindow, 8<<20); err != nil {
			return err
		}
		return validWindow("соединения", q.InitConnReceiveWindow, q.MaxConnReceiveWindow, 20<<20)
	}
	return nil
}

func hasLimit(value string) bool { return value != "" && value != "0" }

func validDuration(name, value string) error {
	if value == "" {
		return nil
	}
	if duration, err := time.ParseDuration(value); err != nil || duration <= 0 {
		return fmt.Errorf("%s должен быть положительным, например 30s или 2m", name)
	}
	return nil
}

func validWindow(name string, initial, max, fallback uint64) error {
	if initial == 0 {
		initial = fallback
	}
	if max == 0 {
		max = fallback
	}
	if initial > max || max > math.MaxInt64 {
		return fmt.Errorf("начальное окно %s QUIC должно быть не больше максимального", name)
	}
	return nil
}
