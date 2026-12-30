package server

import (
	"encoding/json"
	"os"
	"testing"
)

type timestampCase struct {
	Input   string `json:"input"`
	Seconds *int   `json:"seconds"` // null は読めない
}

// timestampCases は、画面の parseTime と同じ例を読む。受け付ける形が片方だけ変わったら落ちる。
func timestampCases(t *testing.T) []timestampCase {
	t.Helper()
	data, err := os.ReadFile("../../web/src/timestamps.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []timestampCase
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) < 50 {
		t.Fatalf("cases = %d, too few", len(cases))
	}
	return cases
}

func TestParseTimestamp(t *testing.T) {
	for _, c := range timestampCases(t) {
		got, ok := parseTimestamp(c.Input)
		switch {
		case c.Seconds == nil && ok:
			t.Errorf("parseTimestamp(%q) = %d, true; want not ok", c.Input, got)
		case c.Seconds != nil && (!ok || got != *c.Seconds):
			t.Errorf("parseTimestamp(%q) = %d, %v; want %d, true", c.Input, got, ok, *c.Seconds)
		}
	}
}

func TestFormatTimestamp(t *testing.T) {
	for sec, want := range map[int]string{
		0: "0:00", 45: "0:45", 59: "0:59", 60: "1:00", 80: "1:20",
		3599: "59:59", 3600: "1:00:00", 3723: "1:02:03", 4892: "1:21:32",
	} {
		if got := formatTimestamp(sec); got != want {
			t.Errorf("formatTimestamp(%d) = %q, want %q", sec, got, want)
		}
		if got, ok := parseTimestamp(want); !ok || got != sec {
			t.Errorf("parseTimestamp(%q) = %d, %v; want %d, true", want, got, ok, sec)
		}
	}
}
