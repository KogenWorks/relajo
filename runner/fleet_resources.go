package runner

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

const fleetResourcesLifetime = 5 * time.Second

type cachedResources struct {
	ReadAt    time.Time     `json:"read_at"`
	Resources HostResources `json:"resources"`
}

func (q FleetQuery) startResourceReading(ctx context.Context) <-chan HostResources {
	done := make(chan HostResources, 1)
	path := q.Store.Path + ".resources.json"
	go func() {
		done <- recentResources(ctx, path)
	}()
	return done
}

func recentResources(ctx context.Context, path string) HostResources {
	if data, err := os.ReadFile(path); err == nil {
		var cached cachedResources
		if json.Unmarshal(data, &cached) == nil {
			if age := time.Since(cached.ReadAt); age >= 0 && age < fleetResourcesLifetime {
				return cached.Resources
			}
		}
	}
	resources, err := DefaultResourceReader{}.ReadResources(ctx, ".")
	if err == nil && ctx.Err() == nil {
		_ = saveResources(path, cachedResources{ReadAt: time.Now(), Resources: resources})
	}
	return resources
}

func saveResources(path string, cached cachedResources) (err error) {
	data, err := json.Marshal(cached)
	if err != nil {
		return err
	}
	temporary, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, os.Remove(temporary.Name()))
		}
	}()
	_, writeErr := temporary.Write(data)
	if err := errors.Join(writeErr, temporary.Close()); err != nil {
		return err
	}
	return os.Rename(temporary.Name(), path)
}
