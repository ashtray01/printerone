//go:build windows

package instance

import (
	"errors"
	"fmt"
	"os"
	"testing"
)

func TestAcquireRejectsSecondInstance(t *testing.T) {
	name := fmt.Sprintf("%s.test.%d", mutexName, os.Getpid())
	first, err := acquireNamed(name)
	if err != nil {
		t.Fatalf("acquire first instance: %v", err)
	}
	defer first.Close()

	second, err := acquireNamed(name)
	if second != nil {
		second.Close()
	}
	if !errors.Is(err, ErrAlreadyRunning) {
		t.Fatalf("second acquisition error = %v, want ErrAlreadyRunning", err)
	}
}
