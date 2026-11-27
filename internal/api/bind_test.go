package api

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v5"
)

func TestHostInputBindsPointerBooleans(t *testing.T) {
	e := echo.New()
	req := httptest.NewRequest("POST", "/", strings.NewReader(`{"enabled":false,"force_https":false,"compress_gzip":false,"enable_tls":false,"skip_tls_verify":false}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	c := echo.NewContext(req, rec, e)
	var input hostInput
	if err := c.Bind(&input); err != nil {
		t.Fatal(err)
	}
	if input.Enabled == nil || *input.Enabled {
		t.Fatalf("Enabled = %v", input.Enabled)
	}
	if input.ForceHTTPS == nil || *input.ForceHTTPS {
		t.Fatalf("ForceHTTPS = %v", input.ForceHTTPS)
	}
}
