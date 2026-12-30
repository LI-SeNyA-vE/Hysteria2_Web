package hysteria

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"time"
)

// A retry stays failed until a new child answers a SOCKS5 greeting.
const (
	socksConnecting uint32 = iota
	socksReady
	socksFailed
)

type supervisor struct {
	binPath    string
	args       []string // аргументы процесса, например ["server","-c","server.yaml"]
	logWriter  io.Writer
	socksAddr  string
	socksState atomic.Uint32
	child      atomic.Pointer[os.Process] // identity changes even on automatic restarts
	mu         sync.Mutex
	done       chan struct{}
	isRunning  bool
	cancel     context.CancelFunc
}

func newSupervisor(binPath, configPath string, lw io.Writer) *supervisor {
	return &supervisor{binPath: binPath, args: []string{"server", "-c", configPath}, logWriter: lw}
}

func newClientSupervisor(binPath, configPath, socksAddr string, lw io.Writer) *supervisor {
	return &supervisor{binPath: binPath, args: []string{"client", "-c", configPath}, socksAddr: socksAddr, logWriter: newPrefixWriter("[client] ", lw)}
}

// Строки hysteria2 которые являются шумом и не несут полезной информации.
var noiseLines = []string{"client mode", "server mode"}

// filterWriter пропускает строки, содержащие любую из подстрок filters.
type filterWriter struct {
	dst     io.Writer
	filters []string
	buf     []byte
}

func newFilterWriter(dst io.Writer, filters []string) *filterWriter {
	return &filterWriter{dst: dst, filters: filters}
}

func (f *filterWriter) Write(b []byte) (int, error) {
	f.buf = append(f.buf, b...)
	sc := bufio.NewScanner(bytes.NewReader(f.buf))
	consumed := 0
	for sc.Scan() {
		raw := sc.Bytes()
		if !f.shouldFilter(raw) {
			line := append(raw, '\n')
			if _, err := f.dst.Write(line); err != nil {
				return consumed, err
			}
		}
		consumed += len(raw) + 1
	}
	if consumed > 0 && consumed <= len(f.buf) {
		f.buf = f.buf[consumed:]
	}
	return len(b), nil
}

func (f *filterWriter) shouldFilter(line []byte) bool {
	for _, s := range f.filters {
		if bytes.Contains(line, []byte(s)) {
			return true
		}
	}
	return false
}

// prefixWriter добавляет префикс к каждой строке вывода.
type prefixWriter struct {
	prefix []byte
	dst    io.Writer
	buf    []byte
}

func newPrefixWriter(prefix string, dst io.Writer) *prefixWriter {
	return &prefixWriter{prefix: []byte(prefix), dst: dst}
}

func (p *prefixWriter) Write(b []byte) (int, error) {
	p.buf = append(p.buf, b...)
	sc := bufio.NewScanner(bytes.NewReader(p.buf))
	consumed := 0
	for sc.Scan() {
		raw := sc.Bytes()
		line := p.injectPrefix(raw)
		line = append(line, '\n')
		if _, err := p.dst.Write(line); err != nil {
			return consumed, err
		}
		consumed += len(raw) + 1
	}
	if consumed > 0 && consumed <= len(p.buf) {
		p.buf = p.buf[consumed:]
	}
	return len(b), nil
}

// injectPrefix вставляет [client] после второго таба (после LEVEL) в формате hysteria2:
// "TIMESTAMP\tLEVEL\tMESSAGE" → "TIMESTAMP\tLEVEL\t[client] MESSAGE"
func (p *prefixWriter) injectPrefix(line []byte) []byte {
	tabs := 0
	for i, c := range line {
		if c == '\t' {
			tabs++
			if tabs == 2 {
				result := make([]byte, 0, len(line)+len(p.prefix))
				result = append(result, line[:i+1]...)
				result = append(result, p.prefix...)
				result = append(result, line[i+1:]...)
				return result
			}
		}
	}
	// Формат без табов — ставим в начало
	result := make([]byte, 0, len(line)+len(p.prefix))
	result = append(result, p.prefix...)
	result = append(result, line...)
	return result
}

func (s *supervisor) start() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.isRunning {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.isRunning = true
	done := make(chan struct{})
	s.done = done
	go func() {
		defer close(done)
		s.supervise(ctx)
	}()
}

func (s *supervisor) supervise(ctx context.Context) {
	defer s.socksState.Store(socksConnecting)
	backoff := time.Second
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		cmd := exec.Command(s.binPath, s.args...) //nolint:gosec
		out := io.MultiWriter(os.Stdout, newFilterWriter(s.logWriter, noiseLines))
		cmd.Stdout = out
		cmd.Stderr = out

		log.Printf("hysteria2: запуск (%v)", s.args)
		if err := s.startProcess(cmd); err != nil {
			if s.socksAddr != "" && ctx.Err() == nil {
				s.socksState.Store(socksFailed)
			}
			log.Printf("hysteria2 %v: не удалось запустить: %v, повтор через %v", s.args[0], err, backoff)
			select {
			case <-time.After(backoff):
			case <-ctx.Done():
				return
			}
			backoff = min(backoff*2, 30*time.Second)
			continue
		}

		s.child.Store(cmd.Process)
		err := s.waitProcess(ctx, cmd)
		s.child.Store(nil)
		if ctx.Err() != nil {
			log.Printf("hysteria2 %v: остановлен", s.args[0])
			return
		}
		if s.socksAddr != "" {
			s.socksState.Store(socksFailed)
		}
		if err != nil {
			log.Printf("hysteria2 %v: упал (%v), перезапуск через %v", s.args[0], err, backoff)
			select {
			case <-time.After(backoff):
			case <-ctx.Done():
				return
			}
			backoff = min(backoff*2, 30*time.Second)
		} else {
			log.Printf("hysteria2 %v: завершился штатно", s.args[0])
			backoff = time.Second
		}
	}
}

func (s *supervisor) startProcess(cmd *exec.Cmd) error {
	if s.socksAddr != "" {
		// Never mistake another SOCKS service already on this port for our child.
		ln, err := net.Listen("tcp4", s.socksAddr)
		if err != nil {
			return err
		}
		ln.Close()
	}
	return cmd.Start()
}

func (s *supervisor) waitProcess(ctx context.Context, cmd *exec.Cmd) error {
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	var probe <-chan time.Time
	if s.socksAddr != "" {
		probe = time.After(100 * time.Millisecond)
	}
	for {
		select {
		case <-ctx.Done():
			_ = cmd.Process.Kill()
			return <-done
		case err := <-done:
			return err
		case <-probe:
			if socksListening(ctx, s.socksAddr) {
				s.socksState.Store(socksReady)
				probe = nil // one successful greeting per child process
			} else {
				probe = time.After(500 * time.Millisecond)
			}
		}
	}
}

// Hysteria's local SOCKS5 listener accepts no-auth. No destination is contacted.
func socksListening(ctx context.Context, addr string) bool {
	d := net.Dialer{Timeout: 250 * time.Millisecond}
	conn, err := d.DialContext(ctx, "tcp4", addr)
	if err != nil {
		return false
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(250 * time.Millisecond))
	if _, err := conn.Write([]byte{5, 1, 0}); err != nil {
		return false
	}
	var reply [2]byte
	_, err = io.ReadFull(conn, reply[:])
	return err == nil && reply == [2]byte{5, 0}
}

func (s *supervisor) stop() {
	s.mu.Lock()
	if !s.isRunning {
		s.mu.Unlock()
		return
	}
	s.isRunning = false
	s.cancel()
	<-s.done
	s.mu.Unlock()
}

func (s *supervisor) running() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.isRunning
}
