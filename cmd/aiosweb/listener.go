package main

import (
	"errors"
	"net"
	"strconv"
)

// A public loopback host explicitly opts into container networking. The caller
// must publish the container port on host loopback, as the supplied Compose does.
func webListener(address, publicHost string) (net.Listener, string, error) {
	if publicHost == "" {
		l, err := listener(address)
		if err != nil {
			return nil, "", err
		}
		return l, l.Addr().String(), nil
	}
	host, port, err := net.SplitHostPort(publicHost)
	ip := net.ParseIP(host)
	n, portErr := strconv.Atoi(port)
	if err != nil || ip == nil || !ip.IsLoopback() || portErr != nil || n < 1 || n > 65535 {
		return nil, "", errors.New("AIOS_WEB_PUBLIC_HOST requires a literal loopback IP and port")
	}
	bindHost, _, err := net.SplitHostPort(address)
	if err != nil || net.ParseIP(bindHost) == nil {
		return nil, "", errors.New("HTTP listener requires a literal IP")
	}
	l, err := net.Listen("tcp", address)
	return l, publicHost, err
}
