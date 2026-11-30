package manager

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/alinemone/go-port-forward/internal/cert"
	"github.com/alinemone/go-port-forward/internal/kube"
	"github.com/alinemone/go-port-forward/internal/loopback"
	"github.com/alinemone/go-port-forward/internal/model"
	"github.com/alinemone/go-port-forward/internal/storage"
)

// shutdownGraceTimeout bounds how long stopping waits for a service's run loop
// to exit. Forwards stop promptly on cancel (their listeners close at once); the
// cap only matters if a tunnel is still mid-dial to an unreachable cluster. A
// var so tests can shrink it.
var shutdownGraceTimeout = 3 * time.Second

// forwardFunc runs one tunnel until ctx is cancelled or it breaks. A field on
// ServiceManager so tests can substitute a fake cluster.
type forwardFunc func(ctx context.Context, spec kube.Spec, opts kube.Options, hooks kube.Hooks) error

type runningService struct {
	name          string
	command       string
	spec          kube.Spec
	localPort     string
	mainPort      string
	iconEnabled   bool
	iconGlyph     string
	iconColor     string
	status        string
	lastError     string
	startTime     time.Time
	restartCount  int
	alias         string
	bindIP        string                 // dedicated loopback IP ("" = bound on localhost)
	clusterWarned bool                   // the clustered-target warning was already shown
	lastPeerCount int                    // clustered pods seen on the last resolve
	peers         map[string]*peerTunnel // member-pod tunnels, keyed by pod
	peerPorts     []int                  // container ports the member tunnels forward
	healthySince  time.Time
	lastRunStable bool
	logs          []model.LogEntry
	pod           string
	namespace     string
	kubeContext   string
	stats         *kube.Stats
	cancel        context.CancelFunc
	done          chan struct{}
	mu            sync.RWMutex
}

func (s *runningService) markHealthy() {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.status = model.StatusHealthy
	s.lastError = ""
	if s.healthySince.IsZero() {
		s.healthySince = time.Now()
	}
}

func (s *runningService) snapshot() model.Service {
	s.mu.RLock()
	defer s.mu.RUnlock()

	logsCopy := make([]model.LogEntry, len(s.logs))
	copy(logsCopy, s.logs)

	svc := model.Service{
		Name:         s.name,
		Command:      s.command,
		LocalPort:    s.localPort,
		MainPort:     s.mainPort,
		IconEnabled:  s.iconEnabled,
		IconGlyph:    s.iconGlyph,
		IconColor:    s.iconColor,
		Status:       s.status,
		LastError:    s.lastError,
		StartTime:    s.startTime,
		RestartCount: s.restartCount,
		Alias:        s.alias,
		BindIP:       s.bindIP,
		Peers:        s.peerAliasesLocked(),
		Logs:         logsCopy,

		Target:         s.spec.Target(),
		Context:        firstNonEmpty(s.kubeContext, s.spec.Context),
		Namespace:      firstNonEmpty(s.namespace, s.spec.Namespace),
		Pod:            s.pod,
		ConnectedSince: s.healthySince,
	}
	if s.stats != nil {
		svc.ActiveConns = s.stats.ActiveConns.Load()
		svc.TotalConns = s.stats.TotalConns.Load()
		svc.BytesIn = s.stats.BytesIn.Load()
		svc.BytesOut = s.stats.BytesOut.Load()
		svc.LastActivity = s.stats.LastActivity()
		svc.Latency = s.stats.Latency()
	}
	return svc
}

func (s *runningService) setError(message string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.lastError = message
	s.status = model.StatusError
}

func (s *runningService) appendLog(message string, isError bool) {
	message = strings.TrimSpace(message)
	if message == "" {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	s.logs = append(s.logs, model.LogEntry{
		Time:    time.Now(),
		Message: message,
		IsError: isError,
	})

	if len(s.logs) > 120 {
		s.logs = s.logs[len(s.logs)-120:]
	}
}

// appendWarn adds a log line rendered in the warning color.
func (s *runningService) appendWarn(message string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.logs = append(s.logs, model.LogEntry{Time: time.Now(), Message: message, IsWarn: true})
	if len(s.logs) > 120 {
		s.logs = s.logs[len(s.logs)-120:]
	}
}

func (s *runningService) clearLogs() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.logs = nil
}

// stop cancels the run loop and waits, bounded by shutdownGraceTimeout, for it
// to exit — by which point the tunnel's local listeners are closed.
func (s *runningService) stop() {
	s.mu.RLock()
	cancel, done := s.cancel, s.done
	s.mu.RUnlock()

	if cancel != nil {
		cancel()
	}
	if done != nil {
		select {
		case <-done:
		case <-time.After(shutdownGraceTimeout):
		}
	}

	// Member tunnels share the run-loop context, so they are already
	// cancelled; wait (bounded) for their listeners to close too.
	s.mu.Lock()
	peers := s.peers
	s.peers = nil
	s.peerPorts = nil
	s.mu.Unlock()
	deadline := time.After(shutdownGraceTimeout)
	for _, p := range peers {
		p.cancel()
		select {
		case <-p.done:
		case <-deadline:
			return
		}
	}
}

type ServiceManager struct {
	services    map[string]*runningService
	storage     *storage.Storage
	certManager *cert.Manager
	forward     forwardFunc
	// sharedPorts are local ports that several services of the launch set
	// forward. With host aliases on, every one of them gets a dedicated
	// loopback IP instead of localhost.
	sharedPorts map[int]bool
	// aliasesDown is set when aliases are on in config but the hosts file
	// couldn't be updated this session (see SetAliasesActive).
	aliasesDown atomic.Bool
	// portFree probes whether a port is still free on 127.0.0.1 (nil →
	// loopback.PortFree). A field so tests can fake a busy port.
	portFree func(port int) bool
	mu       sync.RWMutex
}

func NewServiceManager(st *storage.Storage) *ServiceManager {
	certMgr, err := cert.NewManager()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Warning: Failed to initialize certificate manager: %v\n", err)
		certMgr = nil
	}

	return &ServiceManager{
		services:    make(map[string]*runningService),
		storage:     st,
		certManager: certMgr,
		forward:     kube.Forward,
	}
}

func ValidateServiceName(name string) error {
	return ensureValidServiceName(name)
}

func ValidateCommand(command string) error {
	return ensureValidCommand(command)
}

var serviceNameRegex = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

func ensureValidServiceName(name string) error {
	if name == "" {
		return fmt.Errorf("service name cannot be empty")
	}
	if len(name) > 50 {
		return fmt.Errorf("service name too long (max 50 characters)")
	}
	if !serviceNameRegex.MatchString(name) {
		return fmt.Errorf("service name can only contain letters, numbers, hyphens, and underscores")
	}
	return nil
}

// ensureValidCommand accepts exactly the commands pf can run: a parseable
// `kubectl port-forward`. Nothing is handed to a shell, so there is no command
// blacklist to maintain.
func ensureValidCommand(command string) error {
	if command == "" {
		return fmt.Errorf("command cannot be empty")
	}
	if len(command) > 1000 {
		return fmt.Errorf("command too long (max 1000 characters)")
	}
	_, err := kube.ParseCommand(command)
	return err
}

func (m *ServiceManager) StartService(ctx context.Context, name string) error {
	if err := ensureValidServiceName(name); err != nil {
		return fmt.Errorf("invalid service name: %v", err)
	}

	command, err := m.storage.GetService(name)
	if err != nil {
		return err
	}
	spec, err := kube.ParseCommand(command)
	if err != nil {
		return fmt.Errorf("invalid command for service '%s': %v", name, err)
	}

	localPort := strconv.Itoa(spec.Ports[0].Local)
	mainPort := spec.Ports[0].Remote
	iconSet, iconEnabled, err := m.storage.IconSet()
	if err != nil {
		return err
	}
	icon := iconSet.ForPort(mainPort)
	aliasOn, _ := m.storage.HostAliasEnabled()

	svcCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	svc := &runningService{
		name:        name,
		command:     command,
		spec:        spec,
		stats:       &kube.Stats{},
		localPort:   localPort,
		mainPort:    mainPort,
		iconEnabled: iconEnabled,
		iconGlyph:   icon.Glyph,
		iconColor:   icon.Color,
		status:      model.StatusConnecting,
		startTime:   time.Now(),
		logs:        make([]model.LogEntry, 0),
		cancel:      cancel,
		done:        done,
	}

	// Decide the bind address and register under one lock, so two services
	// started at the same moment can't both claim localhost for one port.
	m.mu.Lock()
	if ip := m.dedicatedIPLocked(name, spec, aliasOn); ip != "" {
		svc.bindIP = ip
		svc.spec.Addresses = []string{ip}
	}
	m.services[name] = svc
	m.mu.Unlock()

	if svc.bindIP != "" {
		svc.appendLog(fmt.Sprintf("⇄ local port %s is shared — bound to dedicated loopback %s (not localhost)", localPort, svc.bindIP), false)
	}

	go func() {
		defer close(done)
		m.runServiceLoop(svcCtx, svc)
	}()

	return nil
}

// SetSharedPorts records the local ports shared by several services of the
// launch set. Called before the services start, so every service on such a
// port — not just the second one to start — moves to a dedicated loopback IP.
func (m *ServiceManager) SetSharedPorts(ports []string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sharedPorts = make(map[int]bool, len(ports))
	for _, p := range ports {
		if n, err := strconv.Atoi(strings.TrimSpace(p)); err == nil {
			m.sharedPorts[n] = true
		}
	}
}

// dedicatedIPLocked returns the loopback IP a starting service must bind
// instead of localhost, or "" to keep localhost. It only applies with host
// aliases on (that's what makes a dedicated IP reachable by name) and when the
// command doesn't pin its own --address. A service moves off localhost when any
// of its local ports is shared by the launch set, already held on localhost by
// another running service (e.g. one added later from the manage overlay), or
// busy on 127.0.0.1 because of some other program. Caller holds m.mu.
func (m *ServiceManager) dedicatedIPLocked(name string, spec kube.Spec, aliasOn bool) string {
	if !aliasOn || len(spec.Addresses) > 0 {
		return ""
	}

	onLocalhost := make(map[int]bool)
	taken := make(map[string]bool)
	for other, s := range m.services {
		if other == name {
			continue
		}
		s.mu.RLock()
		for _, p := range s.peers {
			if p.alive() {
				taken[p.ip] = true
			}
		}
		s.mu.RUnlock()
		if s.bindIP != "" {
			taken[s.bindIP] = true
			continue
		}
		for _, p := range s.spec.Ports {
			onLocalhost[p.Local] = true
		}
	}

	free := m.portFree
	if free == nil {
		free = loopback.PortFree
	}
	conflict := false
	for _, p := range spec.Ports {
		if m.sharedPorts[p.Local] || onLocalhost[p.Local] || !free(p.Local) {
			conflict = true
			break
		}
	}
	if !conflict {
		return ""
	}
	return loopback.ForName(name, func(ip string) bool { return taken[ip] })
}

func (m *ServiceManager) runServiceLoop(ctx context.Context, svc *runningService) {
	const baseBackoff = 2 * time.Second
	const maxBackoff = 30 * time.Second

	for isFirstRun := true; ; isFirstRun = false {
		if ctx.Err() != nil {
			return
		}
		if !isFirstRun {
			svc.mu.Lock()
			svc.restartCount = nextRestartCount(svc.restartCount, svc.lastRunStable)
			restartCount := svc.restartCount
			svc.mu.Unlock()

			backoff := baseBackoff * time.Duration(1<<uint(min(restartCount-1, 5)))
			if backoff > maxBackoff {
				backoff = maxBackoff
			}
			backoff += time.Duration(float64(backoff) * 0.1 * (rand.Float64()*2 - 1))

			svc.appendLog(
				fmt.Sprintf("━━━━ RECONNECTING (attempt #%d) in %.1fs ━━━━", restartCount, backoff.Seconds()),
				false,
			)

			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
			}
		}
		m.runServiceOnce(ctx, svc)
	}
}

func (m *ServiceManager) runServiceOnce(ctx context.Context, svc *runningService) {
	svc.mu.Lock()
	svc.status = model.StatusConnecting
	svc.lastError = ""
	svc.healthySince = time.Time{}
	svc.mu.Unlock()

	if svc.bindIP != "" {
		// macOS: give the elevated helper a moment to add the lo0 alias.
		loopback.WaitReady(ctx, svc.bindIP, 5*time.Second)
	}

	err := m.forward(ctx, svc.spec, m.forwardOptions(), kube.Hooks{
		Log:    svc.appendLog,
		Ready:  svc.markHealthy,
		Target: svc.setTarget,
		Stats:  svc.stats,
		Clustered: func(peers []kube.Peer, ports []int) {
			m.onClustered(ctx, svc, peers, ports)
		},
	})

	svc.mu.Lock()
	svc.lastRunStable = !svc.healthySince.IsZero() && time.Since(svc.healthySince) >= healthyResetThreshold
	svc.healthySince = time.Time{}
	svc.mu.Unlock()

	if ctx.Err() != nil {
		return
	}
	if err == nil {
		err = errors.New("port-forward ended unexpectedly")
	}
	svc.appendLog(err.Error(), true)
	svc.setError(normalizeErrorLine(err.Error()))
}

// forwardOptions reads the configured client certificate on every attempt, so
// a certificate added with `pf cert add` applies on the next reconnect.
func (m *ServiceManager) forwardOptions() kube.Options {
	if m.certManager == nil {
		return kube.Options{}
	}
	certConfig, ok := m.certManager.GetCertificate()
	if !ok {
		return kube.Options{}
	}
	return kube.Options{ClientCert: certConfig.CertPath, ClientKey: certConfig.KeyPath}
}

const healthyResetThreshold = 30 * time.Second

func nextRestartCount(prev int, lastRunStable bool) int {
	if lastRunStable {
		return 1
	}
	return prev + 1
}

func normalizeErrorLine(line string) string {
	line = strings.Join(strings.Fields(line), " ")
	if len(line) > 150 {
		line = line[:147] + "..."
	}
	return line
}

func (m *ServiceManager) StopService(name string) {
	m.mu.Lock()
	svc, exists := m.services[name]
	if !exists {
		m.mu.Unlock()
		return
	}
	delete(m.services, name)
	m.mu.Unlock()

	svc.stop()
}

func (m *ServiceManager) restartInPlace(ctx context.Context, name string) {
	m.mu.RLock()
	svc, exists := m.services[name]
	m.mu.RUnlock()

	if !exists {
		return
	}

	svc.stop()

	svcCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})

	svc.mu.Lock()
	svc.status = model.StatusConnecting
	svc.lastError = ""
	svc.startTime = time.Now()
	svc.restartCount = 0
	svc.cancel = cancel
	svc.done = done
	svc.mu.Unlock()

	go func() {
		defer close(done)
		m.runServiceLoop(svcCtx, svc)
	}()
}

func (m *ServiceManager) RestartService(ctx context.Context, name string) error {
	go m.restartInPlace(ctx, name)
	return nil
}

func (m *ServiceManager) RestartAllServices(ctx context.Context) {
	m.mu.RLock()
	names := make([]string, 0, len(m.services))
	for name := range m.services {
		names = append(names, name)
	}
	m.mu.RUnlock()

	for _, name := range names {
		go m.restartInPlace(ctx, name)
	}
}

func (m *ServiceManager) StartStoredService(ctx context.Context, name string) error {
	m.mu.RLock()
	_, exists := m.services[name]
	m.mu.RUnlock()

	if exists {
		return fmt.Errorf("service '%s' is already running", name)
	}

	if _, err := m.storage.GetService(name); err != nil {
		return fmt.Errorf("service '%s' not found in storage", name)
	}

	return m.StartService(ctx, name)
}

// StopAllServices cancels every running service at once and waits for them
// concurrently, so shutdown takes as long as the slowest single service rather
// than their sum.
func (m *ServiceManager) StopAllServices() {
	m.mu.Lock()
	services := make([]*runningService, 0, len(m.services))
	for _, svc := range m.services {
		services = append(services, svc)
	}
	m.services = make(map[string]*runningService)
	m.mu.Unlock()

	var wg sync.WaitGroup
	for _, svc := range services {
		wg.Add(1)
		go func() {
			defer wg.Done()
			svc.stop()
		}()
	}
	wg.Wait()
}

// NoteAlias surfaces, in a running service's log pane, that it is also reachable
// by one or more cluster/custom hostnames on its local port. Called only after
// the hosts-file entries are actually applied, so it never advertises an alias
// that isn't live. A no-op if the service isn't currently running or hosts is
// empty.
func (m *ServiceManager) NoteAlias(name string, hosts []string, localPort string) {
	if len(hosts) == 0 {
		return
	}
	m.mu.RLock()
	svc, exists := m.services[name]
	m.mu.RUnlock()
	if !exists {
		return
	}

	svc.mu.Lock()
	svc.alias = hosts[0] // primary hostname shown in the table / yanked with `y`
	svc.mu.Unlock()

	reachable := make([]string, len(hosts))
	for i, h := range hosts {
		reachable[i] = h + ":" + localPort
	}
	if svc.bindIP != "" {
		svc.appendLog("✓ cluster alias active ("+svc.bindIP+") — reachable at "+strings.Join(reachable, ", "), false)
		return
	}
	svc.appendLog("✓ cluster alias active — also reachable at "+strings.Join(reachable, ", "), false)
}

func (m *ServiceManager) ListServiceStates() []model.Service {
	m.mu.RLock()
	defer m.mu.RUnlock()

	states := make([]model.Service, 0, len(m.services))
	for _, svc := range m.services {
		states = append(states, svc.snapshot())
	}

	sort.Slice(states, func(i, j int) bool {
		return states[i].Name < states[j].Name
	})

	return states
}

// ClearLogs clears the in-memory log history. An empty service name clears the
// history for every running service; otherwise only the named service is
// affected. Process state and forwarding are left untouched.
func (m *ServiceManager) ClearLogs(serviceName string) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if serviceName != "" {
		if svc, ok := m.services[serviceName]; ok {
			svc.clearLogs()
		}
		return
	}

	for _, svc := range m.services {
		svc.clearLogs()
	}
}

func (s *runningService) setTarget(pod, namespace, kubeContext string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pod = pod
	s.namespace = namespace
	s.kubeContext = kubeContext
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
