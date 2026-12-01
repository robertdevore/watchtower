package main

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net/url"
)

func cameraTLSConfig(endpoint *url.URL, caPEM string) (*tls.Config, error) {
	config := &tls.Config{MinVersion: tls.VersionTLS12, ServerName: endpoint.Hostname()}
	if caPEM == "" {
		return config, nil
	}
	if endpoint.Scheme != "https" && endpoint.Scheme != "rtsps" {
		return nil, errors.New("camera CA requires a TLS endpoint")
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM([]byte(caPEM)) {
		return nil, errors.New("camera CA does not contain a PEM certificate")
	}
	config.RootCAs = pool
	return config, nil
}
