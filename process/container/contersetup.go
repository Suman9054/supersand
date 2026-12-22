package container

import (
	"fmt"
	"os"
	"syscall"
)

// fail writes a diagnostic message to the readiness pipe (fd 3) and exits.
func fail(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	if f := os.NewFile(3, "ready"); f != nil {
		fmt.Fprintf(f, "ERR:%s", msg)
		f.Close()
	}
	fmt.Fprintln(os.Stderr, msg)
	os.Exit(1)
}

func Runcontainer() error {
	if err := syscall.Mount("", "/", "", syscall.MS_PRIVATE|syscall.MS_REC, ""); err != nil {
		fail("error making / private: %v", err)
	}
	if f := os.NewFile(3, "ready"); f != nil {
		_ = f.Close()
	}

	return nil
}
