package brief

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"time"
)

// Downloads summarises App Store downloads for the newest day in the export.
type Downloads struct {
	Day     string
	Count   int
	Average float64 // of up to seven days before Day
	Days    int     // how many days the average covers
	TopApp  string
	TopApps int // downloads of TopApp
}

// ReadDownloads reads the CSV export of the store-metrics collector.
func ReadDownloads(path string) (Downloads, error) {
	f, err := os.Open(path)
	if err != nil {
		return Downloads{}, fmt.Errorf("metrics: %w", err)
	}
	defer f.Close()
	return parseDownloads(f)
}

func parseDownloads(r io.Reader) (Downloads, error) {
	rows := csv.NewReader(r)
	head, err := rows.Read()
	if err != nil {
		return Downloads{}, fmt.Errorf("metrics: %w", err)
	}
	col := map[string]int{}
	for i, name := range head {
		col[name] = i
	}
	for _, name := range []string{"date", "store", "kind", "app_id", "downloads"} {
		if _, ok := col[name]; !ok {
			return Downloads{}, fmt.Errorf("metrics: the export has no column %q", name)
		}
	}
	// App Store only: Google reports several days later, so a sum of both would
	// dip at the end every single day.
	apple := map[string]int{}
	apps := map[string]map[string]int{}
	for {
		row, err := rows.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return Downloads{}, fmt.Errorf("metrics: %w", err)
		}
		if row[col["store"]] != "apple" || row[col["kind"]] != "sales" {
			continue
		}
		n, err := strconv.Atoi(row[col["downloads"]])
		if err != nil {
			return Downloads{}, fmt.Errorf("metrics: %w", err)
		}
		day := row[col["date"]]
		apple[day] += n
		if apps[day] == nil {
			apps[day] = map[string]int{}
		}
		apps[day][row[col["app_id"]]] += n
	}
	var out Downloads
	for day := range apple {
		out.Day = max(out.Day, day)
	}
	if out.Day == "" {
		return out, errors.New("metrics: no App Store data")
	}
	out.Count = apple[out.Day]
	for app, n := range apps[out.Day] {
		if n > out.TopApps || n == out.TopApps && app < out.TopApp {
			out.TopApp, out.TopApps = app, n
		}
	}
	sum := 0
	for i := 1; i <= 7; i++ {
		// A day without a row had no downloads; days before the export do not count.
		day := dayBefore(out.Day, i)
		if day < oldest(apple) {
			break
		}
		sum += apple[day]
		out.Days++
	}
	if out.Days > 0 {
		out.Average = float64(sum) / float64(out.Days)
	}
	return out, nil
}

func dayBefore(day string, n int) string {
	t, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return ""
	}
	return t.AddDate(0, 0, -n).Format(time.DateOnly)
}

func oldest(days map[string]int) string {
	first := ""
	for day := range days {
		if first == "" || day < first {
			first = day
		}
	}
	return first
}
