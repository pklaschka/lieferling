package account

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// DeviceCode is a sign-in the user has to confirm in the browser.
type DeviceCode struct {
	UserCode        string // WDJB-MJHT
	VerificationURI string // https://github.com/login/device
	ExpiresAt       time.Time
	Interval        time.Duration
	deviceCode      string
}

var (
	ErrCodeExpired = errors.New("the code expired before it was confirmed")
	ErrRefused     = errors.New("the sign-in was refused in the browser")
	ErrDeviceFlow  = errors.New("GitHub does not offer the device flow for this app")
	ErrNoClientID  = errors.New("this Lieferling has no GitHub app to sign in with; use a token")
)

// RequestCode asks GitHub for a code to show the user.
func (c *Client) RequestCode(ctx context.Context) (DeviceCode, error) {
	if c.clientID() == "" {
		return DeviceCode{}, ErrNoClientID
	}
	var ans struct {
		DeviceCode      string `json:"device_code"`
		UserCode        string `json:"user_code"`
		VerificationURI string `json:"verification_uri"`
		ExpiresIn       int    `json:"expires_in"`
		Interval        int    `json:"interval"`
		Error           string `json:"error"`
		Description     string `json:"error_description"`
	}
	err := c.post(ctx, "/login/device/code", url.Values{"client_id": {c.clientID()}, "scope": {githubScope}}, &ans)
	if err != nil {
		return DeviceCode{}, err
	}
	if ans.Error != "" {
		return DeviceCode{}, fmt.Errorf("%w: %s", ErrDeviceFlow, describe(ans.Error, ans.Description))
	}
	if ans.DeviceCode == "" || ans.UserCode == "" {
		return DeviceCode{}, errors.New("GitHub sent no code")
	}
	// the app is about to open this address: only GitHub's own pages
	if !strings.HasPrefix(ans.VerificationURI, c.githubWeb()+"/") {
		return DeviceCode{}, fmt.Errorf("GitHub sent an unexpected address: %q", ans.VerificationURI)
	}
	d := DeviceCode{
		UserCode: ans.UserCode, VerificationURI: ans.VerificationURI, deviceCode: ans.DeviceCode,
		ExpiresAt: time.Now().Add(time.Duration(max(ans.ExpiresIn, 60)) * time.Second),
		Interval:  time.Duration(max(ans.Interval, 5)) * time.Second,
	}
	return d, nil
}

// WaitForToken polls until the user confirmed, refused, or the code
// expired. A cancelled ctx ends the wait at once with ctx.Err(). A network
// error during a poll is not fatal: it waits and asks again.
func (c *Client) WaitForToken(ctx context.Context, d DeviceCode) (string, error) {
	interval := d.Interval
	for {
		if err := c.sleep(ctx, interval); err != nil {
			return "", err
		}
		if !time.Now().Before(d.ExpiresAt) {
			return "", ErrCodeExpired
		}
		var ans struct {
			AccessToken string `json:"access_token"`
			Error       string `json:"error"`
			Description string `json:"error_description"`
			Interval    int    `json:"interval"`
		}
		err := c.post(ctx, "/login/oauth/access_token", url.Values{
			"client_id":   {c.clientID()},
			"device_code": {d.deviceCode},
			"grant_type":  {"urn:ietf:params:oauth:grant-type:device_code"},
		}, &ans)
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if err != nil {
			continue // offline for a moment: the code is still good
		}
		switch ans.Error {
		case "":
			if ans.AccessToken == "" {
				return "", errors.New("GitHub sent no token")
			}
			return ans.AccessToken, nil
		case "authorization_pending":
		case "slow_down":
			if ans.Interval > 0 {
				interval = time.Duration(ans.Interval) * time.Second
			} else {
				interval += 5 * time.Second
			}
		case "expired_token":
			return "", ErrCodeExpired
		case "access_denied":
			return "", ErrRefused
		default:
			return "", fmt.Errorf("%w: %s", ErrDeviceFlow, describe(ans.Error, ans.Description))
		}
	}
}

func describe(code, description string) string {
	if description != "" {
		return description
	}
	return code
}

func (c *Client) post(ctx context.Context, path string, form url.Values, into any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.githubWeb()+path, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := c.http().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 && !json.Valid(body) {
		return fmt.Errorf("GitHub answered %s", resp.Status)
	}
	if err := json.Unmarshal(body, into); err != nil {
		return fmt.Errorf("reading GitHub's answer: %w", err)
	}
	return nil
}
