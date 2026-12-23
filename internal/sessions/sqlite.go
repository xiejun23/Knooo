package sessions

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

type sqliteSnapshot struct {
	info, wal os.FileInfo
}

func databaseSnapshot(path string) (sqliteSnapshot, error) {
	info, err := os.Stat(path)
	if err != nil {
		return sqliteSnapshot{}, err
	}
	return sqliteSnapshotWithInfo(path, info)
}

func sqliteSnapshotWithInfo(path string, info os.FileInfo) (sqliteSnapshot, error) {
	if !info.Mode().IsRegular() {
		return sqliteSnapshot{}, fmt.Errorf("%s: expected a regular database file", path)
	}
	wal, err := os.Lstat(path + "-wal")
	switch {
	case errors.Is(err, os.ErrNotExist):
		wal = nil
	case err != nil:
		return sqliteSnapshot{}, err
	case !wal.Mode().IsRegular():
		return sqliteSnapshot{}, fmt.Errorf("%s-wal: expected a regular WAL file", path)
	case wal.Size() == 0:
		wal = nil
	}
	return sqliteSnapshot{info, wal}, nil
}

func (snapshot sqliteSnapshot) same(other sqliteSnapshot) bool {
	return sameSnapshot(snapshot.info, other.info) && (snapshot.wal == nil && other.wal == nil ||
		snapshot.wal != nil && other.wal != nil && sameSnapshot(snapshot.wal, other.wal))
}

func (snapshot sqliteSnapshot) read(path string, query func(*sql.DB) error) error {
	dbPath, options := path, "mode=ro&immutable=1"
	if snapshot.wal != nil || strings.HasPrefix(filepath.ToSlash(path), "//") {
		dir, err := os.MkdirTemp("", "knooo-sqlite-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		dbPath, options = filepath.Join(dir, "conversation.db"), "mode=ro"
		if err := copyDatabaseFile(path, dbPath, snapshot.info.Size()); err != nil {
			return err
		}
		if snapshot.wal != nil {
			if err := copyDatabaseFile(path+"-wal", dbPath+"-wal", snapshot.wal.Size()); err != nil {
				return err
			}
		}
	}
	uriPath := filepath.ToSlash(dbPath)
	if !strings.HasPrefix(uriPath, "/") {
		uriPath = "/" + uriPath
	}
	uri := url.URL{Scheme: "file", Path: uriPath, RawQuery: options}
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return err
	}
	defer db.Close()
	if err := query(db); err != nil {
		return err
	}
	current, err := databaseSnapshot(path)
	if err != nil {
		return err
	}
	if !snapshot.same(current) {
		return fmt.Errorf("%s: database changed during scan", path)
	}
	return nil
}

func copyDatabaseFile(path, destination string, size int64) error {
	source, err := os.Open(path)
	if err != nil {
		return err
	}
	defer source.Close()
	target, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, copyErr := io.CopyN(target, source, size)
	return errors.Join(copyErr, target.Close())
}
