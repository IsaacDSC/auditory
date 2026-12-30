package cluster

import (
	"encoding/json"
	"fmt"
	"io"
	"sync"

	"github.com/IsaacDSC/auditory/internal/audit"
	"github.com/IsaacDSC/auditory/internal/store"
	"github.com/hashicorp/raft"
)

const (
	commandEvents    = "events"
	commandPublished = "published"
)

type command struct {
	Type      string            `json:"type"`
	Events    []audit.DataAudit `json:"events,omitempty"`
	Published uint64            `json:"published,omitempty"`
}

type applyResult struct {
	First uint64
	Last  uint64
}

type storedEvent struct {
	Index uint64          `json:"index"`
	Event audit.DataAudit `json:"event"`
}

type fsm struct {
	mu            sync.RWMutex
	next          uint64
	lastPublished uint64
	events        []storedEvent
	pendingBytes  int
	published     chan struct{}
}

func newFSM() *fsm {
	return &fsm{next: 1, published: make(chan struct{}, 1)}
}

func (f *fsm) Apply(log *raft.Log) any {
	var cmd command
	if err := json.Unmarshal(log.Data, &cmd); err != nil {
		return fmt.Errorf("decode command: %w", err)
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	switch cmd.Type {
	case commandEvents:
		first := f.next
		for _, event := range cmd.Events {
			raw, _ := json.Marshal(event)
			f.events = append(f.events, storedEvent{Index: f.next, Event: event})
			if f.next > f.lastPublished {
				f.pendingBytes += len(raw)
			}
			f.next++
		}
		return applyResult{First: first, Last: f.next - 1}
	case commandPublished:
		if cmd.Published > f.lastPublished {
			f.lastPublished = cmd.Published
			f.pendingBytes = 0
			kept := f.events[:0]
			for _, event := range f.events {
				if event.Index > f.lastPublished {
					raw, _ := json.Marshal(event.Event)
					f.pendingBytes += len(raw)
					kept = append(kept, event)
				}
			}
			f.events = kept
			select {
			case f.published <- struct{}{}:
			default:
			}
		}
		return applyResult{First: cmd.Published, Last: cmd.Published}
	default:
		return fmt.Errorf("unknown command %s", cmd.Type)
	}
}

func (f *fsm) Snapshot() (raft.FSMSnapshot, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	payload, err := json.Marshal(snapshotState{
		Next:          f.next,
		LastPublished: f.lastPublished,
		Events:        append([]storedEvent(nil), f.events...),
	})
	if err != nil {
		return nil, err
	}
	return &fsmSnapshot{data: payload}, nil
}

func (f *fsm) Restore(rc io.ReadCloser) error {
	defer func() { _ = rc.Close() }()
	var state snapshotState
	if err := json.NewDecoder(rc).Decode(&state); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.next = state.Next
	f.lastPublished = state.LastPublished
	f.events = state.Events
	f.pendingBytes = 0
	for _, event := range f.events {
		raw, _ := json.Marshal(event.Event)
		f.pendingBytes += len(raw)
	}
	return nil
}

func (f *fsm) pending() []store.IndexedAudit {
	f.mu.RLock()
	defer f.mu.RUnlock()
	out := make([]store.IndexedAudit, 0, len(f.events))
	for _, event := range f.events {
		out = append(out, store.IndexedAudit{Index: event.Index, Event: event.Event})
	}
	return out
}

func (f *fsm) pendingSize() int {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.pendingBytes
}

func (f *fsm) hasIndex(index uint64) bool {
	f.mu.RLock()
	defer f.mu.RUnlock()
	if index == 0 || index >= f.next {
		return false
	}
	if index <= f.lastPublished {
		return true
	}
	for _, event := range f.events {
		if event.Index == index {
			return true
		}
	}
	return false
}

func (f *fsm) eventAt(index uint64) (storedEvent, bool) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	for _, event := range f.events {
		if event.Index == index {
			return event, true
		}
	}
	return storedEvent{}, false
}

type snapshotState struct {
	Next          uint64        `json:"next"`
	LastPublished uint64        `json:"last_published"`
	Events        []storedEvent `json:"events"`
}

type fsmSnapshot struct {
	data []byte
}

func (s *fsmSnapshot) Persist(sink raft.SnapshotSink) error {
	if _, err := sink.Write(s.data); err != nil {
		_ = sink.Cancel()
		return err
	}
	return sink.Close()
}

func (s *fsmSnapshot) Release() {}
