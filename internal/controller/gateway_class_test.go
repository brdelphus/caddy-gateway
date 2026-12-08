// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package controller

import (
	"slices"
	"testing"

	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
	"sigs.k8s.io/gateway-api/pkg/features"
)

func featureNames() []string {
	list := supportedFeatures()
	names := make([]string, 0, len(list))
	for _, f := range list {
		names = append(names, string(f.Name))
	}
	return names
}

func TestSupportedFeaturesIsSorted(t *testing.T) {
	names := featureNames()
	if !slices.IsSorted(names) {
		t.Fatalf("the Gateway API spec requires the feature list to be sorted, got %v", names)
	}
}

func TestSupportedFeaturesIncludesImplementedBehaviour(t *testing.T) {
	names := featureNames()

	// Features whose behaviour is implemented and covered by tests. If one of
	// these is missing, the GatewayClass is under-reporting what it can do.
	implemented := []features.FeatureName{
		features.SupportGateway,
		features.SupportHTTPRoute,
		features.SupportHTTPRoutePathRewrite, // ReplaceFullPath + ReplacePrefixMatch
		features.SupportHTTPRouteHostRewrite, // URLRewrite.Hostname -> upstream Host
		features.SupportHTTPRouteParentRefPort,
		features.SupportHTTPRouteNamedRouteRule,
		features.SupportHTTPRoute303RedirectStatusCode,
		features.SupportHTTPRoute307RedirectStatusCode,
		features.SupportHTTPRoute308RedirectStatusCode,
		features.SupportGatewayPort8080,
		features.SupportGatewayStaticAddresses,
		features.SupportGatewayAddressEmpty,
		features.SupportGatewayHTTPListenerIsolation,
		features.SupportHTTPRouteBackendTimeout,
		features.SupportHTTPRouteRetry,
		features.SupportHTTPRouteRetryConnectionError,
		features.SupportReferenceGrant,
		features.SupportGRPCRoute,
		features.SupportGRPCRouteNamedRouteRule,
		features.SupportBackendTLSPolicy,
		features.SupportListenerSet,
		features.SupportGatewayFrontendClientCertificateValidation,
		features.SupportGatewayFrontendClientCertificateValidationInsecureFallback,
		features.SupportHTTPRouteBackendRequestHeaderModification,
		features.SupportHTTPRouteCORS,
		features.SupportTLSRoute,
		features.SupportTLSRouteModeTerminate,
		features.SupportTLSRouteModeMixed,
		features.SupportTCPRoute,
		features.SupportUDPRoute,
	}

	for _, want := range implemented {
		if !slices.Contains(names, string(want)) {
			t.Errorf("feature %q is implemented but not advertised", want)
		}
	}
}

// TestSupportedFeaturesExcludesUnimplementedBehaviour keeps the list honest:
// advertising a feature we do not program makes conformance suites and users
// expect traffic that never works.
func TestSupportedFeaturesExcludesUnimplementedBehaviour(t *testing.T) {
	names := featureNames()

	notImplemented := []features.FeatureName{
		features.SupportHTTPRouteRequestMirror, // no mirror handler in Caddy
		features.SupportHTTPRouteRequestMultipleMirrors,
		features.SupportHTTPRouteRequestPercentageMirror,
		features.SupportHTTPRouteRequestTimeout, // no total request deadline in Caddy
		features.SupportMesh,
	}

	for _, unwanted := range notImplemented {
		if slices.Contains(names, string(unwanted)) {
			t.Errorf("feature %q is advertised but not implemented", unwanted)
		}
	}
}

func TestSupportedFeaturesHasNoDuplicates(t *testing.T) {
	seen := map[string]bool{}
	for _, name := range featureNames() {
		if seen[name] {
			t.Fatalf("feature %q is advertised twice", name)
		}
		seen[name] = true
	}
}

var _ = gatewayv1.FeatureName("")
