package tun

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os/exec"
	"regexp"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo"
)

type Client struct {
	Service, Instance, Key string
	// A cold start uses the manager's invocation ID across pre/post hooks.
	// An interactive transition gets a fresh operation ID.
	Operation string
}

func NewClient(service, instance, key string) Client {
	return Client{Service: service, Instance: instance, Key: key, Operation: NewOperation()}
}

// AuthorizationError decodes only the installer's reserved exit statuses.
// Never expose sudo command lines or terminal output in application errors.
func AuthorizationError(err error, installing bool) error {
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		return err
	}
	if installing && exit.ProcessState != nil {
		switch exit.ExitCode() {
		case 65:
			return diag.New("diagnostic.runtime.tunDigest", "The binary failed verification. Installation stopped. Download the official release again.")
		case 69:
			return diag.New("diagnostic.runtime.tunDownload", "Could not fetch the release digest. Check system curl and access to GitHub, then retry.")
		case 73:
			return diag.New("diagnostic.runtime.tunInstall", "Could not install the TUN helper safely. Check the system directory permissions.")
		}
	}
	return diag.New("diagnostic.runtime.tunDenied", "TUN authorization was not confirmed. Check sudo access and the TUN helper.")
}

func ValidOperation(id string) bool { return validInvocation.MatchString(id) }

func NewOperation() string {
	var b [16]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func validName(name string) bool {
	_, err := mihomo.ManagedTUN(name)
	return len(name) <= 200 && err == nil
}

var validKey = regexp.MustCompile(`^[0-9a-f]{48}$`)

func (c Client) valid() bool {
	return validName(c.Service) && validID.MatchString(c.Instance) && validKey.MatchString(c.Key) && validInvocation.MatchString(c.Operation)
}

// The wire format deliberately has no UID, filesystem path, interface name,
// routing option or shell command. The worker reconstructs the policy.
type request struct {
	Verb, Service, Instance, Key, Operation string
	PID                                     int
	StartTicks                              uint64
}

type response struct {
	Error  string
	Active bool
}

func (c Client) identity() request {
	return request{Service: c.Service, Instance: c.Instance, Key: c.Key, Operation: c.Operation}
}
