package tun

import (
	"fmt"
	"os"

	"golang.org/x/sys/unix"

	"github.com/nelvko/lazyclash/internal/process"
)

func canManage() bool { return os.Geteuid() == 0 }

func networkNamespace() (string, error) {
	return process.NamespaceID(0, process.NetworkNamespace)
}

// The device disappears with this fd until its tagged identity has been
// durably recorded. IFF_TUN_EXCL disallows attaching to a raced foreign TUN.
func openDevice(name string, uid int) (func() error, func(), error) {
	ifr, err := unix.NewIfreq(name)
	if err != nil {
		return nil, nil, err
	}
	fd, err := unix.Open("/dev/net/tun", unix.O_RDWR|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return nil, nil, fmt.Errorf("open /dev/net/tun: %w", err)
	}
	ifr.SetUint16(unix.IFF_TUN | unix.IFF_NO_PI | unix.IFF_TUN_EXCL)
	if err := unix.IoctlIfreq(fd, unix.TUNSETIFF, ifr); err != nil {
		unix.Close(fd)
		return nil, nil, fmt.Errorf("create TUN interface: %w", err)
	}
	persist := func() error {
		if err := unix.IoctlSetInt(fd, unix.TUNSETOWNER, uid); err != nil {
			return fmt.Errorf("set TUN owner: %w", err)
		}
		return unix.IoctlSetInt(fd, unix.TUNSETPERSIST, 1)
	}
	return persist, func() { unix.Close(fd) }, nil
}
