package sessions

import (
	"context"
	"encoding/gob"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/klauspost/compress/zstd"
)

const (
	legacySessionCacheVersion = 2
	sessionCacheVersion       = 3
	archiveCacheVersion       = 4
)

type diskCachePayload struct {
	Version    int
	Entries    []diskCacheEntry // Version 2 stored the entire cache as one gob value.
	EntryCount int
}

type diskCacheEntry struct {
	Agent        string
	Path         string
	Size         int64
	MtimeUnix    int64
	HasWAL       bool
	WALSize      int64
	WALMtimeUnix int64
	BadLines     int
	Session      Session
	Updated      time.Time
	ParentRef    string
	Revision     string
	BodyCount    int
	BodyLast     string
}

func (entry diskCacheEntry) source() source {
	src := source{agent: entry.Agent, path: entry.Path}
	if databaseName(src.agent) != "" {
		src.sessionID = entry.Session.ID
	}
	return src
}

// SetCachePath configures a persistent disk cache file used to speed up cold restarts.
func (s *Store) SetCachePath(path string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cachePath = path
	s.diskLoaded = false
	s.disk = nil
	s.diskSize = 0
	s.diskDirty = len(s.files) > 0
}

func (s *Store) ensureDiskCacheLoaded() {
	if s.diskLoaded || s.cachePath == "" {
		return
	}
	s.diskLoaded = true
	if s.archive != nil && s.readDiskCache(s.cachePath+".index") {
		return
	}
	if s.readDiskCache(s.cachePath) && s.archive != nil {
		s.diskDirty = true
	}
}

// ReadCachedSessionHeaders reads persisted session metadata headers from the disk cache
// without opening the exclusive session-bodies archive database.
func ReadCachedSessionHeaders(cachePath string) ([]Session, bool) {
	if strings.TrimSpace(cachePath) == "" {
		return nil, false
	}
	for _, path := range []string{cachePath + ".index", cachePath} {
		if sessions, ok := readCachedSessionHeadersFile(path); ok {
			return sessions, true
		}
	}
	return nil, false
}

func readCachedSessionHeadersFile(path string) ([]Session, bool) {
	file, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer file.Close()
	dec, err := zstd.NewReader(file, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(64<<20))
	if err != nil {
		return nil, false
	}
	defer dec.Close()
	decoder := gob.NewDecoder(dec)
	var payload diskCachePayload
	if err := decoder.Decode(&payload); err != nil {
		return nil, false
	}
	var out []Session
	switch payload.Version {
	case legacySessionCacheVersion:
		out = make([]Session, 0, len(payload.Entries))
		for _, entry := range payload.Entries {
			if entry.Session.ID != "" {
				entry.Session.Messages = nil
				out = append(out, entry.Session)
			}
		}
	case sessionCacheVersion, archiveCacheVersion:
		if payload.EntryCount < 0 || len(payload.Entries) != 0 {
			return nil, false
		}
		out = make([]Session, 0, payload.EntryCount)
		for range payload.EntryCount {
			var entry diskCacheEntry
			if err := decoder.Decode(&entry); err != nil {
				return nil, false
			}
			if entry.Session.ID != "" {
				entry.Session.Messages = nil
				out = append(out, entry.Session)
			}
		}
	default:
		return nil, false
	}
	return out, len(out) > 0
}

func (s *Store) readDiskCache(path string) bool {
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	dec, err := zstd.NewReader(file, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(64<<20))
	if err != nil {
		return false
	}
	defer dec.Close()
	decoder := gob.NewDecoder(dec)
	var payload diskCachePayload
	if err := decoder.Decode(&payload); err != nil {
		return false
	}
	entries := make(map[source]diskCacheEntry, len(payload.Entries))
	switch payload.Version {
	case legacySessionCacheVersion:
		for _, entry := range payload.Entries {
			entries[entry.source()] = entry
		}
	case sessionCacheVersion, archiveCacheVersion:
		if payload.EntryCount < 0 || len(payload.Entries) != 0 {
			return false
		}
		for range payload.EntryCount {
			var entry diskCacheEntry
			if err := decoder.Decode(&entry); err != nil {
				return false
			}
			if entry.BodyCount > 0 {
				if s.archive == nil {
					return false
				}
				entry.Session.body = s.archive.reference(entry.Revision, entry.BodyCount, entry.BodyLast)
				if entry.Session.body == nil {
					return false
				}
			}
			entries[entry.source()] = entry
		}
		if len(entries) != payload.EntryCount {
			return false
		}
	default:
		return false
	}
	if decoder.Decode(&struct{}{}) != io.EOF {
		return false
	}
	s.disk = entries
	s.diskSize = len(entries)
	s.diskDirty = s.diskDirty || payload.Version == legacySessionCacheVersion
	return true
}

func (s *Store) saveDiskCache(files map[source]*cachedFile) bool {
	path := s.cachePath
	version := sessionCacheVersion
	if s.archive != nil {
		path += ".index"
		version = archiveCacheVersion
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return false
	}
	tmp, err := os.CreateTemp(dir, ".sessions-cache-*.tmp")
	if err != nil {
		return false
	}
	tmpPath := tmp.Name()
	enc, err := zstd.NewWriter(tmp,
		zstd.WithEncoderLevel(zstd.SpeedFastest),
		zstd.WithEncoderConcurrency(1),
		zstd.WithWindowSize(1<<20),
	)
	if err != nil {
		tmp.Close()
		_ = os.Remove(tmpPath)
		return false
	}
	encodeErr := encodeDiskCache(gob.NewEncoder(enc), files, version)
	closeEncErr := enc.Close()
	closeFileErr := tmp.Close()
	if encodeErr != nil || closeEncErr != nil || closeFileErr != nil {
		_ = os.Remove(tmpPath)
		return false
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return false
	}
	return true
}

func encodeDiskCache(encoder *gob.Encoder, files map[source]*cachedFile, version int) error {
	// Write one gob value per source to bound temporary buffers by a single transcript.
	if err := encoder.Encode(diskCachePayload{Version: version, EntryCount: len(files)}); err != nil {
		return err
	}
	for src, file := range files {
		entry := diskCacheEntry{
			Agent:     src.agent,
			Path:      src.path,
			Size:      file.info.Size(),
			MtimeUnix: file.info.ModTime().UnixNano(),
			BadLines:  file.badLines,
			Session:   file.parsed.session,
			Updated:   file.parsed.updated,
			ParentRef: file.parsed.parentRef,
			Revision:  file.messageRevision,
		}
		if body := entry.Session.body; body != nil {
			if version == archiveCacheVersion {
				entry.BodyCount, entry.BodyLast = body.count, body.last
			} else {
				session, err := entry.Session.WithMessages(context.Background())
				if err != nil {
					return err
				}
				entry.Session = session
			}
		}
		if file.wal != nil {
			entry.HasWAL = true
			entry.WALSize = file.wal.Size()
			entry.WALMtimeUnix = file.wal.ModTime().UnixNano()
		}
		if err := encoder.Encode(&entry); err != nil {
			return err
		}
	}
	return nil
}

func (src source) refreshWithDisk(old *cachedFile, disk *diskCacheEntry) (*cachedFile, bool, error) {
	if old == nil && disk != nil {
		if info, err := os.Stat(src.path); err == nil && info.Mode().IsRegular() &&
			info.Size() == disk.Size && info.ModTime().UnixNano() == disk.MtimeUnix {
			var walInfo os.FileInfo
			matched := true
			if src.agent == "antigravity" {
				wi, werr := os.Stat(src.path + "-wal")
				switch {
				case werr == nil:
					matched = disk.HasWAL && wi.Size() == disk.WALSize && wi.ModTime().UnixNano() == disk.WALMtimeUnix
					walInfo = wi
				case os.IsNotExist(werr):
					matched = !disk.HasWAL
				default:
					matched = false
				}
			}
			if matched {
				return disk.restore(info, walInfo), false, nil
			}
		}
	}
	file, err := src.refresh(old)
	changed := err == nil && file != nil && file != old
	return file, changed, err
}

func (disk diskCacheEntry) restore(info, walInfo os.FileInfo) *cachedFile {
	return &cachedFile{
		info:            info,
		wal:             walInfo,
		badLines:        disk.BadLines,
		messageRevision: disk.Revision,
		parsed: candidate{
			session:   disk.Session,
			updated:   disk.Updated,
			parentRef: disk.ParentRef,
		},
	}
}
