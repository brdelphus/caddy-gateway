// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright (c) 2024 Matthew Penner

package caddy

import (
	"context"
	"encoding/base64"
	"encoding/pem"

	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
	gatewayv1beta1 "sigs.k8s.io/gateway-api/apis/v1beta1"

	gateway "github.com/butlergroup/caddy-gateway/internal"
	"github.com/butlergroup/caddy-gateway/internal/caddyv2/caddytls"
)

// getCertKeyPEMPair .
// TODO: document
func (i *Input) getCertKeyPEMPair(ctx context.Context, ref gatewayv1.SecretObjectReference) (caddytls.CertKeyPEMPair, error) {
	if !gateway.IsSecret(ref) {
		return caddytls.CertKeyPEMPair{}, nil
	}

	// TODO: validate ReferenceGrant (or ensure that it has already been validated)
	secret := &corev1.Secret{}
	if err := i.Client.Get(
		ctx,
		client.ObjectKey{
			Namespace: gateway.NamespaceDerefOr(ref.Namespace, i.Gateway.Namespace),
			Name:      string(ref.Name),
		},
		secret,
	); err != nil {
		return caddytls.CertKeyPEMPair{}, err
	}

	// TODO: better name matching, for now use the names that cert-manager uses.
	cert, ok := secret.Data["tls.crt"]
	if !ok {
		return caddytls.CertKeyPEMPair{}, nil
	}
	key, ok := secret.Data["tls.key"]
	if !ok {
		return caddytls.CertKeyPEMPair{}, nil
	}
	return caddytls.CertKeyPEMPair{
		CertificatePEM: string(cert),
		KeyPEM:         string(key),
	}, nil
}

// getCAPool .
// TODO: document
func (i *Input) getCAPool(ctx context.Context, namespace string, ref gatewayv1beta1.LocalObjectReference) ([]byte, error) {
	// The reference is local to the BackendTLSPolicy, so the object lives in the
	// policy's namespace. Used to look in the Gateway's namespace, where nothing
	// a route owner creates ever shows up.
	if namespace == "" {
		namespace = i.Gateway.Namespace
	}
	switch {
	case gateway.IsLocalConfigMap(ref):
		configMap := &corev1.ConfigMap{}
		if err := i.Client.Get(
			ctx,
			client.ObjectKey{
				Namespace: namespace,
				Name:      string(ref.Name),
			},
			configMap,
		); err != nil {
			return nil, err
		}
		// TODO: BinaryData too?
		certs, ok := configMap.Data["ca.crt"]
		if !ok {
			return nil, nil
		}
		return []byte(certs), nil
	case gateway.IsLocalSecret(ref):
		// Implementation-specific: support Secrets
		secret := &corev1.Secret{}
		if err := i.Client.Get(
			ctx,
			client.ObjectKey{
				Namespace: namespace,
				Name:      string(ref.Name),
			},
			secret,
		); err != nil {
			return nil, err
		}
		certs, ok := secret.Data["ca.crt"]
		if !ok {
			return nil, nil
		}
		return certs, nil
	default:
		return nil, nil
	}
}

// applyFrontendValidation programs gateway.spec.tls.frontend: mutual TLS on the
// downstream side of this listener. The core support level is a ConfigMap
// holding `ca.crt`; extra references and kinds go through the same path.
func (i *Input) applyFrontendValidation(policy *caddytls.ConnectionPolicy, l gatewayv1.Listener) error {
	if l.TLS == nil || i.Gateway.Spec.TLS == nil || i.Gateway.Spec.TLS.Frontend == nil {
		return nil
	}

	// A per-port entry overrides the default for listeners on that port.
	frontend := i.Gateway.Spec.TLS.Frontend
	config := frontend.Default
	for _, perPort := range frontend.PerPort {
		if perPort.Port == l.Port {
			config = perPort.TLS
			break
		}
	}
	if config.Validation == nil || len(config.Validation.CACertificateRefs) == 0 {
		return nil
	}

	var certs []string
	for _, ref := range config.Validation.CACertificateRefs {
		namespace := i.Gateway.Namespace
		if ref.Namespace != nil {
			namespace = string(*ref.Namespace)
		}
		pemCerts, err := i.getCAPool(context.Background(), namespace, gatewayv1.LocalObjectReference{
			Group: ref.Group,
			Kind:  ref.Kind,
			Name:  ref.Name,
		})
		if err != nil {
			return err
		}
		for len(pemCerts) > 0 {
			var block *pem.Block
			block, pemCerts = pem.Decode(pemCerts)
			if block == nil {
				break
			}
			if block.Type != "CERTIFICATE" || len(block.Headers) != 0 {
				continue
			}
			certs = append(certs, base64.StdEncoding.EncodeToString(block.Bytes))
		}
	}
	if len(certs) == 0 {
		return nil
	}

	// AllowValidOnly (the documented default) means the client must present a
	// certificate that chains to the configured CA. AllowInsecureFallback asks
	// for one but accepts the connection regardless, which is Caddy's "request".
	mode := "require_and_verify"
	if config.Validation.Mode == gatewayv1.AllowInsecureFallback {
		mode = "request"
	}

	policy.ClientAuthentication = &caddytls.ClientAuthentication{
		CA:   caddytls.InlineCAPool{TrustedCACerts: certs},
		Mode: mode,
	}
	return nil
}
