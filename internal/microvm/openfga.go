//go:build linux || (darwin && cgo)

package microvm

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
)

var (
	ulid        = regexp.MustCompile("^[0-7][0-9A-HJKMNP-TV-Z]{25}$")
	bearer      = regexp.MustCompile("^[a-zA-Z0-9._~+/-]+=*$")
	errProvider = errors.New("authorization provider unavailable")
)

type OpenFGA struct {
	url, model, token          string
	client                     http.Client
	all, services, newServices chan struct{}
}

func validOrigin(endpoint string) bool {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || endpoint != "https://"+u.Host || strings.HasSuffix(u.Host, ":") || strings.Contains(u.Host, "%") {
		return false
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return false
		}
	}
	host := u.Hostname()
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.Is6() == strings.HasPrefix(u.Host, "[")
	}
	if len(host) > 253 || strings.HasPrefix(u.Host, "[") {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if !dnsLabel.MatchString(label) {
			return false
		}
	}
	return true
}

var dnsLabel = regexp.MustCompile("^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$")

func NewOpenFGA(endpoint, store, model, path string, roots *x509.CertPool) (*OpenFGA, error) {
	if !validOrigin(endpoint) || !ulid.MatchString(store) || !ulid.MatchString(model) || !filepath.IsAbs(path) {
		return nil, errors.New("invalid policy origin, IDs or token path")
	}
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, errors.New("cannot open policy token")
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		return nil, errors.New("expected private operator-owned policy token")
	}
	data, err := io.ReadAll(io.LimitReader(file, 4097))
	token := strings.TrimSuffix(string(data), "\n")
	if err != nil || len(data) > 4096 || !bearer.MatchString(token) {
		return nil, errors.New("invalid policy token")
	}
	transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}, MaxResponseHeaderBytes: 16384, DisableCompression: true, DisableKeepAlives: true}
	return &OpenFGA{url: endpoint + "/stores/" + store + "/check", model: model, token: token, client: http.Client{Timeout: checkLimit, Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, all: make(chan struct{}, 32), services: make(chan struct{}, 28), newServices: make(chan struct{}, 24)}, nil
}

type serviceChecks struct{ all, new chan struct{} }

func newChecks() *serviceChecks {
	return &serviceChecks{all: make(chan struct{}, 4), new: make(chan struct{}, 3)}
}

func (f *OpenFGA) check(ctx context.Context, d decision) (bool, error) {
	relation, object := "can_login", "sandbox:"+d.Sandbox
	var gates []chan struct{}
	if d.Service != "" {
		relation, object = "can_connect", "service:"+d.Sandbox+"/"+d.Service
		if d.checks == nil {
			return false, errProvider
		}
		// Leave one per-owner and four global service slots for renewals.
		if !d.renew {
			gates = append(gates, d.checks.new)
		}
		gates = append(gates, d.checks.all)
		if !d.renew {
			gates = append(gates, f.newServices)
		}
		gates = append(gates, f.services)
	}
	for _, gate := range append(gates, f.all) {
		select {
		case gate <- struct{}{}:
			defer func() { <-gate }()
		case <-ctx.Done():
			return false, errProvider
		}
	}
	body, err := json.Marshal(map[string]any{"authorization_model_id": f.model, "consistency": "HIGHER_CONSISTENCY", "tuple_key": map[string]string{"user": "user:" + d.Principal, "relation": relation, "object": object}})
	if err != nil {
		return false, errProvider
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, f.url, bytes.NewReader(body))
	if err != nil {
		return false, errProvider
	}
	req.Header.Set("Authorization", "Bearer "+f.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := f.client.Do(req)
	if err != nil {
		return false, errProvider
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false, errProvider
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16385))
	if err != nil || len(data) > 16384 {
		return false, errProvider
	}
	return parseDecision(data)
}

func parseDecision(data []byte) (bool, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return false, errProvider
	}
	var allowed, decision, resolution bool
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return false, errProvider
		}
		value, err := dec.Token()
		if err != nil {
			return false, errProvider
		}
		switch key {
		case "allowed":
			v, ok := value.(bool)
			if decision || !ok {
				return false, errProvider
			}
			allowed, decision = v, true
		case "resolution":
			// The REST gateway emits this empty legacy field alongside the decision.
			if resolution || value != "" {
				return false, errProvider
			}
			resolution = true
		default:
			return false, errProvider
		}
	}
	if !decision {
		return false, errProvider
	}
	if tok, err := dec.Token(); err != nil || tok != json.Delim('}') {
		return false, errProvider
	}
	if _, err := dec.Token(); err != io.EOF {
		return false, errProvider
	}
	return allowed, nil
}
