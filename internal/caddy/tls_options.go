// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package caddy

import (
	"fmt"
	"sort"
	"strings"

	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"

	"github.com/butlergroup/caddy-gateway/internal/caddyv2/caddytls"
)

// Listener TLS options. Gateway API exposes
// `Gateway.spec.listeners[].tls.options` as a free-form map, where the keys and
// values are implementation-specific; these are the keys this controller
// understands. Anything else is an error instead of being silently dropped: an
// ignored TLS option changes the security posture of the listener without
// telling anyone.
const (
	// OptionTLSMinVersion sets the minimum TLS version accepted on the
	// listener. Accepts `1.0`, `1.1`, `1.2`, `1.3` (also `tls1.2`,
	// `VersionTLS12`, ...).
	OptionTLSMinVersion = "caddy.butlergroup.dev/tls-min-version"

	// OptionTLSMaxVersion sets the maximum TLS version accepted on the
	// listener.
	OptionTLSMaxVersion = "caddy.butlergroup.dev/tls-max-version"

	// OptionTLSCipherSuites is a comma-separated list of TLS 1.2 cipher suite
	// names (TLS 1.3 suites are not configurable).
	OptionTLSCipherSuites = "caddy.butlergroup.dev/tls-cipher-suites"

	// OptionTLSCurves is a comma-separated list of elliptic curves.
	OptionTLSCurves = "caddy.butlergroup.dev/tls-curves"

	// OptionTLSALPN is a comma-separated list of ALPN protocols, in
	// preference order.
	OptionTLSALPN = "caddy.butlergroup.dev/tls-alpn"

	// OptionTLSDefaultSNI sets the ServerName used when the ClientHello has no
	// SNI.
	OptionTLSDefaultSNI = "caddy.butlergroup.dev/tls-default-sni"
)

// tlsVersionAliases maps the accepted spellings of a TLS version onto the
// value Caddy stores in its JSON config.
var tlsVersionAliases = map[string]string{
	"1.0":          "tls1.0",
	"tls1.0":       "tls1.0",
	"tls10":        "tls1.0",
	"versiontls10": "tls1.0",
	"1.1":          "tls1.1",
	"tls1.1":       "tls1.1",
	"tls11":        "tls1.1",
	"versiontls11": "tls1.1",
	"1.2":          "tls1.2",
	"tls1.2":       "tls1.2",
	"tls12":        "tls1.2",
	"versiontls12": "tls1.2",
	"1.3":          "tls1.3",
	"tls1.3":       "tls1.3",
	"tls13":        "tls1.3",
	"versiontls13": "tls1.3",
}

// getTLSConnectionPolicy translates a listener's TLS options into a Caddy
// connection policy. Each listener gets its own Caddy server, so an
// un-matched policy applies to that listener only.
func getTLSConnectionPolicy(options map[gatewayv1.AnnotationKey]gatewayv1.AnnotationValue) (*caddytls.ConnectionPolicy, error) {
	if len(options) == 0 {
		return nil, nil
	}

	// Sorted keys keep validation errors stable between reconciles.
	keys := make([]string, 0, len(options))
	for key := range options {
		keys = append(keys, string(key))
	}
	sort.Strings(keys)

	policy := &caddytls.ConnectionPolicy{}
	for _, key := range keys {
		value := strings.TrimSpace(string(options[gatewayv1.AnnotationKey(key)]))
		if value == "" {
			return nil, fmt.Errorf("listener TLS option %q is empty", key)
		}

		switch key {
		case OptionTLSMinVersion:
			version, err := normalizeTLSVersion(value)
			if err != nil {
				return nil, fmt.Errorf("listener TLS option %q: %w", key, err)
			}
			policy.ProtocolMin = version
		case OptionTLSMaxVersion:
			version, err := normalizeTLSVersion(value)
			if err != nil {
				return nil, fmt.Errorf("listener TLS option %q: %w", key, err)
			}
			policy.ProtocolMax = version
		case OptionTLSCipherSuites:
			policy.CipherSuites = splitList(value)
		case OptionTLSCurves:
			policy.Curves = splitList(value)
		case OptionTLSALPN:
			policy.ALPN = splitList(value)
		case OptionTLSDefaultSNI:
			policy.DefaultSNI = value
		default:
			return nil, fmt.Errorf("unsupported listener TLS option %q", key)
		}
	}

	if policy.ProtocolMin != "" && policy.ProtocolMax != "" &&
		tlsVersionOrder(policy.ProtocolMin) > tlsVersionOrder(policy.ProtocolMax) {
		return nil, fmt.Errorf("listener TLS options set a minimum version (%s) above the maximum (%s)", policy.ProtocolMin, policy.ProtocolMax)
	}

	return policy, nil
}

// normalizeTLSVersion accepts the common spellings of a TLS version and
// returns the one Caddy expects.
func normalizeTLSVersion(value string) (string, error) {
	if version, ok := tlsVersionAliases[strings.ToLower(value)]; ok {
		return version, nil
	}
	return "", fmt.Errorf("unsupported TLS version %q", value)
}

// tlsVersionOrder ranks TLS versions so a min/max pair can be compared.
func tlsVersionOrder(version string) int {
	switch version {
	case "tls1.0":
		return 10
	case "tls1.1":
		return 11
	case "tls1.2":
		return 12
	case "tls1.3":
		return 13
	}
	return 0
}

// splitList parses a comma-separated option value.
func splitList(value string) []string {
	parts := strings.Split(value, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
