package server

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

type catalog struct {
	rootDir string
}

func openCatalog(rootDir string) (*catalog, error) {
	c := &catalog{rootDir: rootDir}
	if err := os.MkdirAll(c.databasesDir(), 0o755); err != nil {
		return nil, fmt.Errorf("create database catalog: %w", err)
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
	if err := os.RemoveAll(c.databaseDir(name)); err != nil {
		return fmt.Errorf("delete database %s: %w", name, err)
	}
	return nil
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

func (c *catalog) databaseDir(name string) string {
	return filepath.Join(c.databasesDir(), name)
}

func (c *catalog) metadataPath(name string) string {
	return filepath.Join(c.databaseDir(name), "meta", "meta.db")
}
