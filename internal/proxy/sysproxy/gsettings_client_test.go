package sysproxy

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"bufio"
	"context"
	_ "embed"
	"fmt"
	"io"
	"os/exec"
	"testing"
	"time"
)

//go:embed testdata/gio_client.py
var gioClientProgram string

//go:embed testdata/firefox_client.py
var firefoxClientProgram string

// The client keeps one default GIO resolver and socket client for the entire
// session. Its origin and two test proxies listen only on IPv4 loopback.
type desktopClient struct {
	t             *testing.T
	input         io.WriteCloser
	output        *bufio.Scanner
	first, second int
}

func newDesktopClient(t *testing.T, ctx context.Context) *desktopClient {
	t.Helper()
	return startDesktopClient(t, ctx, gioClientProgram)
}

func startDesktopClient(t *testing.T, ctx context.Context, program string) *desktopClient {
	t.Helper()
	cmd := exec.CommandContext(ctx, "/usr/bin/python3", "-I", "-u", "-c", program)
	input, err := cmd.StdinPipe()
	testutil.NoError(t, err)
	cmd.Cancel = input.Close
	cmd.WaitDelay = 10 * time.Second
	output, err := cmd.StdoutPipe()
	testutil.NoError(t, err)
	testutil.NoError(t, cmd.Start())
	t.Cleanup(func() {
		input.Close()
		cmd.Wait()
	})
	c := &desktopClient{t: t, input: input, output: bufio.NewScanner(output)}
	var resolver string
	if !c.output.Scan() {
		t.Fatal("could not start the independent desktop client")
	}
	if _, err := fmt.Sscan(c.output.Text(), &c.first, &c.second, &resolver); err != nil {
		t.Fatal("desktop client did not start its loopback listeners")
	}
	t.Logf("desktop client helper PID %d, client %s", cmd.Process.Pid, resolver)
	return c
}

func (c *desktopClient) check(port int) {
	c.t.Helper()
	if _, err := fmt.Fprintln(c.input, port); err != nil {
		c.t.Fatal(err)
	}
	if !c.output.Scan() || c.output.Text() != "ok" {
		c.t.Fatalf("existing desktop client did not deliver connections to port %d with both bypasses", port)
	}
	c.t.Logf("existing desktop client confirmed actual connection route and bypasses at port %d", port)
}
