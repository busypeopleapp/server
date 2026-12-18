package turn

import (
	"crypto/tls"
	"fmt"
	"os"
	"sync"
	"time"
)

// certLoader gives the TLS certificate, read again when its files change
// (a renewal), so that no restart is needed.
type certLoader struct {
	certFile string
	keyFile  string

	mu       sync.Mutex
	cert     *tls.Certificate
	modified time.Time
}

// get is a tls.Config.GetCertificate: the certificate, read again when one
// of its files changed. A renewal that cannot be read keeps the previous
// certificate.
func (c *certLoader) get(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	modified, err := latestChange(c.certFile, c.keyFile)
	c.mu.Lock()
	defer c.mu.Unlock()
	if err == nil && (c.cert == nil || !modified.Equal(c.modified)) {
		cert, loadErr := tls.LoadX509KeyPair(c.certFile, c.keyFile)
		if loadErr == nil {
			c.cert, c.modified = &cert, modified
		} else if c.cert == nil {
			return nil, fmt.Errorf("failed to read the TURN TLS certificate: %w", loadErr)
		}
	}
	if c.cert == nil {
		return nil, fmt.Errorf("failed to read the TURN TLS certificate: %w", err)
	}
	return c.cert, nil
}

// latestChange is the last time one of the files changed.
func latestChange(files ...string) (time.Time, error) {
	var latest time.Time
	for _, f := range files {
		info, err := os.Stat(f)
		if err != nil {
			return time.Time{}, err
		}
		if info.ModTime().After(latest) {
			latest = info.ModTime()
		}
	}
	return latest, nil
}
