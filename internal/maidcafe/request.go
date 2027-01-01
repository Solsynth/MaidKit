package maidcafe

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// Signature returns the lowercase hex HMAC-SHA256 of body keyed by secret, as
// the daemon's X-MaidCafe-Signature header expects.
func Signature(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

// GetRaw fetches a daemon JSON route with the client's API secret and returns
// the decoded object.
func (c *Client) GetRaw(ctx context.Context, path string) (map[string]any, error) {
	var out map[string]any
	if err := c.doJSON(ctx, http.MethodGet, path, nil, c.Secret, "", &out); err != nil {
		return nil, err
	}
	if out == nil {
		out = map[string]any{}
	}
	return out, nil
}

// GetRawWithSecret is GetRaw with an explicit bearer credential.
func (c *Client) GetRawWithSecret(ctx context.Context, path, secret string) (map[string]any, error) {
	var out map[string]any
	if err := c.doJSON(ctx, http.MethodGet, path, nil, secret, "", &out); err != nil {
		return nil, err
	}
	if out == nil {
		out = map[string]any{}
	}
	return out, nil
}

// PostSigned sends a JSON POST whose body is signed with the API secret.
func (c *Client) PostSigned(ctx context.Context, path string, body any) (map[string]any, error) {
	return c.postSignedWithSecret(ctx, path, body, c.Secret, "")
}

// PostSignedWithSecret is PostSigned with an explicit secret.
func (c *Client) PostSignedWithSecret(ctx context.Context, path string, body any, secret string) (map[string]any, error) {
	return c.postSignedWithSecret(ctx, path, body, secret, "")
}

// PostSignedInvokedBy is PostSigned carrying the cloud handle that invoked it.
func (c *Client) PostSignedInvokedBy(ctx context.Context, path string, body any, invokedBy string) (map[string]any, error) {
	return c.postSignedWithSecret(ctx, path, body, c.Secret, invokedBy)
}

func (c *Client) postSignedWithSecret(ctx context.Context, path string, body any, secret, invokedBy string) (map[string]any, error) {
	var payload []byte
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		payload = data
	}
	var out map[string]any
	if err := c.doJSON(ctx, http.MethodPost, path, payload, secret, invokedBy, &out); err != nil {
		return nil, err
	}
	if out == nil {
		out = map[string]any{}
	}
	return out, nil
}

// PatchSigned sends a signed JSON PATCH.
func (c *Client) PatchSigned(ctx context.Context, path string, body any) (map[string]any, error) {
	var payload []byte
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		payload = data
	}
	var out map[string]any
	if err := c.doJSON(ctx, http.MethodPatch, path, payload, c.Secret, "", &out); err != nil {
		return nil, err
	}
	if out == nil {
		out = map[string]any{}
	}
	return out, nil
}

// Delete sends a DELETE and decodes its JSON reply (if any).
func (c *Client) Delete(ctx context.Context, path string) (map[string]any, error) {
	var out map[string]any
	if err := c.doJSON(ctx, http.MethodDelete, path, nil, c.Secret, "", &out); err != nil {
		return nil, err
	}
	if out == nil {
		out = map[string]any{}
	}
	return out, nil
}

// PostSignedBytes sends a signed POST with an already-encoded JSON body.
func (c *Client) PostSignedBytes(ctx context.Context, path string, payload []byte) (map[string]any, error) {
	var out map[string]any
	if err := c.doJSON(ctx, http.MethodPost, path, payload, c.Secret, "", &out); err != nil {
		return nil, err
	}
	if out == nil {
		out = map[string]any{}
	}
	return out, nil
}

func (c *Client) doJSON(ctx context.Context, method, path string, payload []byte, secret, invokedBy string, out any) error {
	if c == nil || c.http == nil {
		return errors.New("maidcafe: client is not open")
	}
	var reader io.Reader
	if payload != nil {
		reader = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if secret != "" {
		req.Header.Set("Authorization", "Bearer "+secret)
	}
	if method == http.MethodPost || method == http.MethodPatch {
		if secret != "" {
			req.Header.Set("X-MaidCafe-Signature", Signature(secret, payload))
		}
		if invokedBy != "" {
			req.Header.Set("X-MaidCafe-Invoked-By", invokedBy)
		}
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode == http.StatusUnauthorized {
		return ErrUnauthorized
	}
	if !isSuccess(resp.StatusCode) {
		message := errorMessage(body)
		if resp.StatusCode == http.StatusNotFound && message == "" {
			return fmt.Errorf("%s: %w", path, ErrRouteMissing)
		}
		if message != "" {
			return fmt.Errorf("maidcafe: %s", message)
		}
		return fmt.Errorf("maidcafe: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	if out == nil || len(bytes.TrimSpace(body)) == 0 {
		return nil
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("maidcafe: decode %s: %w", path, err)
	}
	return nil
}

func isSuccess(status int) bool { return status >= 200 && status < 300 }

func errorMessage(body []byte) string {
	var obj map[string]any
	if json.Unmarshal(body, &obj) != nil {
		return ""
	}
	if msg, ok := obj["error"].(string); ok {
		return strings.TrimSpace(msg)
	}
	if msg, ok := obj["message"].(string); ok {
		return strings.TrimSpace(msg)
	}
	return ""
}

// IsRouteMissing reports whether err is the daemon's body-less 404.
func IsRouteMissing(err error) bool { return errors.Is(err, ErrRouteMissing) }
