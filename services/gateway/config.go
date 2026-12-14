package main

import (
	"errors"
	"net"
	"net/netip"
	"strconv"
)

type config struct {
	listenAddr string
	db         database
}

func loadConfig(getenv func(string) string) (config, error) {
	allowNonLoopback := getenv("AGENTDOCK_ALLOW_NON_LOOPBACK")
	switch allowNonLoopback {
	case "", "false", "true":
	default:
		return config{}, errors.New("AGENTDOCK_ALLOW_NON_LOOPBACK must be true or false")
	}

	listenAddr := getenv("AGENTDOCK_LISTEN_ADDR")
	if listenAddr == "" {
		listenAddr = "127.0.0.1:8080"
	}
	host, port, err := net.SplitHostPort(listenAddr)
	if err != nil || !validPort(port) {
		return config{}, errors.New("AGENTDOCK_LISTEN_ADDR must be an IP address and valid port")
	}
	ip, err := netip.ParseAddr(host)
	if err != nil || ip.Zone() != "" {
		return config{}, errors.New("AGENTDOCK_LISTEN_ADDR must use a literal IP address")
	}
	if !ip.Unmap().IsLoopback() && allowNonLoopback != "true" {
		return config{}, errors.New("AGENTDOCK_LISTEN_ADDR must bind to loopback unless AGENTDOCK_ALLOW_NON_LOOPBACK=true")
	}

	db, err := newDatabase(getenv("AGENTDOCK_DATABASE_URL"))
	if err != nil {
		return config{}, err
	}
	return config{listenAddr: listenAddr, db: db}, nil
}

func validPort(port string) bool {
	number, err := strconv.ParseUint(port, 10, 16)
	return err == nil && number > 0
}
