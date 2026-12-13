package worker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/0xyz-exe/gorelay/internal/outbound"
	"github.com/0xyz-exe/gorelay/internal/signature"
	"github.com/0xyz-exe/gorelay/internal/store"
)

type Repository interface {
	ClaimDelivery(context.Context, time.Duration, int) (store.DeliveryJob, error)
	CompleteDelivery(context.Context, store.DeliveryJob, int, time.Duration, string, time.Time, bool) error
}
type Worker struct {
	Repo          Repository
	EncryptionKey []byte
	ClientTimeout time.Duration
	Lease         time.Duration
	BaseBackoff   time.Duration
	MaxBackoff    time.Duration
	MaxAttempts   int
	Now           func() time.Time
	Jitter        func() float64
	Transport     http.RoundTripper
}

func (w *Worker) Run(ctx context.Context) error {
	if w.Now == nil {
		w.Now = time.Now
	}
	if w.Jitter == nil {
		w.Jitter = func() float64 { return rand.Float64() }
	}
	if w.ClientTimeout <= 0 {
		w.ClientTimeout = 10 * time.Second
	}
	if w.Lease <= w.ClientTimeout {
		w.Lease = 2 * w.ClientTimeout
	}
	if w.BaseBackoff <= 0 {
		w.BaseBackoff = time.Second
	}
	if w.MaxBackoff <= 0 {
		w.MaxBackoff = time.Minute
	}
	if w.MaxAttempts <= 0 {
		w.MaxAttempts = 8
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		job, err := w.Repo.ClaimDelivery(ctx, w.Lease, w.MaxAttempts)
		if err != nil {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Second):
			}
			continue
		}
		if job.DeliveryID == "" {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(250 * time.Millisecond):
			}
			continue
		}
		w.deliver(ctx, job)
	}
}

func (w *Worker) deliver(ctx context.Context, job store.DeliveryJob) {
	if w.Now == nil {
		w.Now = time.Now
	}
	if w.Jitter == nil {
		w.Jitter = func() float64 { return rand.Float64() }
	}
	if w.BaseBackoff <= 0 {
		w.BaseBackoff = time.Second
	}
	if w.MaxBackoff <= 0 {
		w.MaxBackoff = time.Minute
	}
	if w.MaxAttempts <= 0 {
		w.MaxAttempts = 8
	}
	if w.ClientTimeout <= 0 {
		w.ClientTimeout = 10 * time.Second
	}
	started := w.Now()
	status := 0
	errorText := ""
	secret, err := store.DecryptSecret(w.EncryptionKey, job.SecretCiphertext)
	if err != nil {
		errorText = "endpoint secret unavailable"
	} else {
		reqCtx, cancel := context.WithTimeout(ctx, w.ClientTimeout)
		status, errorText = w.send(reqCtx, job, secret, started)
		cancel()
	}
	retry := retryable(status, nil) || (status == 0 && errorText != "")
	terminal := job.Attempt >= w.MaxAttempts || (!retry && (status < 200 || status >= 300))
	var next time.Time
	if retry && !terminal {
		next = w.Now().Add(RetryDelay(job.Attempt, w.BaseBackoff, w.MaxBackoff, w.Jitter()))
	}
	_ = w.Repo.CompleteDelivery(ctx, job, status, w.Now().Sub(started), errorText, next, terminal)
}

func (w *Worker) send(ctx context.Context, job store.DeliveryJob, secret []byte, now time.Time) (int, string) {
	u, err := url.Parse(job.URL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || (u.Port() != "" && u.Port() != "443") {
		return 0, "invalid endpoint URL"
	}
	transport := w.Transport
	if transport == nil {
		transport = &http.Transport{TLSHandshakeTimeout: 3 * time.Second, ResponseHeaderTimeout: w.ClientTimeout, DisableKeepAlives: true, DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			if network != "tcp" && network != "tcp4" && network != "tcp6" {
				return nil, errors.New("unsupported network")
			}
			host, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, err
			}
			if !strings.EqualFold(strings.TrimSuffix(host, "."), strings.TrimSuffix(u.Hostname(), ".")) {
				return nil, errors.New("host changed")
			}
			if network == "tcp4" && strings.Contains(host, ":") {
				return nil, errors.New("address family mismatch")
			}
			if network == "tcp6" && !strings.Contains(host, ":") {
				return nil, errors.New("address family mismatch")
			}
			ips, err := net.DefaultResolver.LookupIP(ctx, "ip", host)
			if err != nil {
				return nil, fmt.Errorf("DNS lookup failed")
			}
			for _, ip := range ips {
				if !publicIP(ip) {
					return nil, fmt.Errorf("non-public endpoint address")
				}
			}
			if len(ips) == 0 {
				return nil, fmt.Errorf("no endpoint addresses")
			}
			return (&net.Dialer{Timeout: w.ClientTimeout}).DialContext(ctx, network, net.JoinHostPort(ips[0].String(), port))
		}}
	}
	if t, ok := transport.(*http.Transport); ok {
		defer t.CloseIdleConnections()
	}
	client := &http.Client{Transport: transport, Timeout: w.ClientTimeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	ts := fmt.Sprint(now.Unix())
	signed := signature.Sign(secret, ts, job.Payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), strings.NewReader(string(job.Payload)))
	if err != nil {
		return 0, "request creation failed"
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-GoRelay-Delivery", job.DeliveryID)
	req.Header.Set("X-GoRelay-Timestamp", ts)
	req.Header.Set("X-GoRelay-Signature", signed)
	resp, err := client.Do(req)
	if err != nil {
		return 0, "outbound request failed"
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return resp.StatusCode, ""
	}
	return resp.StatusCode, fmt.Sprintf("endpoint returned HTTP %d", resp.StatusCode)
}

func publicIP(ip net.IP) bool { return outbound.PublicIP(ip) }
