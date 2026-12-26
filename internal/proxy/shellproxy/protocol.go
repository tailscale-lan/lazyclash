package shellproxy

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
)

func bit(value bool) int {
	if value {
		return 1
	}
	return 0
}

func parseBit(value string) (bool, error) {
	switch value {
	case "0":
		return false, nil
	case "1":
		return true, nil
	}
	return false, fmt.Errorf("invalid state flag")
}

func parseRequest(data []byte) (Request, error) {
	var result Request
	f := strings.Fields(string(data))
	if len(f) != 6 || f[0] != "1" {
		return result, fmt.Errorf("invalid terminal proxy request")
	}
	var err error
	result.Revision, err = strconv.ParseUint(f[1], 10, 64)
	if err != nil || result.Revision == 0 {
		return Request{}, fmt.Errorf("invalid request revision")
	}
	result.Enabled, err = parseBit(f[2])
	if err != nil {
		return Request{}, err
	}
	result.Host = f[3]
	if result.Host != "127.0.0.1" {
		return Request{}, fmt.Errorf("invalid proxy host")
	}
	result.Port, err = strconv.Atoi(f[4])
	if err != nil || result.Port < 0 || result.Port > 65535 {
		return Request{}, fmt.Errorf("invalid proxy port")
	}
	result.Detach, err = parseBit(f[5])
	if err != nil {
		return Request{}, err
	}
	return result, nil
}

func requestBytes(r Request) []byte {
	return fmt.Appendf(nil, "1 %d %d %s %d %d\n", r.Revision, bit(r.Enabled), r.Host, r.Port, bit(r.Detach))
}

func parseACK(data []byte) (Acknowledgment, error) {
	var result Acknowledgment
	f := strings.Fields(string(data))
	if len(f) != 8 || f[0] != "2" {
		return result, fmt.Errorf("invalid terminal proxy acknowledgment")
	}
	if f[6] != "-" {
		if !validAuthHash(f[6]) {
			return result, fmt.Errorf("invalid acknowledgment credential fingerprint")
		}
		result.AuthHash = f[6]
	}
	var err error
	result.EndpointRevision, err = strconv.ParseUint(f[7], 10, 64)
	if err != nil {
		return result, fmt.Errorf("invalid acknowledgment endpoint revision")
	}
	result.Revision, err = strconv.ParseUint(f[1], 10, 64)
	if err != nil || result.Revision == 0 {
		return result, fmt.Errorf("invalid acknowledgment revision")
	}
	result.Enabled, err = parseBit(f[2])
	if err != nil {
		return result, err
	}
	result.Port, err = strconv.Atoi(f[3])
	if err != nil || result.Port < 0 || result.Port > 65535 {
		return result, fmt.Errorf("invalid acknowledgment port")
	}
	result.Detached, err = parseBit(f[4])
	if err != nil {
		return result, err
	}
	result.Error, err = strconv.Atoi(f[5])
	if err != nil || result.Error < 0 || result.Error > 255 {
		return result, fmt.Errorf("invalid acknowledgment error")
	}
	return result, nil
}

func parseEndpoint(data []byte) (Endpoint, uint64, error) {
	record, bypass, _ := strings.Cut(strings.TrimSuffix(string(data), "\n"), "\nbypass ")
	header, source, _ := strings.Cut(record, "\n")
	f := strings.Fields(header)
	if (len(f) != 4 && len(f) != 5) || f[0] != "1" {
		return Endpoint{}, 0, fmt.Errorf("invalid terminal proxy endpoint")
	}
	revision, err := strconv.ParseUint(f[1], 10, 64)
	if err != nil || revision == 0 {
		return Endpoint{}, 0, fmt.Errorf("invalid endpoint revision")
	}
	port, err := strconv.Atoi(f[3])
	if err != nil {
		return Endpoint{}, 0, err
	}
	endpoint := Endpoint{Host: f[2], Port: port, Bypass: bypass}
	if len(f) == 5 {
		endpoint.AuthHash = f[4]
	}
	if source != "" {
		endpoint.AuthConfig, err = strconv.Unquote(source)
		if err != nil {
			return Endpoint{}, 0, fmt.Errorf("invalid terminal proxy credential source")
		}
	}
	return endpoint, revision, validEndpoint(endpoint, false)
}

func validAuthHash(hash string) bool {
	if len(hash) != sha256.Size*2 {
		return false
	}
	_, err := hex.DecodeString(hash)
	return err == nil
}

// A child can reject an inherited marker by PID before consulting session files.
func parseSessionMarker(marker string) (int, string, error) {
	process, id, _ := strings.Cut(marker, ":")
	pid, err := strconv.Atoi(process)
	if err != nil || pid <= 0 || strconv.Itoa(pid) != process || !validID(id) {
		return 0, "", fmt.Errorf("invalid loaded Shell Integration marker; preserving the current environment")
	}
	return pid, id, nil
}
