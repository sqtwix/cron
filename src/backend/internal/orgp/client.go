package orgp

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const baseURL = "https://transport.orgp.spb.ru/Portal/transport/internalapi/"

type Client struct {
	http     *http.Client
	base     string
	location *time.Location
	mu       sync.Mutex
	cooldown time.Time
}

func New(caFile string, loc *time.Location) (*Client, error) {
	roots, err := x509.SystemCertPool()
	if err != nil {
		return nil, err
	}
	rootPEM, err := os.ReadFile(caFile)
	if err != nil {
		return nil, err
	}
	if !roots.AppendCertsFromPEM(rootPEM) {
		return nil, fmt.Errorf("invalid ORGP CA PEM")
	}
	// ORGP sometimes sends only the leaf certificate. Accept its separately
	// supplied intermediate only after verifying it against the configured CA.
	intermediatePEM, err := os.ReadFile(filepath.Join(filepath.Dir(caFile), "orgp-sub.pem"))
	if err == nil {
		trusted := x509.NewCertPool()
		trusted.AppendCertsFromPEM(rootPEM)
		block, _ := pem.Decode(intermediatePEM)
		if block == nil || block.Type != "CERTIFICATE" {
			return nil, fmt.Errorf("invalid ORGP intermediate PEM")
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil || !cert.IsCA {
			return nil, fmt.Errorf("invalid ORGP intermediate certificate")
		}
		if _, err = cert.Verify(x509.VerifyOptions{Roots: trusted, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageAny}}); err != nil {
			return nil, fmt.Errorf("ORGP intermediate verification: %w", err)
		}
		roots.AddCert(cert)
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
	transport.ResponseHeaderTimeout = 30 * time.Second
	return &Client{http: &http.Client{Transport: transport, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" || req.URL.Host != "transport.orgp.spb.ru" || len(via) >= 5 {
			return fmt.Errorf("invalid ORGP redirect")
		}
		return nil
	}}, base: baseURL, location: loc}, nil
}
