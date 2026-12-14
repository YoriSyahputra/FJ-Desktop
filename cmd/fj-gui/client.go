package main

import (
	"bufio"
	"bytes"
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

const defaultAPIURL = "http://127.0.0.1:8787"

// Stats merepresentasikan ringkasan statistik dari endpoint GET /api/stats.
type Stats struct {
	Status              string `json:"status"`
	LocalBlacklistCount int    `json:"local_blacklist_count"`
	CommunityBlockCount int    `json:"community_blocklist_count"`
	TotalBlockedDomains int    `json:"total_blocked_domains"`
	WhitelistCount      int    `json:"whitelist_count"`
	SessionBlockedCount uint64 `json:"session_blocked_count"`
}

// BlockEvent merepresentasikan satu event pemblokiran dari /api/logs atau stream SSE /api/events.
type BlockEvent struct {
	Time   string `json:"time"`
	Domain string `json:"domain"`
	Source string `json:"source"`
	Reason string `json:"reason"`
}

// AnalyticsBucket merepresentasikan satu titik data kalender beserta nilai OHLC dari GET /api/analytics.
type AnalyticsBucket struct {
	Label string `json:"label"`
	Count int    `json:"count"`
	Open  int    `json:"open"`
	High  int    `json:"high"`
	Low   int    `json:"low"`
	Close int    `json:"close"`
}

// AnalyticsReport merepresentasikan payload respons dari endpoint GET /api/analytics.
type AnalyticsReport struct {
	Range   string            `json:"range"`
	Date    string            `json:"date"`
	Total   int               `json:"total"`
	Buckets []AnalyticsBucket `json:"buckets"`
}

// Client mengelola komunikasi HTTP REST dan stream SSE ke daemon FJ-Desktop.
type Client struct {
	baseURL        string
	httpClient     *http.Client
	sseClient      *http.Client
	reconnectDelay time.Duration
}

// NewClient membuat HTTP + SSE client menuju daemon pada rawAddr.
func NewClient(rawAddr string) *Client {
	return &Client{
		baseURL: normalizeBaseURL(rawAddr),
		httpClient: &http.Client{
			Timeout: 4 * time.Second,
		},
		// Stream SSE dibiarkan terbuka jangka panjang tanpa timeout global.
		sseClient:      &http.Client{},
		reconnectDelay: 2 * time.Second,
	}
}

func normalizeBaseURL(raw string) string {
	u := strings.TrimSpace(raw)
	if u == "" {
		return defaultAPIURL
	}
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		u = "http://" + u
	}
	return strings.TrimRight(u, "/")
}

func (c *Client) GetStats(ctx context.Context) (Stats, error) {
	var out Stats
	err := c.doJSON(ctx, http.MethodGet, "/api/stats", nil, &out)
	return out, err
}

func (c *Client) GetLogs(ctx context.Context) ([]BlockEvent, error) {
	var out []BlockEvent
	err := c.doJSON(ctx, http.MethodGet, "/api/logs", nil, &out)
	return out, err
}

func (c *Client) GetAnalytics(ctx context.Context, rangeType, dateStr string) (AnalyticsReport, error) {
	q := url.Values{}
	if strings.TrimSpace(rangeType) != "" {
		q.Set("range", strings.TrimSpace(rangeType))
	}
	if strings.TrimSpace(dateStr) != "" {
		q.Set("date", strings.TrimSpace(dateStr))
	}
	path := "/api/analytics"
	if encoded := q.Encode(); encoded != "" {
		path += "?" + encoded
	}
	var out AnalyticsReport
	err := c.doJSON(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

func (c *Client) GetBlacklist(ctx context.Context) ([]string, error) {
	var out []string
	err := c.doJSON(ctx, http.MethodGet, "/api/blacklist", nil, &out)
	return out, err
}

func (c *Client) BlockDomain(ctx context.Context, domain, reason string) error {
	payload := map[string]string{
		"domain": strings.TrimSpace(domain),
		"reason": strings.TrimSpace(reason),
	}
	return c.doJSON(ctx, http.MethodPost, "/api/block", payload, nil)
}

func (c *Client) RemoveBlacklist(ctx context.Context, domain string) error {
	path := "/api/blacklist?domain=" + url.QueryEscape(domain)
	return c.doJSON(ctx, http.MethodDelete, path, nil, nil)
}

func (c *Client) GetWhitelist(ctx context.Context) ([]string, error) {
	var out []string
	err := c.doJSON(ctx, http.MethodGet, "/api/whitelist", nil, &out)
	return out, err
}

func (c *Client) AddWhitelist(ctx context.Context, domain string) error {
	payload := map[string]string{
		"domain": strings.TrimSpace(domain),
	}
	return c.doJSON(ctx, http.MethodPost, "/api/whitelist", payload, nil)
}

func (c *Client) RemoveWhitelist(ctx context.Context, domain string) error {
	path := "/api/whitelist?domain=" + url.QueryEscape(domain)
	return c.doJSON(ctx, http.MethodDelete, path, nil, nil)
}

// StreamEvents membuka koneksi SSE ke /api/events dan otomatis menyambung ulang
// jika koneksi terputus atau daemon sedang restart.
func (c *Client) StreamEvents(ctx context.Context, onStatus func(online bool), onEvent func(BlockEvent)) {
	for {
		if ctx.Err() != nil {
			return
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/api/events", nil)
		if err != nil {
			return
		}
		req.Header.Set("Accept", "text/event-stream")

		resp, err := c.sseClient.Do(req)
		if err != nil {
			if onStatus != nil {
				onStatus(false)
			}
			if !waitReconnect(ctx, c.reconnectDelay) {
				return
			}
			continue
		}

		if resp.StatusCode != http.StatusOK {
			_ = resp.Body.Close()
			if onStatus != nil {
				onStatus(false)
			}
			if !waitReconnect(ctx, c.reconnectDelay) {
				return
			}
			continue
		}

		if onStatus != nil {
			onStatus(true)
		}

		scanner := bufio.NewScanner(resp.Body)
		scanner.Buffer(make([]byte, 0, 8*1024), 64*1024)
		for scanner.Scan() {
			line := scanner.Text()
			if !strings.HasPrefix(line, "data: ") {
				continue
			}
			rawJSON := strings.TrimPrefix(line, "data: ")
			var ev BlockEvent
			if err := json.Unmarshal([]byte(rawJSON), &ev); err == nil && ev.Domain != "" {
				if onEvent != nil {
					onEvent(ev)
				}
			}
		}
		_ = resp.Body.Close()

		if ctx.Err() != nil {
			return
		}
		if onStatus != nil {
			onStatus(false)
		}
		if !waitReconnect(ctx, c.reconnectDelay) {
			return
		}
	}
}

func waitReconnect(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func (c *Client) doJSON(ctx context.Context, method, path string, reqBody, dst any) error {
	var bodyReader io.Reader
	if reqBody != nil {
		raw, err := json.Marshal(reqBody)
		if err != nil {
			return err
		}
		bodyReader = bytes.NewReader(raw)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bodyReader)
	if err != nil {
		return err
	}
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if err != nil {
		return err
	}

	if resp.StatusCode >= 400 {
		var errPayload struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(respBytes, &errPayload) == nil && errPayload.Error != "" {
			return errors.New(errPayload.Error)
		}
		return fmt.Errorf("HTTP %d dari daemon", resp.StatusCode)
	}

	if dst != nil && len(bytes.TrimSpace(respBytes)) > 0 {
		return json.Unmarshal(respBytes, dst)
	}
	return nil
}
