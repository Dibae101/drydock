//go:build !linux && !darwin

package servicerelease

import (
	"errors"
	"os"
)

func lockRoute(string) (*os.File, error) {
	return nil, errors.New("durable private routing requires Linux or macOS")
}
