package manager

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/alinemone/go-port-forward/internal/kube"
	"github.com/alinemone/go-port-forward/internal/loopback"
	"github.com/alinemone/go-port-forward/internal/model"
)

// Clustered targets (MongoDB replica sets, Kafka brokers…) hand their clients
// a list of per-pod addresses — e.g. mongo-1.mongo-headless.ns.svc.cluster.local
// :27017 or kafka-0.kafka-brokers.ns.svc:9092 — and the client then dials each
// pod directly. A single port-forward to one pod can't serve that. So, with
// cluster-host aliases on, every member pod gets its own tunnel on its own
// dedicated loopback IP, listening on the pod's container port, and the
// reconciler maps the pod's advertised names to that IP in the hosts file.

// peerTunnel is one member pod's forward, owned by the service that found it.
type peerTunnel struct {
	pod    string
	ip     string
	hosts  []string
	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}
	ready  atomic.Bool
}

func (p *peerTunnel) alive() bool { return p.ctx.Err() == nil }

// SetAliasesActive tells the manager whether the hosts file is actually being
// managed this session. pf calls it with false when aliases are on in config
// but the hosts file couldn't be updated (elevation declined): per-pod tunnels
// would then be unreachable by name, so they're dropped and the user is warned.
func (m *ServiceManager) SetAliasesActive(active bool) {
	m.aliasesDown.Store(!active)
	if active {
		return
	}
	m.mu.RLock()
	services := make([]*runningService, 0, len(m.services))
	for _, s := range m.services {
		services = append(services, s)
	}
	m.mu.RUnlock()

	for _, svc := range services {
		svc.mu.Lock()
		had := len(svc.peers) > 0
		for _, p := range svc.peers {
			p.cancel()
		}
		svc.peers = nil
		svc.peerPorts = nil
		peerCount := svc.lastPeerCount
		svc.mu.Unlock()
		if had || peerCount > 1 {
			m.warnClustered(svc, peerCount, "")
		}
	}
}

// aliasesOn reports whether per-pod names can be made resolvable right now.
func (m *ServiceManager) aliasesOn() bool {
	if m.aliasesDown.Load() {
		return false
	}
	on, _ := m.storage.HostAliasEnabled()
	return on
}

// onClustered is the Clustered hook of a service's main tunnel. ctx is the
// service's run-loop context, so stopping or restarting the service also tears
// down its member tunnels.
func (m *ServiceManager) onClustered(ctx context.Context, svc *runningService, peers []kube.Peer, ports []int) {
	svc.mu.Lock()
	svc.lastPeerCount = len(peers)
	svc.mu.Unlock()

	if !m.aliasesOn() {
		example := "" // "" selects the elevation-declined wording
		if !m.aliasesDown.Load() && len(peers) > 0 && len(peers[0].Hosts) > 0 {
			example = peers[0].Hosts[0]
		}
		m.warnClustered(svc, len(peers), example)
		return
	}
	m.syncPeers(ctx, svc, peers, ports)
}

// syncPeers makes the service's member tunnels match peers: new pods get a
// tunnel on a fresh dedicated IP, pods that went away are stopped, and a change
// of container ports rebuilds them all.
func (m *ServiceManager) syncPeers(ctx context.Context, svc *runningService, peers []kube.Peer, ports []int) {
	m.mu.Lock()
	svc.mu.Lock()

	if !slices.Equal(svc.peerPorts, ports) {
		for _, p := range svc.peers {
			p.cancel()
		}
		svc.peers = nil
		svc.peerPorts = slices.Clone(ports)
	}
	if svc.peers == nil {
		svc.peers = make(map[string]*peerTunnel)
	}

	want := make(map[string]kube.Peer, len(peers))
	for _, p := range peers {
		want[p.Pod] = p
	}
	var stale []*peerTunnel
	for name, p := range svc.peers {
		// A tunnel from a previous run (restart in place) has a dead context and
		// is rebuilt under the current one.
		if _, ok := want[name]; !ok || !p.alive() {
			p.cancel()
			stale = append(stale, p)
			delete(svc.peers, name)
		}
	}

	taken := m.takenIPsLocked(svc)
	base := svc.spec
	namespace := firstNonEmpty(svc.namespace, svc.spec.Namespace)
	var started []*peerTunnel
	for _, peer := range peers {
		if _, ok := svc.peers[peer.Pod]; ok {
			continue
		}
		ip := loopback.ForName(svc.name+"#"+peer.Pod, func(ip string) bool { return taken[ip] })
		if ip == "" {
			continue
		}
		taken[ip] = true
		pctx, cancel := context.WithCancel(ctx)
		p := &peerTunnel{pod: peer.Pod, ip: ip, hosts: peer.Hosts, ctx: pctx, cancel: cancel, done: make(chan struct{})}
		svc.peers[peer.Pod] = p
		started = append(started, p)
	}
	svc.mu.Unlock()
	m.mu.Unlock()

	// Let the old listeners close before the new ones bind the same IPs.
	for _, p := range stale {
		select {
		case <-p.done:
		case <-time.After(shutdownGraceTimeout):
		}
	}
	for _, p := range started {
		spec := base
		spec.Kind = "pod"
		spec.Name = p.pod
		spec.Namespace = namespace
		spec.Addresses = []string{p.ip}
		spec.Ports = make([]kube.PortMapping, 0, len(ports))
		for _, port := range ports {
			spec.Ports = append(spec.Ports, kube.PortMapping{Local: port, Remote: strconv.Itoa(port)})
		}
		go m.runPeer(svc, p, spec)
	}

	if len(started) > 0 {
		svc.mu.RLock()
		total := len(svc.peers)
		svc.mu.RUnlock()
		svc.appendLog(fmt.Sprintf(
			"✓ cluster members forwarded: %d pods, each on its own loopback IP on port %s (e.g. %s) — replica-set / broker addresses resolve locally",
			total, joinInts(ports), started[0].hosts[0]), false)
	}
}

// runPeer keeps one member pod's tunnel up until its context ends. Only errors
// reach the service's log pane (prefixed with the pod), so a 7-broker cluster
// doesn't drown the main tunnel's output.
func (m *ServiceManager) runPeer(svc *runningService, p *peerTunnel, spec kube.Spec) {
	defer close(p.done)
	const baseBackoff, maxBackoff = 2 * time.Second, 30 * time.Second
	backoff := baseBackoff
	for p.ctx.Err() == nil {
		loopback.WaitReady(p.ctx, p.ip, 5*time.Second)
		var wasReady atomic.Bool
		err := m.forward(p.ctx, spec, m.forwardOptions(), kube.Hooks{
			Log: func(msg string, isErr bool) {
				if isErr {
					svc.appendLog("["+p.pod+"] "+msg, true)
				}
			},
			Ready: func() {
				wasReady.Store(true)
				p.ready.Store(true)
			},
		})
		p.ready.Store(false)
		if p.ctx.Err() != nil {
			return
		}
		if err == nil {
			err = errors.New("port-forward ended unexpectedly")
		}
		svc.appendLog("["+p.pod+"] "+normalizeErrorLine(err.Error()), true)
		if wasReady.Load() {
			backoff = baseBackoff
		} else {
			backoff = min(backoff*2, maxBackoff)
		}
		select {
		case <-p.ctx.Done():
			return
		case <-time.After(backoff):
		}
	}
}

// takenIPsLocked returns every loopback IP in use by any service or member
// tunnel, except svc's own members (they're being reconciled). Caller holds
// m.mu and svc.mu.
func (m *ServiceManager) takenIPsLocked(svc *runningService) map[string]bool {
	taken := make(map[string]bool)
	for _, s := range m.services {
		if s.bindIP != "" {
			taken[s.bindIP] = true
		}
		if s != svc {
			s.mu.RLock()
		}
		for _, p := range s.peers {
			if p.alive() {
				taken[p.ip] = true
			}
		}
		if s != svc {
			s.mu.RUnlock()
		}
	}
	return taken
}

// peerAliasesLocked lists the live member tunnels for the hosts-file
// reconciler. Caller holds s.mu.
func (s *runningService) peerAliasesLocked() []model.PeerAlias {
	if len(s.peers) == 0 {
		return nil
	}
	out := make([]model.PeerAlias, 0, len(s.peers))
	for _, p := range s.peers {
		if p.alive() {
			out = append(out, model.PeerAlias{Pod: p.pod, IP: p.ip, Hosts: slices.Clone(p.hosts), Ready: p.ready.Load()})
		}
	}
	slices.SortFunc(out, func(a, b model.PeerAlias) int {
		if a.Pod < b.Pod {
			return -1
		}
		if a.Pod > b.Pod {
			return 1
		}
		return 0
	})
	return out
}

// warnClustered tells the user, once per service, that the target is a
// clustered system whose clients dial every pod by its own name — which can't
// work locally right now. example is one pod address ("" when aliases are on
// in config but the hosts file couldn't be updated).
func (m *ServiceManager) warnClustered(svc *runningService, pods int, example string) {
	svc.mu.Lock()
	if svc.clusterWarned {
		svc.mu.Unlock()
		return
	}
	svc.clusterWarned = true
	target := svc.spec.Target()
	svc.mu.Unlock()

	if example == "" {
		svc.appendWarn(fmt.Sprintf(
			"⚠ %s is clustered (%d pods), but pf couldn't update the hosts file (elevation declined), "+
				"so MongoDB replica-set / Kafka clients can't reach the individual pods. Restart pf and accept the prompt.",
			target, pods))
		return
	}
	svc.appendWarn(fmt.Sprintf(
		"⚠ %s is clustered: %d pods with their own addresses (e.g. %s). "+
			"MongoDB replica-set / Kafka clients connect to each pod by that name, which only works locally "+
			"with cluster aliases — run 'pf alias on' and restart pf.",
		target, pods, example))
}

func joinInts(ns []int) string {
	out := ""
	for i, n := range ns {
		if i > 0 {
			out += ","
		}
		out += strconv.Itoa(n)
	}
	return out
}
