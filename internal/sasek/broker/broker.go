// Package broker reads what spark-broker is doing. Read-only: windows are
// opened by the brain on the Spark through sparkctl.
package broker

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

type Client struct {
	url  string
	http *http.Client
}

func New(url string) *Client {
	return &Client{url: strings.TrimRight(url, "/"), http: &http.Client{Timeout: 3 * time.Second}}
}

type Job struct {
	ID              string     `json:"id"`
	Project         string     `json:"project"`
	Title           string     `json:"title"`
	State           string     `json:"state"`
	Resume          bool       `json:"resume"`
	PendingPriority int        `json:"pending_priority"`
	NotBefore       *time.Time `json:"not_before"`
	LeaseUntil      *time.Time `json:"lease_until"`
}

type Status struct {
	Profile string `json:"profile"`
	Busy    string `json:"busy"` // set while a profile switch is in progress
	Paused  bool   `json:"paused"`
	Active  []Job  `json:"active"`
	Queue   []Job  `json:"queue"`
}

func (c *Client) Status(ctx context.Context) (Status, error) {
	var out Status
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url+"/v1/status", nil)
	if err != nil {
		return out, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return out, fmt.Errorf("broker: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return out, fmt.Errorf("broker: HTTP %d", resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return out, fmt.Errorf("broker: %w", err)
	}
	return out, nil
}

// Settled is the profile that can be used right now, "" during a switch.
func (s Status) Settled() string {
	if s.Busy != "" {
		return ""
	}
	return s.Profile
}

// Waiting counts queued jobs that could start now; one planned for a later
// time is not a queue.
func (s Status) Waiting(now time.Time) int {
	n := 0
	for _, j := range s.Queue {
		if j.NotBefore == nil || !j.NotBefore.After(now) {
			n++
		}
	}
	return n
}

// Until is when the last active job gives the machine back, if known.
func (s Status) Until() (time.Time, bool) {
	var last time.Time
	for _, j := range s.Active {
		if j.LeaseUntil == nil {
			return time.Time{}, false
		}
		if j.LeaseUntil.After(last) {
			last = *j.LeaseUntil
		}
	}
	return last, !last.IsZero()
}
