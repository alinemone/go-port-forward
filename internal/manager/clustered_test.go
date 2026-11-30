package manager

import (
	"context"
	"fmt"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alinemone/go-port-forward/internal/kube"
	"github.com/alinemone/go-port-forward/internal/model"
)

func testPeers(n int) []kube.Peer {
	peers := make([]kube.Peer, n)
	for i := range peers {
		short := fmt.Sprintf("mongo-%d.mongo-headless.ns.svc", i)
		peers[i] = kube.Peer{Pod: fmt.Sprintf("mongo-%d", i), Hosts: []string{short + ".cluster.local", short}}
	}
	return peers
}

// clusterForward fakes a 3-member replica set. The main (service) tunnel
// reports its peers and binds the local port on its addresses; each member
// tunnel (a pod target) binds its dedicated IP on the container port.
type clusterForward struct {
	containerPort int
	members       int
	podTunnels    atomic.Int32
}

func (c *clusterForward) forward(ctx context.Context, spec kube.Spec, _ kube.Options, hooks kube.Hooks) error {
	addrs := spec.Addresses
	if len(addrs) == 0 {
		addrs = []string{"127.0.0.1"}
	}
	if spec.Kind == "pod" {
		c.podTunnels.Add(1)
	} else if hooks.Clustered != nil {
		hooks.Clustered(testPeers(c.members), []int{c.containerPort})
	}
	for _, a := range addrs {
		ln, err := net.Listen("tcp4", fmt.Sprintf("%s:%d", a, spec.Ports[0].Local))
		if err != nil {
			return err
		}
		defer ln.Close()
	}
	if hooks.Ready != nil {
		hooks.Ready()
	}
	<-ctx.Done()
	return nil
}

func warnings(s model.Service) (n int, text string) {
	for _, l := range s.Logs {
		if l.IsWarn {
			n++
			text = l.Message
		}
	}
	return n, text
}

func startClustered(t *testing.T, aliasOn bool) (*ServiceManager, *clusterForward) {
	t.Helper()
	cf := &clusterForward{containerPort: freePort(t), members: 3}
	m := newTestManager(t, cf.forward, map[string]string{
		"mongo": fmt.Sprintf("kubectl -n ns port-forward svc/mongo-headless %d:27017", freePort(t)),
	})
	if err := m.storage.SetHostAliasEnabled(aliasOn); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.StopAllServices)
	if err := m.StartService(context.Background(), "mongo"); err != nil {
		t.Fatal(err)
	}
	return m, cf
}

func TestClusteredAliasOffWarnsAndForwardsNoMembers(t *testing.T) {
	m, cf := startClustered(t, false)
	waitFor(t, "warning", func() bool { n, _ := warnings(stateOf(m, "mongo")); return n > 0 })

	n, text := warnings(stateOf(m, "mongo"))
	if n != 1 {
		t.Fatalf("expected one warning, got %d", n)
	}
	for _, want := range []string{"3 pods", "mongo-0.mongo-headless.ns.svc.cluster.local", "pf alias on"} {
		if !strings.Contains(text, want) {
			t.Errorf("warning %q missing %q", text, want)
		}
	}
	time.Sleep(200 * time.Millisecond)
	if got := cf.podTunnels.Load(); got != 0 {
		t.Fatalf("no member tunnels expected with aliases off, got %d", got)
	}
	if peers := stateOf(m, "mongo").Peers; len(peers) != 0 {
		t.Fatalf("no peers expected, got %v", peers)
	}
}

func TestClusteredAliasOnForwardsEveryMember(t *testing.T) {
	m, cf := startClustered(t, true)
	waitFor(t, "3 ready members", func() bool {
		peers := stateOf(m, "mongo").Peers
		if len(peers) != 3 {
			return false
		}
		for _, p := range peers {
			if !p.Ready {
				return false
			}
		}
		return true
	})

	peers := stateOf(m, "mongo").Peers
	seen := map[string]bool{}
	for i, p := range peers {
		if seen[p.IP] || p.IP == "" {
			t.Fatalf("member IPs must be distinct and set: %v", peers)
		}
		seen[p.IP] = true
		if want := fmt.Sprintf("mongo-%d.mongo-headless.ns.svc.cluster.local", i); p.Hosts[0] != want {
			t.Errorf("peer %d host = %q, want %q", i, p.Hosts[0], want)
		}
		// Each member really listens on its own IP, on the container port.
		conn, err := net.DialTimeout("tcp4", fmt.Sprintf("%s:%d", p.IP, cf.containerPort), time.Second)
		if err != nil {
			t.Fatalf("member %s not listening on %s:%d: %v", p.Pod, p.IP, cf.containerPort, err)
		}
		conn.Close()
	}
	if n, _ := warnings(stateOf(m, "mongo")); n != 0 {
		t.Fatalf("no warning expected with aliases on, got %d", n)
	}

	// Stopping the service closes every member listener.
	m.StopService("mongo")
	for _, p := range peers {
		if ln, err := net.Listen("tcp4", fmt.Sprintf("%s:%d", p.IP, cf.containerPort)); err != nil {
			t.Fatalf("member %s still bound after stop: %v", p.Pod, err)
		} else {
			ln.Close()
		}
	}
}

func TestClusteredElevationDeclinedDropsMembers(t *testing.T) {
	m, _ := startClustered(t, true)
	waitFor(t, "members up", func() bool { return len(stateOf(m, "mongo").Peers) == 3 })

	m.SetAliasesActive(false)

	if peers := stateOf(m, "mongo").Peers; len(peers) != 0 {
		t.Fatalf("members should be dropped, got %v", peers)
	}
	n, text := warnings(stateOf(m, "mongo"))
	if n != 1 || !strings.Contains(text, "couldn't update the hosts file") {
		t.Fatalf("expected the elevation warning, got %d: %q", n, text)
	}
}
