package sshconn

import (
	"errors"
	"io"
	"os"
	"path/filepath"
)

// LocalFS implements LogFS over the local filesystem for local-mode servers.
type LocalFS struct{}

func NewLocalFS() *LocalFS { return &LocalFS{} }

func (f *LocalFS) Mode() string { return "local" }

func (f *LocalFS) Close() error { return nil }

func (f *LocalFS) Stat(p string) (FileMeta, error) {
	p = ExpandPath(p)
	info, err := os.Stat(p)
	if err != nil {
		return FileMeta{}, err
	}
	return FileMeta{
		Name:      info.Name(),
		Path:      filepath.Clean(p),
		Size:      info.Size(),
		MTimeUnix: info.ModTime().UTC().Unix(),
		IsDir:     info.IsDir(),
	}, nil
}

func (f *LocalFS) ListDir(dirPath string) ([]FileMeta, error) {
	dirPath = ExpandPath(dirPath)
	entries, err := os.ReadDir(dirPath)
	if err != nil {
		return nil, err
	}
	cleanDir := filepath.Clean(dirPath)
	out := make([]FileMeta, 0, len(entries))
	for _, de := range entries {
		info, err := de.Info()
		if err != nil {
			continue
		}
		out = append(out, FileMeta{
			Name:      de.Name(),
			Path:      filepath.Join(cleanDir, de.Name()),
			Size:      info.Size(),
			MTimeUnix: info.ModTime().UTC().Unix(),
			IsDir:     de.IsDir(),
		})
	}
	return out, nil
}

func (f *LocalFS) ReadHead(p string, n int) ([]byte, error) {
	rf, err := os.Open(ExpandPath(p))
	if err != nil {
		return nil, err
	}
	defer rf.Close()
	buf := make([]byte, n)
	readN, err := io.ReadFull(rf, buf)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, err
	}
	return buf[:readN], nil
}

func (f *LocalFS) OpenRange(p string, offset int64) (io.ReadCloser, error) {
	rf, err := os.Open(ExpandPath(p))
	if err != nil {
		return nil, err
	}
	if offset > 0 {
		if _, err := rf.Seek(offset, io.SeekStart); err != nil {
			_ = rf.Close()
			return nil, err
		}
	}
	return rf, nil
}
