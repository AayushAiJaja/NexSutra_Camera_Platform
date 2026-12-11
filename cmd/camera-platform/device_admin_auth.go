package main

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"net"
	"net/http"
	"strings"
)

type deviceCredentialAdminAuthorizer struct {
	tokenHash  [32]byte
	allowedIPs []*net.IPNet
}

func newDeviceCredentialAdminAuthorizer(token string, allowedCIDRs string) (*deviceCredentialAdminAuthorizer, error) {
	if len(token) < 32 || strings.TrimSpace(token) != token {
		return nil, errors.New("device credential admin token must contain at least 32 bytes")
	}
	var allowedIPs []*net.IPNet
	for _, raw := range strings.Split(allowedCIDRs, ",") {
		cidr := strings.TrimSpace(raw)
		if cidr == "" {
			continue
		}
		_, network, err := net.ParseCIDR(cidr)
		if err != nil {
			return nil, errors.New("camera device admin CIDR allowlist is invalid")
		}
		allowedIPs = append(allowedIPs, network)
	}
	if len(allowedIPs) == 0 {
		return nil, errors.New("camera device admin CIDR allowlist is required")
	}
	return &deviceCredentialAdminAuthorizer{tokenHash: sha256.Sum256([]byte(token)), allowedIPs: allowedIPs}, nil
}

func (a *deviceCredentialAdminAuthorizer) AuthorizeDeviceCredentialAdmin(_ context.Context, r *http.Request) (string, error) {
	if a == nil || r == nil {
		return "", errors.New("device credential administration is unavailable")
	}
	remoteHost, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return "", errors.New("device credential administration source is not allowed")
	}
	remoteIP := net.ParseIP(remoteHost)
	allowed := false
	for _, network := range a.allowedIPs {
		if remoteIP != nil && network.Contains(remoteIP) {
			allowed = true
			break
		}
	}
	if !allowed {
		return "", errors.New("device credential administration source is not allowed")
	}
	const prefix = "Bearer "
	header := r.Header.Get("Authorization")
	if len(header) <= len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
		return "", errors.New("device credential administration is unauthorized")
	}
	candidate := strings.TrimSpace(header[len(prefix):])
	if candidate == "" || strings.ContainsAny(candidate, " \t\r\n") {
		return "", errors.New("device credential administration is unauthorized")
	}
	hash := sha256.Sum256([]byte(candidate))
	if subtle.ConstantTimeCompare(hash[:], a.tokenHash[:]) != 1 {
		return "", errors.New("device credential administration is unauthorized")
	}
	return "device-admin-token", nil
}
