package p2pnet

import (
	"testing"
)

func TestIsMeteredConnection(t *testing.T) {
	t.Setenv("OMNYXNET_METERED_CONNECTION", "true")
	if !IsMeteredConnection() {
		t.Fatal("expected metered connection to be detected")
	}

	t.Setenv("OMNYXNET_METERED_CONNECTION", "false")
	if IsMeteredConnection() {
		t.Fatal("expected unmetered connection to be detected")
	}
}

func TestGetRelayConfig(t *testing.T) {
	if got := len(GetRelayConfig(false)); got == 0 {
		t.Fatal("expected relay configuration options for unmetered mode")
	}
	if got := len(GetRelayConfig(true)); got == 0 {
		t.Fatal("expected relay configuration options for metered mode")
	}
}

func TestRelayResourcesForConnection(t *testing.T) {
	unmetered := relayResourcesForConnection(false)
	if unmetered.Limit == nil {
		t.Fatal("expected default relay limit in unmetered mode")
	}

	metered := relayResourcesForConnection(true)
	if metered.Limit == nil {
		t.Fatal("expected relay limit in metered mode")
	}
	if metered.Limit.Data >= unmetered.Limit.Data {
		t.Fatalf("expected metered relay data cap lower than default, got metered=%d default=%d", metered.Limit.Data, unmetered.Limit.Data)
	}
}

func TestNewResourceManager(t *testing.T) {
	rm, err := newResourceManager(false)
	if err != nil {
		t.Fatalf("newResourceManager(false) failed: %v", err)
	}
	if rm == nil {
		t.Fatal("expected resource manager")
	}
	if err := rm.Close(); err != nil {
		t.Fatalf("close unmetered resource manager failed: %v", err)
	}

	rm, err = newResourceManager(true)
	if err != nil {
		t.Fatalf("newResourceManager(true) failed: %v", err)
	}
	if rm == nil {
		t.Fatal("expected resource manager")
	}
	if err := rm.Close(); err != nil {
		t.Fatalf("close metered resource manager failed: %v", err)
	}
}

func TestIsMeteredConnectionInvalidValue(t *testing.T) {
	t.Setenv("OMNYXNET_METERED_CONNECTION", "not-a-bool")

	if IsMeteredConnection() {
		t.Fatal("expected invalid metered flag to default to false")
	}
}
