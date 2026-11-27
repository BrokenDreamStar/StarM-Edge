package ddns

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/libdns/libdns"
)

func TestDetectAPIJSONAndPlain(t *testing.T) {
	detector := NewDetector()
	jsonServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"ip":"203.0.113.7"}`))
	}))
	defer jsonServer.Close()
	ip, err := detector.Detect(context.Background(), "api", jsonServer.URL, "ipv4")
	if err != nil || ip != "203.0.113.7" {
		t.Fatalf("json detect ip=%q err=%v", ip, err)
	}

	plainServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("2001:db8::1\n"))
	}))
	defer plainServer.Close()
	ip, err = detector.Detect(context.Background(), "api", plainServer.URL, "ipv6")
	if err != nil || ip != "2001:db8::1" {
		t.Fatalf("plain detect ip=%q err=%v", ip, err)
	}
}

func TestZoneHelpers(t *testing.T) {
	candidates := zoneCandidates("nas.home.example.com")
	want := []string{"home.example.com", "example.com"}
	if len(candidates) != len(want) {
		t.Fatalf("candidates=%v", candidates)
	}
	for i := range want {
		if candidates[i] != want[i] {
			t.Fatalf("candidates=%v", candidates)
		}
	}
	best := bestZone("nas.home.example.com", []libdns.Zone{{Name: "example.com."}, {Name: "home.example.com."}, {Name: "other.com."}})
	if best != "home.example.com" {
		t.Fatalf("best zone=%q", best)
	}
}
