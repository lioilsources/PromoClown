// Command sasek is the only tool of the personal agent. It asks the gate on
// JODA; what happens next is decided there.
//
//	sasek ifttt fire <event> [value1 [value2 [value3]]]
//
// Exit codes: 0 done, 3 waiting for the owner, 4 refused, 5 not certain,
// 1 anything else.
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/lioilsources/promoclown/internal/sasek/api"
)

const usage = "usage: sasek ifttt fire <event> [value1 [value2 [value3]]]"

func main() {
	url, token, err := settings()
	if err != nil {
		fmt.Fprintln(os.Stderr, "sasek:", err)
		os.Exit(1)
	}
	os.Exit(run(os.Args[1:], url, token, os.Stdout))
}

// settings reads the brain's env file itself: the agent's shell has none of it.
func settings() (url, token string, err error) {
	url, token = os.Getenv("SASEK_API_URL"), os.Getenv("SASEK_BRAIN_TOKEN")
	if url != "" && token != "" {
		return url, token, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", "", err
	}
	f, err := os.Open(filepath.Join(home, ".config/promoclown/sasek.env"))
	if err != nil {
		return "", "", errors.New("sasek.env is not readable")
	}
	defer f.Close()
	for sc := bufio.NewScanner(f); sc.Scan(); {
		k, v, _ := strings.Cut(strings.TrimSpace(sc.Text()), "=")
		switch k {
		case "SASEK_API_URL":
			url = v
		case "SASEK_BRAIN_TOKEN":
			token = v
		}
	}
	if url == "" || token == "" {
		return "", "", errors.New("SASEK_API_URL and SASEK_BRAIN_TOKEN are not set")
	}
	return url, token, nil
}

func parse(args []string) (tool string, call api.ToolCall, err error) {
	if len(args) < 3 || len(args) > 6 || args[0] != "ifttt" || args[1] != "fire" {
		return "", call, errors.New(usage)
	}
	in := map[string]string{"event": args[2]}
	for i, v := range args[3:] {
		in[fmt.Sprintf("value%d", i+1)] = v
	}
	call.Args, err = json.Marshal(in)
	return "ifttt.fire", call, err
}

func run(args []string, url, token string, out io.Writer) int {
	tool, call, err := parse(args)
	if err != nil {
		fmt.Fprintln(out, err)
		return 1
	}
	body, err := json.Marshal(call)
	if err != nil {
		fmt.Fprintln(out, err)
		return 1
	}
	req, err := http.NewRequest(http.MethodPost, strings.TrimRight(url, "/")+"/sasek/v1/tools/"+tool, bytes.NewReader(body))
	if err != nil {
		fmt.Fprintln(out, err)
		return 1
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(api.TokenHeader, token)
	client := http.Client{Timeout: 40 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		fmt.Fprintln(out, "Not certain: the gate did not answer. Do not repeat the call.")
		return 5
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		var e struct{ Error string }
		_ = json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&e)
		fmt.Fprintf(out, "Error %d: %s\n", resp.StatusCode, e.Error)
		return 1
	}
	var res api.ToolResult
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&res); err != nil {
		fmt.Fprintln(out, "Not certain: unreadable answer. Do not repeat the call.")
		return 5
	}
	switch res.Status {
	case "done":
		fmt.Fprintf(out, "Done, action #%d. %s\n", res.Action, res.Result)
		return 0
	case "waiting":
		fmt.Fprintf(out, "Not done yet: action #%d waits for Ol1n's approval, the card is in the chat.\n", res.Action)
		return 3
	case "rejected":
		fmt.Fprintf(out, "Refused, action #%d: %s. Do not try another way.\n", res.Action, res.Reason)
		return 4
	case "cancelled":
		fmt.Fprintf(out, "Not done, action #%d: %s\n", res.Action, res.Result)
		return 4
	case "failed":
		fmt.Fprintf(out, "Failed, action #%d: %s\n", res.Action, res.Result)
		return 1
	}
	fmt.Fprintf(out, "Not certain, action #%d is %s: %s Do not repeat the call.\n", res.Action, res.Status, res.Result)
	return 5
}
