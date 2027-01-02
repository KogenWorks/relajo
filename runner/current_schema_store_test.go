package runner

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
)

var currentSchemaDatabase = sync.OnceValues(func() (database []byte, err error) {
	dir, err := os.MkdirTemp("", "current-schema")
	if err != nil {
		return nil, err
	}
	defer func() {
		err = errors.Join(err, os.RemoveAll(dir))
	}()
	path := filepath.Join(dir, "rel.db")
	store, err := OpenStore(path)
	if err != nil {
		return nil, err
	}
	if err := store.Close(); err != nil {
		return nil, err
	}
	return os.ReadFile(path)
})

func CopyCurrentSchemaDatabase(path string) (err error) {
	database, err := currentSchemaDatabase()
	if err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	defer func() {
		err = errors.Join(err, file.Close())
	}()
	_, err = file.Write(database)
	return err
}

func OpenStoreOnCurrentSchemaCopy(path string) (*Store, error) {
	if err := CopyCurrentSchemaDatabase(path); err != nil {
		return nil, err
	}
	return OpenStore(path)
}
