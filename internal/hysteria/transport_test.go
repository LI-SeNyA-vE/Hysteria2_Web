package hysteria

import (
	"testing"

	"gopkg.in/yaml.v3"

	"hysteria2-web/internal/hyconfig"
)

func TestTransportYAML(t *testing.T) {
	c := buildCfg(8443, "cert.pem", "key.pem", "", "", "secret", "", "", nil, nil)
	c.setTransport(&hyconfig.Transport{
		QUIC: &hyconfig.QUIC{MaxIdleTimeout: "45s"}, Congestion: &hyconfig.Congestion{Type: "reno"},
		DisableLossCompensation: true, SpeedTest: true,
	})
	data, err := yaml.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		QUIC       hyconfig.QUIC       `yaml:"quic"`
		Congestion hyconfig.Congestion `yaml:"congestion"`
		Bandwidth  bandwidthYAML       `yaml:"bandwidth"`
		SpeedTest  bool                `yaml:"speedTest"`
	}
	if err := yaml.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got.QUIC.MaxIdleTimeout != "45s" || got.Congestion.Type != "reno" || !got.Bandwidth.DisableLossCompensation || !got.SpeedTest {
		t.Fatalf("unexpected generated settings: %+v", got)
	}
}
