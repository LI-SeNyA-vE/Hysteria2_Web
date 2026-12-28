// Package hysteria управляет дочерним процессом hysteria2: скачивание,
// генерация конфига, запуск/стоп, опрос трафика.
package hysteria

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"hysteria2-web/internal/db"
	"hysteria2-web/internal/hyconfig"
	"hysteria2-web/internal/logbuf"
	"hysteria2-web/internal/models"
	"hysteria2-web/internal/portcheck"
)

// NodeCascadeClient — параметры для запуска hysteria2 client (каскад node1→node2).
type NodeCascadeClient struct {
	Exceptions    []string
	DefaultDirect bool
	ExitID        uint
	ServerAddr    string // host:port узла node2
	UserName      string
	Password      string
	ObfsPassword  string
	PinSHA256     string
	SNI           string
}

// NodeConfig — конфиг, который main передаёт ноде (без обращения к БД).
type NodeConfig struct {
	Transport     *hyconfig.Transport
	Port          int
	Users         map[string]string
	ObfsPassword  string
	MasqueradeURL string
	StatsSecret   string
	BandwidthUp   string
	BandwidthDown string
	Run           bool
	Cascade       *NodeCascadeClient // не nil только для node1
}

const hysteriaDownloadVersion = "v2.14.1"

// Status — текущее состояние hysteria2.
type Status struct {
	Installed bool
	Running   bool
	Version   string
	Port      int
}

// Manager управляет жизненным циклом hysteria2 как дочернего процесса.
type Manager struct {
	dataDir              string
	tlsMu                sync.RWMutex
	acme                 acmeControl
	managedCertPath      string
	managedKeyPath       string
	port                 int
	statsAddr, socksAddr string
	activePort           int
	db                   *db.DB
	logBuf               *logbuf.Buffer
	mu                   sync.Mutex
	srv                  *supervisor  // server-процесс
	clientSrv            *supervisor  // client-процесс (каскад, только на node1)
	currentCascade       *outboundCfg // сохраняется после ApplyNodeConfig, используется при Start/Reload
}

func New(dataDir string, port int, d *db.DB) *Manager {
	return NewWithPorts(dataDir, port, 9999, 1080, d)
}

func NewWithPorts(dataDir string, port, statsPort, socksPort int, d *db.DB) *Manager {
	return &Manager{dataDir: dataDir, port: port, db: d, logBuf: logbuf.New(),
		statsAddr: fmt.Sprintf("127.0.0.1:%d", statsPort), socksAddr: fmt.Sprintf("127.0.0.1:%d", socksPort)}
}

// LogBuf возвращает буфер логов hysteria2 (stdout/stderr дочернего процесса).
func (m *Manager) LogBuf() *logbuf.Buffer { return m.logBuf }

// Install скачивает pinned-бинарь hysteria2, если ещё не установлен.
func (m *Manager) Install(ctx context.Context) error {
	if m.isBinaryInstalled() {
		return nil
	}
	return m.downloadBinary(ctx)
}

// CheckPort skips the UDP listener already owned by this manager.
func (m *Manager) CheckPort(port int) error {
	if port < 1 || port > 65535 {
		return fmt.Errorf("нужен UDP-порт от 1 до 65535")
	}
	m.mu.Lock()
	ownsPort := m.srv != nil && m.srv.running() && m.activePort == port
	m.mu.Unlock()
	if ownsPort {
		return nil
	}
	return portcheck.CheckUDP(port)
}

func (m *Manager) Start() error {
	if !m.isBinaryInstalled() {
		return fmt.Errorf("hysteria2 не установлен, нажмите «Установить» сначала")
	}

	if m.db != nil {
		var count int64
		m.db.Model(&models.User{}).Where("is_active = ?", true).Count(&count)
		if count == 0 {
			return fmt.Errorf("нет активных пользователей — создайте хотя бы одного в разделе «Пользователи»")
		}
	}

	if !m.certExists() {
		pin, err := m.generateCert()
		if err != nil {
			return fmt.Errorf("генерация сертификата: %w", err)
		}
		_ = m.db.Model(&models.Server{}).Where("name = ?", "main").Update("cert_sha256", pin).Error
	}

	if err := m.ensureDefaults(); err != nil {
		return err
	}

	port := m.GetConfig().Port
	if err := m.CheckPort(port); err != nil {
		return err
	}
	if err := m.buildServerYAML(nil); err != nil {
		return fmt.Errorf("генерация server.yaml: %w", err)
	}

	m.mu.Lock()
	m.activePort = port
	if m.srv == nil {
		m.srv = newSupervisor(m.binaryPath(), m.serverYAMLPath(), m.logBuf)
	}
	srv := m.srv
	m.mu.Unlock()

	srv.start()
	if err := m.db.SetSetting(models.SettingHy2ManualStop, "0"); err != nil {
		return err
	}
	return m.db.SetSetting(models.SettingHy2Running, "1")
}

// Stop останавливает hysteria2.
func (m *Manager) Stop() error {
	m.mu.Lock()
	s := m.srv
	m.mu.Unlock()
	if s != nil {
		s.stop()
	}
	if m.db == nil {
		return nil
	}
	return m.db.SetSetting(models.SettingHy2Running, "0")
}

// StopManually persists the operator's choice across configuration syncs.
func (m *Manager) StopManually() error {
	if err := m.db.SetSetting(models.SettingHy2ManualStop, "1"); err != nil {
		return err
	}
	return m.Stop()
}

// IsRunning возвращает true, если супервизор активен.
func (m *Manager) IsRunning() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.srv != nil && m.srv.running()
}

// Status возвращает текущее состояние.
func (m *Manager) Status() Status {
	return Status{
		Installed: m.isBinaryInstalled(),
		Running:   m.IsRunning(),
		Version:   m.InstalledVersion(),
		Port:      m.GetConfig().Port,
	}
}

// GetConfig returns the effective configuration of the local server.
func (m *Manager) GetConfig() db.HysteriaConfig {
	if m.db == nil {
		return db.HysteriaConfig{Port: m.port, CertSHA256: m.CertSHA256()}
	}
	server := models.Server{Role: models.RoleMainNode1}
	_ = m.db.Where("name = ?", "main").First(&server).Error
	if server.Hy2Port == 0 {
		server.Hy2Port = m.port
	}
	config := m.db.HysteriaConfig(server)
	config.CertSHA256 = m.CertSHA256()
	return config
}

// ReloadConfig перезаписывает server.yaml и перезапускает процесс.
// Для нод (m.db == nil) ничего не делает — их конфиг управляется main-ом.
func (m *Manager) ReloadConfig() error {
	if m.db == nil {
		return nil
	}
	if m.IsRunning() {
		m.mu.Lock()
		s := m.srv
		m.mu.Unlock()
		if s != nil {
			s.stop()
		}
		return m.Start()
	}
	return m.buildServerYAML(nil)
}

// RegenerateCert создаёт новый self-signed сертификат.
func (m *Manager) RegenerateCert() (string, error) {
	pin, err := m.generateCert()
	if err != nil {
		return "", err
	}
	_ = m.db.Model(&models.Server{}).Where("name = ?", "main").Update("cert_sha256", pin).Error
	return pin, nil
}

// ensureDefaults создаёт настройки при первом запуске hysteria.
func (m *Manager) ensureDefaults() error {
	if obfs, _ := m.db.GetSetting(models.SettingObfsPassword); obfs == "" {
		if err := m.db.SetSetting(models.SettingObfsPassword, randomAlnum(30)); err != nil {
			return err
		}
	}
	if secret, _ := m.db.GetSetting(models.SettingStatsSecret); secret == "" {
		if err := m.db.SetSetting(models.SettingStatsSecret, randomHex(16)); err != nil {
			return err
		}
	}
	if masq, _ := m.db.GetSetting(models.SettingMasqueradeURL); masq == "" {
		if err := m.db.SetSetting(models.SettingMasqueradeURL, "https://news.ycombinator.com/"); err != nil {
			return err
		}
	}
	return nil
}

// CertSHA256 читает SHA-256 пин из cert.pem напрямую (без БД — нужно для нод).
func (m *Manager) CertSHA256() string {
	data, err := os.ReadFile(m.tlsCertPath())
	if err != nil {
		return ""
	}
	block, _ := pem.Decode(data)
	if block == nil {
		return ""
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return ""
	}
	hash := sha256.Sum256(cert.Raw)
	parts := make([]string, 32)
	for i, b := range hash {
		parts[i] = fmt.Sprintf("%02X", b)
	}
	return strings.Join(parts, ":")
}

// ApplyNodeConfig применяет конфиг от main на ноде (без БД).
// Скачивает бинарь и генерирует сертификат при первом запуске.
// Run=false означает "не запускай сервер", но каскадный клиент всё равно стартует если задан.
func (m *Manager) ApplyNodeConfig(ctx context.Context, nc NodeConfig) error {
	// Для любого запуска нужен бинарь и сертификат
	if nc.Port == 0 {
		nc.Port = m.port
	}
	if nc.Run {
		if err := m.CheckPort(nc.Port); err != nil {
			return err
		}
	}
	if nc.Run || nc.Cascade != nil {
		if !m.isBinaryInstalled() {
			if err := m.downloadBinary(ctx); err != nil {
				return fmt.Errorf("скачивание hysteria2: %w", err)
			}
		}
		if !m.certExists() {
			if _, err := m.generateCert(); err != nil {
				return fmt.Errorf("генерация сертификата: %w", err)
			}
		}
	}

	// Сохраняем каскад в менеджере — Start() и ReloadConfig() будут его использовать.
	m.mu.Lock()
	if nc.Cascade != nil {
		m.currentCascade = &outboundCfg{Addr: m.socksAddr, Exceptions: nc.Cascade.Exceptions, DefaultDirect: nc.Cascade.DefaultDirect, ExitID: nc.Cascade.ExitID}
	} else {
		m.currentCascade = nil
	}
	m.mu.Unlock()

	// ── Hysteria2 сервер ─────────────────────────────────────────────────────
	if nc.Run {
		var ob *outboundCfg
		if nc.Cascade != nil {
			ob = &outboundCfg{Addr: m.socksAddr, Exceptions: nc.Cascade.Exceptions, DefaultDirect: nc.Cascade.DefaultDirect, ExitID: nc.Cascade.ExitID}
		}
		if err := m.buildServerYAMLFromConfig(nc.Transport, nc.Port, nc.Users, nc.ObfsPassword, nc.MasqueradeURL, nc.StatsSecret, nc.BandwidthUp, nc.BandwidthDown, ob); err != nil {
			return fmt.Errorf("генерация server.yaml: %w", err)
		}
		m.mu.Lock()
		if m.srv != nil {
			m.srv.stop()
		}
		m.activePort = nc.Port
		m.srv = newSupervisor(m.binaryPath(), m.serverYAMLPath(), m.logBuf)
		srv := m.srv
		m.mu.Unlock()
		srv.start()
	} else {
		m.mu.Lock()
		s := m.srv
		m.srv = nil
		m.mu.Unlock()
		if s != nil {
			s.stop()
		}
	}

	// ── Каскадный клиент (node1 → node2) ─────────────────────────────────────
	// Запускается независимо от Run: клиент нужен даже когда нет юзеров.
	if nc.Cascade != nil {
		if err := m.buildClientYAML(*nc.Cascade); err != nil {
			return fmt.Errorf("генерация client.yaml: %w", err)
		}
		m.mu.Lock()
		if m.clientSrv != nil {
			m.clientSrv.stop()
		}
		m.clientSrv = newClientSupervisor(m.binaryPath(), m.clientYAMLPath(), m.logBuf)
		m.mu.Unlock()
		m.clientSrv.start()
	} else {
		m.mu.Lock()
		cs := m.clientSrv
		m.clientSrv = nil
		m.mu.Unlock()
		if cs != nil {
			cs.stop()
		}
	}
	return nil
}

func (m *Manager) serverYAMLPath() string {
	return filepath.Join(m.dataDir, "server.yaml")
}

func (m *Manager) clientYAMLPath() string {
	return filepath.Join(m.dataDir, "client.yaml")
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

const alnumAlphabet = "abcdefghijkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"

func randomAlnum(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = alnumAlphabet[int(b[i])%len(alnumAlphabet)]
	}
	return string(b)
}
