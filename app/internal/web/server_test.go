package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"floorplay/internal/config"
)

func TestControlAccess(t *testing.T) {
	dir := t.TempDir()
	cfg, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{Cfg: cfg}
	h := s.Handler()
	check := func(path, pw, origin, body string, want int) {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, "http://floorplay.local/api/system/"+path, strings.NewReader(body))
		if pw != "" {
			r.SetBasicAuth("operator", pw)
		}
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s: got HTTP %d, want %d", path, w.Code, want)
		}
	}
	for _, path := range []string{"update", "rollback", "password", "restart", "shutdown", "reboot"} {
		check(path, "", "", "", http.StatusMethodNotAllowed)
	}
	s.Appliance = true
	h = s.Handler()
	check("update", "", "", "", http.StatusServiceUnavailable)
	const pw = "initial-password"
	if err := cfg.Update(func(c *config.Config) { c.Password = pw }); err != nil {
		t.Fatal(err)
	}
	check("update", "", "", "", http.StatusUnauthorized)
	check("update", "wrong", "", "", http.StatusUnauthorized)
	check("update", pw, "http://other.local", "", http.StatusForbidden)
	check("password", pw, "", `{}`, http.StatusBadRequest)
	check("password", pw, "http://floorplay.local", `{"password":"new-password"}`, http.StatusOK)
	check("update", pw, "", "", http.StatusUnauthorized)
	loaded, err := config.Load(dir)
	if err != nil || loaded.Get().Password != "new-password" {
		t.Fatalf("password not persisted: %v", err)
	}
}
