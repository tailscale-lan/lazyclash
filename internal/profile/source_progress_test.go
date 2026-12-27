package profile

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestSourceProgressReportsEachAttemptWithoutAnExtraRequest(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	ctx, progress := TrackSource(ctx)
	proceed := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "8")
		_, _ = io.WriteString(w, "half")
		w.(http.Flusher).Flush()
		select {
		case <-proceed:
			_, _ = io.WriteString(w, "more")
		case <-r.Context().Done():
		}
	}))
	defer server.Close()
	defer cancel()
	for attempt := 1; attempt <= 2; attempt++ {
		done := make(chan error, 1)
		go func() {
			source, err := ReadSource(ctx, server.URL+"/subscription?secret=redacted", "", "", 5*time.Second, server.Client())
			if err == nil && string(source.Raw) != "halfmore" {
				t.Errorf("incomplete response: %q", source.Raw)
			}
			done <- err
		}()
		for {
			p := progress()
			if p.Attempt == attempt && !p.Started.IsZero() && p.Total == 8 && p.Received == 4 {
				break
			}
			select {
			case err := <-done:
				t.Fatalf("missed response progress: %+v %v", p, err)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case <-time.After(time.Millisecond):
			}
		}
		select {
		case proceed <- struct{}{}:
		case err := <-done:
			t.Fatalf("request completed before the second half: %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		if err := <-done; err != nil || !progress().Started.IsZero() || progress().Received != 8 {
			t.Fatalf("read did not settle: %+v %v", progress(), err)
		}
	}
}
