package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"time"

	"github.com/google/uuid"
)

func admin(args []string) error {
	if len(args) < 2 {
		return errors.New("usage: edgesync admin <tenant-id> <devices|scopes|audit|sync|enroll|rotate|revoke> [arguments]")
	}
	tenant, err := uuid.Parse(args[0])
	if err != nil || tenant == uuid.Nil {
		return errors.New("tenant ID must be a UUID")
	}
	key := os.Getenv("EDGESYNC_ADMIN_TOKEN")
	if key == "" {
		return errors.New("set EDGESYNC_ADMIN_TOKEN to a Keycloak access token")
	}
	base, err := url.Parse(os.Getenv("EDGESYNC_API_URL"))
	if err != nil || base == nil || base.User != nil || base.Host == "" ||
		(base.Scheme != "https" && !(base.Scheme == "http" && (base.Hostname() == "localhost" || base.Hostname() == "127.0.0.1" || base.Hostname() == "::1"))) {
		return errors.New("set EDGESYNC_API_URL to an HTTPS or loopback API URL")
	}
	method := http.MethodGet
	path := "/v1/admin/tenants/" + tenant.String()
	var data any
	query := url.Values{}
	extra := args[2:]
	switch args[1] {
	case "devices", "scopes":
		if len(extra) > 1 {
			return errors.New("provide at most one page cursor")
		}
		path += "/" + args[1]
		if len(extra) == 1 {
			query.Set("cursor", extra[0])
		}
	case "sync":
		if len(extra) > 1 {
			return errors.New("provide at most one hours value")
		}
		path += "/sync-health"
		hours := "24"
		if len(extra) == 1 {
			hours = extra[0]
		}
		query.Set("hours", hours)
	case "audit":
		if len(extra) != 2 && len(extra) != 3 {
			return errors.New("usage: edgesync admin <tenant-id> audit <from-RFC3339> <to-RFC3339> [cursor]")
		}
		path += "/audit"
		query.Set("from", extra[0])
		query.Set("to", extra[1])
		if len(extra) == 3 {
			query.Set("cursor", extra[2])
		}
	case "enroll":
		if len(extra) != 2 {
			return errors.New("usage: edgesync admin <tenant-id> enroll <subject> <scope-id>")
		}
		scope, err := uuid.Parse(extra[1])
		if err != nil || scope == uuid.Nil {
			return errors.New("scope ID must be a UUID")
		}
		method = http.MethodPost
		path += "/enrollments"
		data = map[string]any{"subject": extra[0], "scopes": []map[string]any{{"scopeId": scope, "canWrite": true}}}
	case "rotate", "revoke":
		if len(extra) != 1 {
			return errors.New("provide one device ID")
		}
		device, err := uuid.Parse(extra[0])
		if err != nil || device == uuid.Nil {
			return errors.New("device ID must be a UUID")
		}
		method = http.MethodPost
		path += "/devices/" + device.String() + "/" + args[1]
	default:
		return errors.New("unknown admin command")
	}
	base.Path, base.RawPath, base.RawQuery, base.Fragment = path, "", query.Encode(), ""
	var body io.Reader
	if data != nil {
		encoded, err := json.Marshal(data)
		if err != nil {
			return err
		}
		body = bytes.NewReader(encoded)
	}
	request, err := http.NewRequest(method, base.String(), body)
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "Bearer "+key)
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	client := &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(request)
	if err != nil {
		return errors.New("admin request failed")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("admin API returned HTTP %d", response.StatusCode)
	}
	_, err = io.Copy(os.Stdout, io.LimitReader(response.Body, 1<<20))
	return err
}
