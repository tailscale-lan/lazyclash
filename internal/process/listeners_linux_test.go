package process

import (
	"net"
	"os"
	"testing"
)

func TestOwnsUDPRequiresTheProcessSocket(t *testing.T) {
	udp, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer udp.Close()
	ports := []int{0, udp.LocalAddr().(*net.UDPAddr).Port}
	if !OwnsUDP(os.Getpid(), ports) || OwnsUDP(os.Getppid(), ports) {
		t.Fatal("readiness did not distinguish UDP socket owners")
	}
	_ = udp.Close()
	if OwnsUDP(os.Getpid(), ports) {
		t.Fatal("closed UDP listener reported ready")
	}
}

func TestOwnsTCPRequiresTheProcessSocket(t *testing.T) {
	for _, address := range []string{"127.0.0.1:0", "[::1]:0", "0.0.0.0:0", "[::]:0"} {
		t.Run(address, func(t *testing.T) {
			listener, err := net.Listen("tcp", address)
			if err != nil {
				t.Skipf("address unavailable: %v", err)
			}
			defer listener.Close()
			host, _, _ := net.SplitHostPort(address)
			_, port, _ := net.SplitHostPort(listener.Addr().String())
			bind := net.JoinHostPort(host, port)
			if !OwnsTCP(os.Getpid(), bind) || OwnsTCP(os.Getppid(), bind) {
				t.Fatal("readiness did not distinguish TCP socket owners")
			}
		})
	}
}
