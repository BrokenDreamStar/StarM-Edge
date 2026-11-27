package tunnel

import (
	"testing"
	"time"
)

func TestFRPLogLineParse(t *testing.T) {
	line := `2026-11-08 09:52:58.509 [W] [client/service.go:346] [办公室 NAS#4] connect to server error: token in login doesn't match token from configuration`
	m := frpLine.FindStringSubmatch(line)
	if m == nil {
		t.Fatal("line did not match")
	}
	if m[1] != "client/service.go:346" || m[2] != "办公室 NAS#4" {
		t.Fatalf("caller=%q key=%q", m[1], m[2])
	}
	if m[3] != `connect to server error: token in login doesn't match token from configuration` {
		t.Fatalf("message=%q", m[3])
	}
}

func TestFRPStateFromLog(t *testing.T) {
	cases := []struct {
		msg    string
		state  string
		detail string
		ok     bool
	}{
		{"login to server success, get run id [abc]", stateRunning, "", true},
		{"start proxy success", stateRunning, "", true},
		{"connect to server error: token in login doesn't match token from configuration", stateError, "token in login doesn't match token from configuration", true},
		{"login to server failed: authorization failed", stateError, "authorization failed", true},
		{"try to connect to server...", "", "", false},
	}
	for _, tc := range cases {
		state, detail, ok := frpStateFromLog(tc.msg)
		if state != tc.state || detail != tc.detail || ok != tc.ok {
			t.Fatalf("%q => (%q, %q, %v), want (%q, %q, %v)", tc.msg, state, detail, ok, tc.state, tc.detail, tc.ok)
		}
	}
}

func TestFRPLogWriterNotifiesWatcher(t *testing.T) {
	var got string
	stop := watchFRPLog("demo#1", func(msg string) { got = msg })
	defer stop()

	line := "2026-11-08 09:53:27.361 [I] [client/service.go:355] [demo#1] login to server success, get run id [abc]\n"
	if _, err := (frpLogWriter{}).WriteLog([]byte(line), 3, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got != "login to server success, get run id [abc]" {
		t.Fatalf("watcher got %q", got)
	}
}
