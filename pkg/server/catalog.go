package server

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"
)

type catalog struct {
	rootDir string
}

func openCatalog(rootDir string) (*catalog, error) {
	c := &catalog{rootDir: rootDir}
	if err := os.MkdirAll(c.databasesDir(), 0o755); err != nil {
		return nil, fmt.Errorf("create database catalog: %w", err)
	}
	if err := os.MkdirAll(c.trashDir(), 0o755); err != nil {
		return nil, fmt.Errorf("create database trash: %w", err)
	}
	return c, nil
}

func (c *catalog) Exists(name string) (bool, error) {
	info, err := os.Stat(c.metadataPath(name))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("inspect database %s: %w", name, err)
	}
	return !info.IsDir(), nil
}

func (c *catalog) CreateDir(name string) (string, error) {
	path := c.databaseDir(name)
	if err := os.Mkdir(path, 0o755); err != nil {
		if errors.Is(err, os.ErrExist) {
			return "", fmt.Errorf("%w: %s", ErrDatabaseExists, name)
		}
		return "", fmt.Errorf("create database directory %s: %w", name, err)
	}
	return path, nil
}

func (c *catalog) Delete(name string) error {
	retired, err := c.retire(name)
	if err != nil {
		return err
	}
	if err := os.RemoveAll(retired); err != nil {
		return fmt.Errorf("purge retired database %s at %s: %w", name, retired, err)
	}
	return nil
}

func (c *catalog) retire(name string) (string, error) {
	source := c.databaseDir(name)
	retired := filepath.Join(c.trashDir(), fmt.Sprintf("%s-%d", name, time.Now().UTC().UnixNano()))
	if err := os.Rename(source, retired); err != nil {
		return "", fmt.Errorf("retire database %s: %w", name, err)
	}
	return retired, nil
}

func (c *catalog) List() ([]string, error) {
	entries, err := os.ReadDir(c.databasesDir())
	if err != nil {
		return nil, fmt.Errorf("list databases: %w", err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() || !validDatabaseName(entry.Name()) {
			continue
		}
		exists, err := c.Exists(entry.Name())
		if err != nil {
			return nil, err
		}
		if exists {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	return names, nil
}

func (c *catalog) databasesDir() string {
	return filepath.Join(c.rootDir, databasesDirName)
}

func (c *catalog) trashDir() string {
	return filepath.Join(c.rootDir, "trash")
}

func (c *catalog) databaseDir(name string) string {
	return filepath.Join(c.databasesDir(), name)
}

func (c *catalog) metadataPath(name string) string {
	return filepath.Join(c.databaseDir(name), "meta", "meta.db")
}
