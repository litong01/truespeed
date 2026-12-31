package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/litong01/truespeed/internal/helper"
)

func main() {
	defaultAddr, err := defaultListenAddress()
	if err != nil {
		log.Fatal(err)
	}
	trustedProxyCount, err := helper.TrustedProxyCountFromEnv()
	if err != nil {
		log.Fatal(err)
	}
	addr := flag.String("listen", defaultAddr, "TCP address to listen on")
	flag.Parse()

	listener, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatalf("listen on %s: %v", *addr, err)
	}

	server := &http.Server{
		Handler:           helper.NewHandlerWithTrustedProxyCount(trustedProxyCount),
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      2 * time.Minute,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	fmt.Printf("TrueSpeed helper listening on %s\n", listener.Addr())
	addresses, err := localAddresses()
	if err != nil {
		log.Printf("list local network addresses: %v", err)
	}
	port := strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)
	for _, address := range addresses {
		fmt.Printf("LAN address: http://%s\n", net.JoinHostPort(address, port))
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			log.Printf("shut down helper: %v", err)
		}
	}()

	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("serve requests: %v", err)
	}
}

func defaultListenAddress() (string, error) {
	port, configured := os.LookupEnv("PORT")
	return listenAddress(port, configured)
}

func listenAddress(port string, configured bool) (string, error) {
	if !configured {
		return ":8787", nil
	}
	portNumber, err := strconv.Atoi(port)
	if err != nil || portNumber < 1 || portNumber > 65535 {
		return "", fmt.Errorf("PORT must be a TCP port between 1 and 65535, got %q", port)
	}
	return net.JoinHostPort("", strconv.Itoa(portNumber)), nil
}

func localAddresses() ([]string, error) {
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}

	var addresses []string
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		ifaceAddresses, err := iface.Addrs()
		if err != nil {
			return addresses, fmt.Errorf("read addresses for %s: %w", iface.Name, err)
		}
		for _, address := range ifaceAddresses {
			ip, _, err := net.ParseCIDR(address.String())
			if err == nil && ip.To4() != nil {
				addresses = append(addresses, ip.String())
			}
		}
	}
	return addresses, nil
}
