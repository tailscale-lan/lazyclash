package controller

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/nelvko/lazyclash/internal/diag"
)

const metricFrameTimeout = 8 * time.Second

// streamJSON owns one local WebSocket. A source's owner decides
// when to reconnect. Metrics have a frame deadline; quiet logs have none.
// The read limit bounds each message, rather than the lifetime of the stream.
func (c Client) streamJSON(ctx context.Context, path string, limit int64, frameTimeout time.Duration, consume func([]byte) error) error {
	base, client, err := c.controllerHTTP(true)
	if err != nil {
		return err
	}
	defer client.CloseIdleConnections()
	headers := make(http.Header)
	c.authorize(headers)
	dialCtx, cancelDial := context.WithTimeout(ctx, controllerTimeout)
	conn, response, err := websocket.Dial(dialCtx, base+path, &websocket.DialOptions{
		HTTPClient:      client,
		HTTPHeader:      headers,
		CompressionMode: websocket.CompressionDisabled,
	})
	cancelDial()
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if response != nil {
			code := response.StatusCode
			if code == http.StatusUnauthorized || code == http.StatusForbidden {
				return &apiHTTPError{status: code, err: diag.New("diagnostic.api.httpCredentials", "Mihomo API returned HTTP %d; verify the managed listener and credentials", code)}
			}
		}
		// Errors and server close reasons can contain URLs or raw body text.
		return c.controllerError(ctx, err)
	}
	defer conn.CloseNow()
	conn.SetReadLimit(limit)
	if err := ctx.Err(); err != nil {
		return err
	}
	if c.StreamReady != nil {
		c.StreamReady()
	}
	invalid := func() error {
		return diag.New("diagnostic.runtime.response", "invalid or interrupted Mihomo %s response", strings.TrimPrefix(strings.SplitN(path, "?", 2)[0], "/"))
	}
	for {
		readCtx, cancelRead := ctx, func() {}
		if frameTimeout > 0 {
			readCtx, cancelRead = context.WithTimeout(ctx, frameTimeout)
		}
		kind, raw, err := conn.Read(readCtx)
		timedOut := errors.Is(readCtx.Err(), context.DeadlineExceeded)
		cancelRead()
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if timedOut {
				return diag.New("diagnostic.api.sampleTimeout", "Mihomo API sample timed out")
			}
			return invalid()
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if kind != websocket.MessageText {
			return invalid()
		}
		if err := consume(raw); err != nil {
			return err
		}
	}
}

func (c Client) StreamTraffic(ctx context.Context, emit func(Traffic)) error {
	if emit == nil {
		return diag.New("diagnostic.api.consumer", "a live data consumer is required")
	}
	return c.streamJSON(ctx, "/traffic", maxRuntimeSample, metricFrameTimeout, func(raw []byte) error {
		value, err := decodeTraffic(raw, true)
		if err == nil {
			emit(value)
		}
		return err
	})
}

func (c Client) StreamMemory(ctx context.Context, emit func(uint64)) error {
	if emit == nil {
		return diag.New("diagnostic.api.consumer", "a live data consumer is required")
	}
	first := true
	return c.streamJSON(ctx, "/memory", maxRuntimeSample, metricFrameTimeout, func(raw []byte) error {
		value, err := decodeMemory(raw)
		if err != nil {
			return err
		}
		if first {
			first = false
			return nil
		}
		emit(value)
		return nil
	})
}

func (c Client) StreamConnections(ctx context.Context, emit func(ConnectionSnapshot)) error {
	if emit == nil {
		return diag.New("diagnostic.api.consumer", "a live data consumer is required")
	}
	return c.streamJSON(ctx, "/connections?interval=1000", maxResponseSize, metricFrameTimeout, func(raw []byte) error {
		value, err := decodeConnections(raw)
		if err == nil {
			emit(value)
		}
		return err
	})
}
