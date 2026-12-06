package repository

import (
	"fmt"
	"os"
	"sort"
	"sync"

	"github.com/muidea/workorch/internal/pkg/common"
)

// EntityCodec binds ID extraction, deep cloning, and optional domain/wire mapping.
type EntityCodec[ID ~string, DomainT any, WireT any] struct {
	ExtractID func(DomainT) ID
	Clone     func(DomainT) DomainT
	ToWire    func(DomainT) (WireT, error)
	FromWire  func(WireT) (DomainT, error)
	FilePerm  os.FileMode
}

// IdentityEntityCodec constructs a same-type codec where DomainT and WireT match.
func IdentityEntityCodec[ID ~string, T any](extractID func(T) ID, clone func(T) T, perm os.FileMode) EntityCodec[ID, T, T] {
	return EntityCodec[ID, T, T]{
		ExtractID: extractID,
		Clone:     clone,
		ToWire:    func(value T) (T, error) { return value, nil },
		FromWire:  func(value T) (T, error) { return value, nil },
		FilePerm:  perm,
	}
}

// Validate checks codec invariants and allowed file permissions (0, 0o600, 0o644).
func (c EntityCodec[ID, DomainT, WireT]) Validate() error {
	if c.ExtractID == nil || c.Clone == nil || c.ToWire == nil || c.FromWire == nil {
		return fmt.Errorf("entity codec requires ExtractID, Clone, ToWire, and FromWire")
	}
	if c.FilePerm != 0 && c.FilePerm != 0o600 && c.FilePerm != 0o644 {
		return fmt.Errorf("entity codec file permissions invalid: %o", c.FilePerm)
	}
	return nil
}

// EffectiveFilePerm returns the normalized file permission (0o644 when unset).
func (c EntityCodec[ID, DomainT, WireT]) EffectiveFilePerm() os.FileMode {
	if c.FilePerm == 0 {
		return 0o644
	}
	return c.FilePerm
}

// CodecStore defines the shared semantic contract implemented by MemTable,
// FileMapTable, and FileDirTable.
type CodecStore[ID ~string, DomainT any] interface {
	Create(item DomainT) error
	Get(id ID) (DomainT, bool, error)
	List(filter func(DomainT) bool) ([]DomainT, error)
	Update(item DomainT) error
	PutCAS(id ID, expectedRev uint64, next DomainT, extractRev func(DomainT) uint64) error
	Delete(id ID) error
}

// MemTable provides an in-memory CodecStore with RWMutex synchronization and
// detached clones on read/write.
type MemTable[ID ~string, DomainT any] struct {
	mu        sync.RWMutex
	items     map[ID]DomainT
	extractID func(DomainT) ID
	clone     func(DomainT) DomainT
}

// NewMemTable creates a synchronized in-memory CodecStore.
func NewMemTable[ID ~string, DomainT any](extractID func(DomainT) ID, clone func(DomainT) DomainT) *MemTable[ID, DomainT] {
	return &MemTable[ID, DomainT]{
		items:     make(map[ID]DomainT),
		extractID: extractID,
		clone:     clone,
	}
}

func (m *MemTable[ID, DomainT]) validateConfig() error {
	if m == nil || m.extractID == nil || m.clone == nil {
		return common.ErrInvalidArgument
	}
	return nil
}

func (m *MemTable[ID, DomainT]) Create(item DomainT) error {
	if err := m.validateConfig(); err != nil {
		return err
	}
	id := m.extractID(item)
	if id == "" {
		return common.ErrInvalidArgument
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.items == nil {
		m.items = make(map[ID]DomainT)
	}
	if _, exists := m.items[id]; exists {
		return common.ErrConflict
	}
	m.items[id] = m.clone(item)
	return nil
}

func (m *MemTable[ID, DomainT]) Get(id ID) (DomainT, bool, error) {
	var zero DomainT
	if err := m.validateConfig(); err != nil {
		return zero, false, err
	}
	if id == "" {
		return zero, false, nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	item, ok := m.items[id]
	if !ok {
		return zero, false, nil
	}
	if m.extractID(item) != id {
		return zero, false, common.ErrConflict
	}
	return m.clone(item), true, nil
}

func (m *MemTable[ID, DomainT]) List(filter func(DomainT) bool) ([]DomainT, error) {
	if err := m.validateConfig(); err != nil {
		return nil, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	keys := make([]string, 0, len(m.items))
	for id := range m.items {
		keys = append(keys, string(id))
	}
	sort.Strings(keys)
	ret := make([]DomainT, 0, len(keys))
	for _, rawKey := range keys {
		id := ID(rawKey)
		item := m.items[id]
		if m.extractID(item) != id {
			return nil, common.ErrConflict
		}
		if filter != nil && !filter(item) {
			continue
		}
		ret = append(ret, m.clone(item))
	}
	return ret, nil
}

func (m *MemTable[ID, DomainT]) Update(item DomainT) error {
	if err := m.validateConfig(); err != nil {
		return err
	}
	id := m.extractID(item)
	if id == "" {
		return common.ErrInvalidArgument
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.items[id]; !exists {
		return common.ErrNotFound
	}
	m.items[id] = m.clone(item)
	return nil
}

func (m *MemTable[ID, DomainT]) PutCAS(id ID, expectedRev uint64, next DomainT, extractRev func(DomainT) uint64) error {
	if err := m.validateConfig(); err != nil {
		return err
	}
	if id == "" || extractRev == nil || m.extractID(next) != id {
		return common.ErrInvalidArgument
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.items == nil {
		m.items = make(map[ID]DomainT)
	}
	existing, exists := m.items[id]
	if !exists {
		if expectedRev > 0 {
			return common.ErrNotFound
		}
		m.items[id] = m.clone(next)
		return nil
	}
	if extractRev(existing) != expectedRev {
		return common.ErrConflict
	}
	m.items[id] = m.clone(next)
	return nil
}

func (m *MemTable[ID, DomainT]) Delete(id ID) error {
	if err := m.validateConfig(); err != nil {
		return err
	}
	if id == "" {
		return common.ErrNotFound
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.items[id]; !exists {
		return common.ErrNotFound
	}
	delete(m.items, id)
	return nil
}

// DeleteMatching removes all entries accepted by filter and returns the deleted count.
func (m *MemTable[ID, DomainT]) DeleteMatching(filter func(DomainT) bool) int {
	if m == nil || filter == nil {
		return 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	deleted := 0
	for id, item := range m.items {
		if filter(item) {
			delete(m.items, id)
			deleted++
		}
	}
	return deleted
}

// Mutate applies an atomic read-modify callback under the table write lock.
func (m *MemTable[ID, DomainT]) Mutate(fn func(items map[ID]DomainT) error) error {
	if err := m.validateConfig(); err != nil {
		return err
	}
	if fn == nil {
		return common.ErrInvalidArgument
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.items == nil {
		m.items = make(map[ID]DomainT)
	}
	return fn(m.items)
}

// Read executes a read-only inspection callback under the table read lock.
func (m *MemTable[ID, DomainT]) Read(fn func(items map[ID]DomainT) error) error {
	if err := m.validateConfig(); err != nil {
		return err
	}
	if fn == nil {
		return common.ErrInvalidArgument
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return fn(m.items)
}
