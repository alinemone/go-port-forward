package kube

import (
	"context"
	"reflect"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
)

func statefulPod(name string, phase corev1.PodPhase) *corev1.Pod {
	p := testPod(name, true, 0, time.Hour, phase)
	p.Spec.Hostname = name
	p.Spec.Subdomain = "mongo-headless"
	return p
}

func TestResolvePeersListsPerPodAddresses(t *testing.T) {
	cs := fakeAPI(
		dbService(),
		statefulPod("mongo-1", corev1.PodRunning),
		statefulPod("mongo-0", corev1.PodRunning),
		statefulPod("mongo-2", corev1.PodPending), // not running → not a peer
	)
	spec, err := ParseCommand("kubectl -n prod port-forward svc/db 27017:5432")
	if err != nil {
		t.Fatal(err)
	}
	_, _, peers, err := resolveTargetPeers(context.Background(), cs, "prod", spec, true)
	if err != nil {
		t.Fatal(err)
	}
	want := []Peer{
		{Pod: "mongo-0", Hosts: []string{"mongo-0.mongo-headless.prod.svc.cluster.local", "mongo-0.mongo-headless.prod.svc"}},
		{Pod: "mongo-1", Hosts: []string{"mongo-1.mongo-headless.prod.svc.cluster.local", "mongo-1.mongo-headless.prod.svc"}},
	}
	if !reflect.DeepEqual(peers, want) {
		t.Fatalf("peers = %v, want %v", peers, want)
	}
}

func TestResolvePeersEmptyForPlainPods(t *testing.T) {
	cs := fakeAPI(
		dbService(),
		testPod("a", true, 0, time.Hour, corev1.PodRunning),
		testPod("b", true, 0, time.Hour, corev1.PodRunning),
	)
	spec, err := ParseCommand("kubectl -n prod port-forward svc/db 5432:5432")
	if err != nil {
		t.Fatal(err)
	}
	_, _, peers, err := resolveTargetPeers(context.Background(), cs, "prod", spec, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(peers) != 0 {
		t.Fatalf("Deployment-style pods have no per-pod DNS, got %v", peers)
	}
}

func TestResolvePeersForBarePodTarget(t *testing.T) {
	other := statefulPod("redis-0", corev1.PodRunning)
	other.Spec.Subdomain = "redis-headless" // a different StatefulSet
	cs := fakeAPI(
		statefulPod("mongo-0", corev1.PodRunning),
		statefulPod("mongo-1", corev1.PodRunning),
		other,
	)
	spec, err := ParseCommand("kubectl -n prod port-forward pod/mongo-0 27017:pg")
	if err != nil {
		t.Fatal(err)
	}
	_, _, peers, err := resolveTargetPeers(context.Background(), cs, "prod", spec, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(peers) != 2 || peers[0].Pod != "mongo-0" || peers[1].Pod != "mongo-1" {
		t.Fatalf("peers = %v, want mongo-0 and mongo-1 only", peers)
	}
	// Without wantPeers, a bare pod target costs no extra list call.
	if _, _, peers, _ := resolveTargetPeers(context.Background(), cs, "prod", spec, false); peers != nil {
		t.Fatalf("expected no peers when not requested, got %v", peers)
	}
}
