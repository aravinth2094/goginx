package config

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestParseConfigLocalFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "g.json")
	if err := os.WriteFile(path, []byte(`{"listen":":8080","routes":[{"path":"/","forwardUrl":"http://x/","allowedMethods":["GET"]}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	conf, err := ParseConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if conf.Listen != ":8080" || conf.Log != "goginx.log" || len(conf.Routes) != 1 {
		t.Errorf("unexpected config %+v", conf)
	}
}

func TestParseConfigShortPath(t *testing.T) {
	// Names shorter than four characters used to panic.
	dir := t.TempDir()
	wd, _ := os.Getwd()
	defer os.Chdir(wd)
	os.Chdir(dir)
	os.WriteFile("g.j", []byte(`{}`), 0o600)
	if _, err := ParseConfig("g.j"); err != nil {
		t.Errorf("short local path: %v", err)
	}
	if _, err := ParseConfig("x"); err == nil {
		t.Error("expected an error for a missing file")
	}
}

func TestParseConfigRemote(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/missing" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(`{"listen":":9090"}`))
	}))
	defer srv.Close()
	conf, err := ParseConfig(srv.URL + "/goginx.json")
	if err != nil || conf.Listen != ":9090" {
		t.Fatalf("remote config: %+v, %v", conf, err)
	}
	if _, err := ParseConfig(srv.URL + "/missing"); err == nil {
		t.Error("expected an error for a 404")
	}
}
