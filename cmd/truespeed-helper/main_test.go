package main

import "testing"

func TestDefaultListenAddressUsesPortEnvironment(t *testing.T) {
	t.Setenv("PORT", "8080")
	got, err := defaultListenAddress()
	if err != nil {
		t.Fatalf("defaultListenAddress() error = %v", err)
	}
	if got != ":8080" {
		t.Fatalf("defaultListenAddress() = %q, want :8080", got)
	}
}

func TestListenAddressUsesLocalDefaultWhenPortUnset(t *testing.T) {
	got, err := listenAddress("", false)
	if err != nil {
		t.Fatalf("listenAddress() error = %v", err)
	}
	if got != ":8787" {
		t.Fatalf("listenAddress() = %q, want :8787", got)
	}
}

func TestListenAddressRejectsInvalidPort(t *testing.T) {
	for _, port := range []string{"not-a-port", "0", "65536"} {
		t.Run(port, func(t *testing.T) {
			if _, err := listenAddress(port, true); err == nil {
				t.Fatalf("listenAddress(%q, true), want error", port)
			}
		})
	}
}

func TestListenAddressRejectsEmptyConfiguredPort(t *testing.T) {
	if _, err := listenAddress("", true); err == nil {
		t.Fatal("listenAddress with empty configured PORT, want error")
	}
}
