package sessions

import "sync"

type scanPhase string

const (
	scanIdle        scanPhase = "idle"
	scanDiscovering scanPhase = "discovering"
	scanReading     scanPhase = "reading"
	scanIndexing    scanPhase = "indexing"
	scanSaving      scanPhase = "saving"
)

type ScanProgress struct {
	Phase     scanPhase `json:"phase"`
	Completed int       `json:"completed"`
	Total     int       `json:"total"`
}

type progressState struct {
	mu    sync.Mutex
	value ScanProgress
}

func (p *progressState) start(phase scanPhase, total int) {
	p.mu.Lock()
	p.value = ScanProgress{Phase: phase, Total: total}
	p.mu.Unlock()
}

func (p *progressState) advance() {
	p.mu.Lock()
	p.value.Completed++
	p.mu.Unlock()
}

// Progress is available independently of the lock held by a running scan.
func (s *Store) Progress() ScanProgress {
	s.progress.mu.Lock()
	defer s.progress.mu.Unlock()
	current := s.progress.value
	if current.Phase == "" {
		current.Phase = scanIdle
	}
	return current
}
