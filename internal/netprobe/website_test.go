package netprobe

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestWebsiteProbeReportsStatusWithoutWaitingForBody(t *testing.T) {
	for _, code := range []int{http.StatusOK, http.StatusForbidden, http.StatusServiceUnavailable} {
		t.Run(http.StatusText(code), func(t *testing.T) {
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(code)
				w.(http.Flusher).Flush()
				<-r.Context().Done()
			}))
			defer server.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			result, err := TestWebsite(ctx, server.Client(), server.URL)
			if err != nil || result.StatusCode != code || result.Duration <= 0 || ctx.Err() != nil {
				t.Fatal(result, err)
			}
		})
	}
}

func TestWebsiteProbePreservesDeadline(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer server.Close()
	t.Run("context deadline", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
		defer cancel()
		if _, err := TestWebsite(ctx, server.Client(), server.URL); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
	})
	t.Run("transport timeout", func(t *testing.T) {
		transport := server.Client().Transport.(*http.Transport).Clone()
		defer transport.CloseIdleConnections()
		transport.ResponseHeaderTimeout = 50 * time.Millisecond
		client := &http.Client{Transport: transport}
		if _, err := TestWebsite(t.Context(), client, server.URL+"/private"); err != context.DeadlineExceeded {
			t.Fatalf("expected a timeout without request details, got %v", err)
		}
	})
}
