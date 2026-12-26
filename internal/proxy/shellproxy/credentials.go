package shellproxy

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/url"
	"os"
	"path/filepath"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/store"
)

func proxyUserHash(user *url.Userinfo) string {
	sum := sha256.Sum256([]byte(user.String()))
	return hex.EncodeToString(sum[:])
}

// UseCredentials pins the selected account without copying its password into
// session or pending files. The hook reads it only when applying this endpoint.
func (e *Endpoint) UseCredentials(config string, user *url.Userinfo) {
	e.AuthConfig, e.AuthHash = config, proxyUserHash(user)
}

// HookUserinfo returns URL-escaped user information to the calling prompt hook.
// A change of account, port or request during synchronization is retried on the next prompt.
func (m *Manager) HookUserinfo(port int, authHash string) (string, error) {
	pid, id, err := parseSessionMarker(os.Getenv(SessionVariable))
	if err != nil {
		return "", err
	}
	record, err := m.sourceSession(id)
	if err != nil {
		return "", err
	}
	if record.Owner.PID != pid {
		return "", errors.New("shell session PID changed")
	}
	request, err := m.readRequest(id)
	if err != nil {
		return "", err
	}
	stale := errors.New("terminal proxy credential source changed")
	if !request.Enabled || request.Port == 0 || request.Detach || !validAuthHash(authHash) {
		return "", stale
	}
	raw, err := privateRead(filepath.Join(m.sessionDir(id), "endpoint"))
	if err != nil {
		return "", err
	}
	endpoint, _, err := parseEndpoint(raw)
	if err != nil || endpoint.Port != port || endpoint.AuthHash != authHash {
		return "", stale
	}
	config, err := store.Read(endpoint.AuthConfig)
	if err != nil {
		return "", stale
	}
	users, _, err := mihomo.ConfigProxyAccess(config)
	user := mihomo.FirstProxyUser(users)
	if err != nil || user == nil || proxyUserHash(user) != authHash {
		return "", stale
	}
	return user.String(), nil
}
