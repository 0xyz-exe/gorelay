package worker

import (
	"context"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/0xyz-exe/gorelay/internal/signature"
	"github.com/0xyz-exe/gorelay/internal/store"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type captureRepo struct {
	job      store.DeliveryJob
	status   int
	duration time.Duration
	message  string
	retryAt  time.Time
	terminal bool
	calls    int
}

func (r *captureRepo) ClaimDelivery(context.Context, time.Duration, int) (store.DeliveryJob, error) {
	return r.job, nil
}
func (r *captureRepo) CompleteDelivery(_ context.Context, _ store.DeliveryJob, s int, d time.Duration, m string, n time.Time, t bool) error {
	r.calls++
	r.status = s
	r.duration = d
	r.message = m
	r.retryAt = n
	r.terminal = t
	return nil
}

func TestSSRFAddressClassifications(t *testing.T) {
	for _, raw := range []string{"127.0.0.1", "10.0.0.1", "169.254.169.254", "::1", "::ffff:127.0.0.1", "224.0.0.1", "0.0.0.0", "100.64.0.1", "198.18.0.1"} {
		if publicIP(net.ParseIP(raw)) {
			t.Errorf("accepted non-public %s", raw)
		}
	}
	if !publicIP(net.ParseIP("8.8.8.8")) {
		t.Fatal("rejected public IPv4")
	}
}

func TestOutboundSendHMACAndRedirectDisabled(t *testing.T) {
	secret := []byte("unit-test-secret")
	body := []byte(`{"event":"ok"}`)
	called := false
	rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		called = true
		b, _ := io.ReadAll(r.Body)
		ts := r.Header.Get("X-GoRelay-Timestamp")
		if r.Header.Get("X-GoRelay-Signature") != signature.Sign(secret, ts, b) {
			t.Errorf("signature mismatch")
		}
		return &http.Response{StatusCode: http.StatusTemporaryRedirect, Header: http.Header{"Location": []string{"http://127.0.0.1/steal"}}, Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
	})
	w := &Worker{ClientTimeout: time.Second, Transport: rt}
	status, msg := w.send(context.Background(), store.DeliveryJob{DeliveryID: "delivery-1", URL: "https://hooks.example.test/", Payload: body}, secret, time.Unix(123, 0))
	if !called || status != http.StatusTemporaryRedirect || msg == "" {
		t.Fatalf("called=%v status=%d msg=%s", called, status, msg)
	}
}

func TestDeliveryCompletesAttemptFailureSafely(t *testing.T) {
	r := &captureRepo{job: store.DeliveryJob{DeliveryID: "d", Attempt: 3}}
	w := &Worker{Repo: r, Now: func() time.Time { return time.Unix(100, 0) }, Jitter: func() float64 { return 0 }, BaseBackoff: time.Second, MaxBackoff: time.Minute, MaxAttempts: 3}
	w.deliver(context.Background(), r.job)
	if r.calls != 1 || !r.terminal {
		t.Fatalf("calls=%d terminal=%v", r.calls, r.terminal)
	}
	if r.message != "endpoint secret unavailable" {
		t.Fatalf("unsafe error %q", r.message)
	}
}
