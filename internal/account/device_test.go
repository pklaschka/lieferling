package account

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// github serves the two device-flow endpoints; polls are answered in turn.
func deviceServer(t *testing.T, verify string, polls ...string) (*Client, *[]time.Duration) {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept") != "application/json" || r.ParseForm() != nil || r.Form.Get("client_id") != "cid" {
			t.Errorf("bad request %s %v", r.URL.Path, r.Form)
		}
		switch r.URL.Path {
		case "/login/device/code":
			if r.Form.Get("scope") != "repo" {
				t.Errorf("scope %q", r.Form.Get("scope"))
			}
			uri := strings.ReplaceAll(verify, "{srv}", srv.URL)
			w.Write([]byte(`{"device_code":"dc","user_code":"WDJB-MJHT","verification_uri":"` + uri + `","expires_in":900,"interval":5}`))
		case "/login/oauth/access_token":
			if r.Form.Get("device_code") != "dc" || r.Form.Get("grant_type") != "urn:ietf:params:oauth:grant-type:device_code" {
				t.Errorf("poll %v", r.Form)
			}
			if len(polls) == 0 {
				t.Fatal("polled too often")
			}
			p := polls[0]
			polls = polls[1:]
			if p == "drop" {
				hj, _ := w.(http.Hijacker)
				conn, _, _ := hj.Hijack()
				conn.Close()
				return
			}
			w.Write([]byte(p))
		}
	}))
	t.Cleanup(srv.Close)
	var waits []time.Duration
	return &Client{GitHubWeb: srv.URL, ClientID: "cid", Sleep: func(ctx context.Context, d time.Duration) error {
		waits = append(waits, d)
		return ctx.Err()
	}}, &waits
}

func TestDeviceFlow(t *testing.T) {
	c, waits := deviceServer(t, "{srv}/login/device",
		`{"error":"authorization_pending"}`, "drop", `{"error":"slow_down","interval":10}`,
		`{"error":"slow_down"}`, `{"access_token":"gho_x","token_type":"bearer"}`)
	d, err := c.RequestCode(context.Background())
	if err != nil || d.UserCode != "WDJB-MJHT" || d.Interval != 5*time.Second {
		t.Fatalf("%+v %v", d, err)
	}
	tok, err := c.WaitForToken(context.Background(), d)
	if err != nil || tok != "gho_x" {
		t.Fatalf("%q %v", tok, err)
	}
	want := []time.Duration{5, 5, 5, 10, 15}
	for i := range want {
		want[i] *= time.Second
	}
	if len(*waits) != len(want) {
		t.Fatalf("waits %v", *waits)
	}
	for i := range want {
		if (*waits)[i] != want[i] {
			t.Errorf("waits %v, want %v", *waits, want)
			break
		}
	}
}

func TestDeviceFlowEnds(t *testing.T) {
	for answer, want := range map[string]error{
		`{"error":"expired_token"}`:        ErrCodeExpired,
		`{"error":"access_denied"}`:        ErrRefused,
		`{"error":"device_flow_disabled"}`: ErrDeviceFlow,
	} {
		c, _ := deviceServer(t, "{srv}/login/device", answer)
		d, err := c.RequestCode(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.WaitForToken(context.Background(), d); !errors.Is(err, want) {
			t.Errorf("%s: %v", answer, err)
		}
	}
}

func TestDeviceFlowLimits(t *testing.T) {
	c, _ := deviceServer(t, "https://evil.example/login/device")
	if _, err := c.RequestCode(context.Background()); err == nil {
		t.Error("foreign verification address accepted")
	}
	c, _ = deviceServer(t, "{srv}/login/device")
	d, _ := c.RequestCode(context.Background())
	d.ExpiresAt = time.Now().Add(-time.Second)
	if _, err := c.WaitForToken(context.Background(), d); !errors.Is(err, ErrCodeExpired) {
		t.Errorf("local expiry: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.WaitForToken(ctx, d); !errors.Is(err, context.Canceled) {
		t.Errorf("cancel: %v", err)
	}
	if _, err := (&Client{}).RequestCode(context.Background()); !errors.Is(err, ErrNoClientID) && GitHubClientID == "" {
		t.Errorf("no client ID: %v", err)
	}
}
