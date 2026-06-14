package coldstorage

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Backend stores cold SSTable files off the local hot tier.
type Backend interface {
	Upload(localPath, key string) error
	Download(key, localPath string) error
	Delete(key string) error
}

// LocalBackend copies files to a directory (dev/test without S3).
type LocalBackend struct {
	Root string
}

func NewLocalBackend(root string) (*LocalBackend, error) {
	if err := os.MkdirAll(root, 0755); err != nil {
		return nil, err
	}
	return &LocalBackend{Root: root}, nil
}

func (b *LocalBackend) Upload(localPath, key string) error {
	dst := filepath.Join(b.Root, filepath.FromSlash(key))
	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return err
	}
	return copyFile(localPath, dst)
}

func (b *LocalBackend) Download(key, localPath string) error {
	src := filepath.Join(b.Root, filepath.FromSlash(key))
	if err := os.MkdirAll(filepath.Dir(localPath), 0755); err != nil {
		return err
	}
	return copyFile(src, localPath)
}

func (b *LocalBackend) Delete(key string) error {
	err := os.Remove(filepath.Join(b.Root, filepath.FromSlash(key)))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("open src: %w", err)
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return fmt.Errorf("create dst: %w", err)
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return fmt.Errorf("copy: %w", err)
	}
	return out.Close()
}
