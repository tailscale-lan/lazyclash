package download

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"

	"github.com/nelvko/lazyclash/internal/diag"
)

// Error carries a stable category without retaining a sensitive URL or body.
type Error struct {
	Kind, Operation string
	StatusCode      int
	cause           error
}

func (e *Error) Error() string {
	if e.StatusCode != 0 {
		return fmt.Sprintf("%s failed: HTTP %d (%s)", e.Operation, e.StatusCode, e.Kind)
	}
	return e.Operation + " failed: " + e.Kind
}
func (e *Error) Unwrap() error { return e.cause }

// Diagnostic exposes only the already redacted public fields. The original
// transport error is deliberately excluded: it can contain URL credentials.
func (e *Error) Diagnostic() error {
	operation := networkDiagnosticLabel(e.Operation)
	kind := networkDiagnosticLabel(e.Kind)
	if e.StatusCode != 0 {
		return diag.New("diagnostic.network.httpFailure", "%s failed: HTTP %d (%s)", operation, e.StatusCode, kind)
	}
	return diag.New("diagnostic.network.failure", "%s failed: %s", operation, kind)
}

func networkDiagnosticLabel(value string) error {
	switch value {
	case "connection proxy":
		return diag.New("diagnostic.network.operation.proxy", "connection proxy")
	case "Rain Core version query":
		return diag.New("diagnostic.network.operation.versionQuery", "Rain Core version query")
	case "Rain Core version response":
		return diag.New("diagnostic.network.operation.versionResponse", "Rain Core version response")
	case "release-file connection test":
		return diag.New("diagnostic.network.operation.fileTest", "release-file connection test")
	case "GEO data download":
		return diag.New("diagnostic.network.operation.geoDownload", "GEO data download")
	case "release-file download":
		return diag.New("diagnostic.network.operation.download", "release-file download")
	case "canceled":
		return diag.New("diagnostic.network.kind.canceled", "canceled")
	case "timeout":
		return diag.New("diagnostic.network.kind.timeout", "timeout")
	case "DNS lookup":
		return diag.New("diagnostic.network.kind.dns", "DNS lookup")
	case "TLS certificate":
		return diag.New("diagnostic.network.kind.certificate", "TLS certificate")
	case "TLS handshake":
		return diag.New("diagnostic.network.kind.handshake", "TLS handshake")
	case "proxy connection":
		return diag.New("diagnostic.network.kind.proxyConnection", "proxy connection")
	case "network connection":
		return diag.New("diagnostic.network.kind.connection", "network connection")
	case "HTTP response":
		return diag.New("diagnostic.network.kind.response", "HTTP response")
	case "proxy authentication":
		return diag.New("diagnostic.network.kind.proxyAuthentication", "proxy authentication")
	case "rate limit":
		return diag.New("diagnostic.network.kind.rateLimit", "rate limit")
	case "permission denied or rate limit":
		return diag.New("diagnostic.network.kind.permission", "permission denied or rate limit")
	default:
		return errors.New(value)
	}
}

func Failure(ctx context.Context, operation string, err error) error {
	cause := ctx.Err()
	if cause == nil {
		switch {
		case errors.Is(err, context.Canceled):
			cause = context.Canceled
		case errors.Is(err, context.DeadlineExceeded):
			cause = context.DeadlineExceeded
		}
	}
	if cause != nil {
		kind := "canceled"
		if errors.Is(cause, context.DeadlineExceeded) {
			kind = "timeout"
		}
		return &Error{Kind: kind, Operation: operation, cause: cause}
	}
	var safe *Error
	if errors.As(err, &safe) {
		return &Error{Kind: safe.Kind, Operation: operation, StatusCode: safe.StatusCode}
	}
	var dns *net.DNSError
	if errors.As(err, &dns) {
		return &Error{Kind: "DNS lookup", Operation: operation}
	}
	if certificateFailure(err) {
		return &Error{Kind: "TLS certificate", Operation: operation}
	}
	var record tls.RecordHeaderError
	var alert tls.AlertError
	var ech *tls.ECHRejectionError
	if errors.As(err, &record) || errors.As(err, &alert) || errors.As(err, &ech) {
		return &Error{Kind: "TLS handshake", Operation: operation}
	}
	if timedOut(err) {
		return &Error{Kind: "timeout", Operation: operation}
	}
	var op *net.OpError
	if errors.As(err, &op) && (strings.Contains(op.Op, "proxy") || strings.HasPrefix(op.Op, "socks")) {
		return &Error{Kind: "proxy connection", Operation: operation}
	}
	return &Error{Kind: "network connection", Operation: operation}
}

// url.Error and other net.Error wrappers can report Timeout=false when their
// immediate cause is a fmt wrapper. Inspect the complete error tree instead of
// letting the first matching wrapper hide a typed inner transport timeout.
func timedOut(err error) bool {
	if n, ok := err.(net.Error); ok && n.Timeout() {
		return true
	}
	switch e := err.(type) {
	case interface{ Unwrap() []error }:
		for _, cause := range e.Unwrap() {
			if timedOut(cause) {
				return true
			}
		}
	case interface{ Unwrap() error }:
		return timedOut(e.Unwrap())
	}
	return false
}

func certificateFailure(err error) bool {
	var verification *tls.CertificateVerificationError
	var unknown x509.UnknownAuthorityError
	var hostname x509.HostnameError
	var invalid x509.CertificateInvalidError
	var roots x509.SystemRootsError
	var insecure x509.InsecureAlgorithmError
	var constraint x509.ConstraintViolationError
	return errors.As(err, &verification) || errors.As(err, &unknown) ||
		errors.As(err, &hostname) || errors.As(err, &invalid) ||
		errors.As(err, &roots) || errors.As(err, &insecure) || errors.As(err, &constraint)
}

func HTTPError(operation string, status int) error {
	kind := "HTTP response"
	switch status {
	case http.StatusProxyAuthRequired:
		kind = "proxy authentication"
	case http.StatusTooManyRequests:
		kind = "rate limit"
	case http.StatusForbidden:
		kind = "permission denied or rate limit"
	}
	return &Error{Kind: kind, Operation: operation, StatusCode: status}
}
