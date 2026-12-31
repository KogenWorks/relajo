//go:build !darwin && !linux

package runner

import "context"

func readHostResources(_ context.Context, _ string) (HostResources, error) {
	return HostResources{}, nil
}
