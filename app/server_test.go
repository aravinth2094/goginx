package app

import (
	"context"
	"net"
	"net/http"
	"testing"
	"time"
)

func TestRunServerShutsDownGracefully(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()

	started := make(chan struct{})
	release := make(chan struct{})
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
		w.Write([]byte("done"))
	})
	srv := newServer(addr, h)
	if srv.ReadHeaderTimeout == 0 {
		t.Error("server has no ReadHeaderTimeout")
	}
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() { result <- runServer(ctx, srv, "", "") }()

	reqDone := make(chan int, 1)
	go func() {
		for i := 0; i < 50; i++ {
			resp, err := http.Get("http://" + addr)
			if err == nil {
				resp.Body.Close()
				reqDone <- resp.StatusCode
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		reqDone <- 0
	}()
	<-started
	cancel()
	time.Sleep(50 * time.Millisecond)
	close(release)
	if code := <-reqDone; code != http.StatusOK {
		t.Errorf("in-flight request: got %d", code)
	}
	if err := <-result; err != nil {
		t.Errorf("runServer: %v", err)
	}
}

func TestRunServerReportsListenError(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	err = runServer(context.Background(), newServer(ln.Addr().String(), http.NotFoundHandler()), "", "")
	if err == nil {
		t.Error("expected an error when the port is taken")
	}
}
