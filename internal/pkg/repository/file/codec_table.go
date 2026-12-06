package file

import (
	"encoding/json"
	"os"
	"sort"
	"sync"

	"github.com/muidea/workorch/internal/pkg/common"
	"github.com/muidea/workorch/internal/pkg/repository"
)

// FileMapTable provides a typed CodecStore backed by one canonical map JSON file
// with strict DisallowUnknownFields decoding, atomic commit, and permission tightening.
type FileMapTable[ID ~string, DomainT any, WireT any] struct {
	mu    sync.RWMutex
	path  string
	codec repository.EntityCodec[ID, DomainT, WireT]
}

// NewFileMapTable constructs a FileMapTable bound to path and codec.
func NewFileMapTable[ID ~string, DomainT any, WireT any](path string, codec repository.EntityCodec[ID, DomainT, WireT]) *FileMapTable[ID, DomainT, WireT] {
	return &FileMapTable[ID, DomainT, WireT]{
		path:  path,
		codec: codec,
	}
}

func (t *FileMapTable[ID, DomainT, WireT]) validate() error {
	if t == nil || t.path == "" {
		return common.ErrInvalidArgument
	}
	return t.codec.Validate()
}

func (t *FileMapTable[ID, DomainT, WireT]) Create(item DomainT) error {
	if err := t.validate(); err != nil {
		return err
	}
	id := t.codec.ExtractID(item)
	if id == "" {
		return common.ErrInvalidArgument
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	wireItems, err := loadMap[ID, WireT](t.path)
	if err != nil {
		return err
	}
	if _, exists := wireItems[id]; exists {
		return common.ErrConflict
	}
	wireValue, err := t.codec.ToWire(t.codec.Clone(item))
	if err != nil {
		return err
	}
	wireItems[id] = wireValue
	return saveMapWithPermissions(t.path, wireItems, t.codec.EffectiveFilePerm(), commitFileAtomically)
}

func (t *FileMapTable[ID, DomainT, WireT]) Get(id ID) (DomainT, bool, error) {
	var zero DomainT
	if err := t.validate(); err != nil {
		return zero, false, err
	}
	if id == "" {
		return zero, false, nil
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	wireItems, err := loadMap[ID, WireT](t.path)
	if err != nil {
		return zero, false, err
	}
	wireValue, exists := wireItems[id]
	if !exists {
		return zero, false, nil
	}
	domainValue, err := t.codec.FromWire(wireValue)
	if err != nil {
		return zero, false, err
	}
	if t.codec.ExtractID(domainValue) != id {
		return zero, false, common.ErrConflict
	}
	return t.codec.Clone(domainValue), true, nil
}

func (t *FileMapTable[ID, DomainT, WireT]) List(filter func(DomainT) bool) ([]DomainT, error) {
	if err := t.validate(); err != nil {
		return nil, err
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	wireItems, err := loadMap[ID, WireT](t.path)
	if err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(wireItems))
	for id := range wireItems {
		keys = append(keys, string(id))
	}
	sort.Strings(keys)
	ret := make([]DomainT, 0, len(keys))
	for _, rawKey := range keys {
		id := ID(rawKey)
		domainValue, err := t.codec.FromWire(wireItems[id])
		if err != nil {
			return nil, err
		}
		if t.codec.ExtractID(domainValue) != id {
			return nil, common.ErrConflict
		}
		if filter != nil && !filter(domainValue) {
			continue
		}
		ret = append(ret, t.codec.Clone(domainValue))
	}
	return ret, nil
}

func (t *FileMapTable[ID, DomainT, WireT]) Update(item DomainT) error {
	if err := t.validate(); err != nil {
		return err
	}
	id := t.codec.ExtractID(item)
	if id == "" {
		return common.ErrInvalidArgument
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	wireItems, err := loadMap[ID, WireT](t.path)
	if err != nil {
		return err
	}
	if _, exists := wireItems[id]; !exists {
		return common.ErrNotFound
	}
	wireValue, err := t.codec.ToWire(t.codec.Clone(item))
	if err != nil {
		return err
	}
	wireItems[id] = wireValue
	return saveMapWithPermissions(t.path, wireItems, t.codec.EffectiveFilePerm(), commitFileAtomically)
}

func (t *FileMapTable[ID, DomainT, WireT]) PutCAS(id ID, expectedRev uint64, next DomainT, extractRev func(DomainT) uint64) error {
	if err := t.validate(); err != nil {
		return err
	}
	if id == "" || extractRev == nil || t.codec.ExtractID(next) != id {
		return common.ErrInvalidArgument
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	wireItems, err := loadMap[ID, WireT](t.path)
	if err != nil {
		return err
	}
	existingWire, exists := wireItems[id]
	if !exists {
		if expectedRev > 0 {
			return common.ErrNotFound
		}
	} else {
		existingDomain, convErr := t.codec.FromWire(existingWire)
		if convErr != nil {
			return convErr
		}
		if extractRev(existingDomain) != expectedRev {
			return common.ErrConflict
		}
	}
	wireValue, err := t.codec.ToWire(t.codec.Clone(next))
	if err != nil {
		return err
	}
	wireItems[id] = wireValue
	return saveMapWithPermissions(t.path, wireItems, t.codec.EffectiveFilePerm(), commitFileAtomically)
}

func (t *FileMapTable[ID, DomainT, WireT]) Delete(id ID) error {
	if err := t.validate(); err != nil {
		return err
	}
	if id == "" {
		return common.ErrNotFound
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	wireItems, err := loadMap[ID, WireT](t.path)
	if err != nil {
		return err
	}
	if _, exists := wireItems[id]; !exists {
		return common.ErrNotFound
	}
	delete(wireItems, id)
	return saveMapWithPermissions(t.path, wireItems, t.codec.EffectiveFilePerm(), commitFileAtomically)
}

// DeleteMatching removes entries matching filter and atomically publishes if any changed.
func (t *FileMapTable[ID, DomainT, WireT]) DeleteMatching(filter func(DomainT) bool) (int, error) {
	if err := t.validate(); err != nil {
		return 0, err
	}
	if filter == nil {
		return 0, nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	wireItems, err := loadMap[ID, WireT](t.path)
	if err != nil {
		return 0, err
	}
	deleted := 0
	for id, wireVal := range wireItems {
		domainVal, convErr := t.codec.FromWire(wireVal)
		if convErr != nil {
			return 0, convErr
		}
		if filter(domainVal) {
			delete(wireItems, id)
			deleted++
		}
	}
	if deleted == 0 {
		return 0, nil
	}
	if err := saveMapWithPermissions(t.path, wireItems, t.codec.EffectiveFilePerm(), commitFileAtomically); err != nil {
		return 0, err
	}
	return deleted, nil
}

// Mutate performs a single locked load -> domain map callback -> encode -> atomic save.
func (t *FileMapTable[ID, DomainT, WireT]) Mutate(fn func(items map[ID]DomainT) error) error {
	if err := t.validate(); err != nil {
		return err
	}
	if fn == nil {
		return common.ErrInvalidArgument
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	wireItems, err := loadMap[ID, WireT](t.path)
	if err != nil {
		return err
	}
	domainItems := make(map[ID]DomainT, len(wireItems))
	for id, wireVal := range wireItems {
		domainVal, convErr := t.codec.FromWire(wireVal)
		if convErr != nil {
			return convErr
		}
		domainItems[id] = domainVal
	}
	if err := fn(domainItems); err != nil {
		return err
	}
	nextWire := make(map[ID]WireT, len(domainItems))
	for id, domainVal := range domainItems {
		wireVal, convErr := t.codec.ToWire(t.codec.Clone(domainVal))
		if convErr != nil {
			return convErr
		}
		nextWire[id] = wireVal
	}
	return saveMapWithPermissions(t.path, nextWire, t.codec.EffectiveFilePerm(), commitFileAtomically)
}

// FileDirTable provides a CodecStore storing one sanitized JSON file per item
// inside a directory root, preserving DisallowUnknownFields and 0o600 tightening.
type FileDirTable[ID ~string, DomainT any, WireT any] struct {
	mu    *sync.RWMutex
	path  string
	codec repository.EntityCodec[ID, DomainT, WireT]
}

// NewFileDirTable constructs a FileDirTable under root directory path.
func NewFileDirTable[ID ~string, DomainT any, WireT any](path string, codec repository.EntityCodec[ID, DomainT, WireT]) *FileDirTable[ID, DomainT, WireT] {
	return NewFileDirTableWithLock(path, nil, codec)
}

// NewFileDirTableWithLock constructs a FileDirTable synchronized by the caller-provided lock.
func NewFileDirTableWithLock[ID ~string, DomainT any, WireT any](path string, lock *sync.RWMutex, codec repository.EntityCodec[ID, DomainT, WireT]) *FileDirTable[ID, DomainT, WireT] {
	if lock == nil {
		lock = &sync.RWMutex{}
	}
	return &FileDirTable[ID, DomainT, WireT]{
		mu:    lock,
		path:  path,
		codec: codec,
	}
}

func (t *FileDirTable[ID, DomainT, WireT]) validate() error {
	if t == nil || t.mu == nil || t.path == "" {
		return common.ErrInvalidArgument
	}
	return t.codec.Validate()
}

func (t *FileDirTable[ID, DomainT, WireT]) itemRoot() string {
	return repositoryItemRoot(t.path)
}

func (t *FileDirTable[ID, DomainT, WireT]) itemPath(id ID) string {
	return repositoryItemPath(t.itemRoot(), string(id))
}

func (t *FileDirTable[ID, DomainT, WireT]) writeWireAtomic(path string, wireVal WireT) error {
	perm := t.codec.EffectiveFilePerm()
	if info, statErr := os.Stat(path); statErr == nil && info.Mode().Perm() == 0o600 {
		perm = 0o600
	} else if statErr != nil && !os.IsNotExist(statErr) {
		return statErr
	}
	data, err := json.Marshal(wireVal)
	if err != nil {
		return err
	}
	return writeFileAtomic(path, data, perm)
}

func (t *FileDirTable[ID, DomainT, WireT]) Create(item DomainT) error {
	if err := t.validate(); err != nil {
		return err
	}
	id := t.codec.ExtractID(item)
	if id == "" {
		return common.ErrInvalidArgument
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	itemPath := t.itemPath(id)
	if _, err := os.Stat(itemPath); err == nil {
		return common.ErrConflict
	} else if err != nil && !os.IsNotExist(err) {
		return err
	}
	wireVal, err := t.codec.ToWire(t.codec.Clone(item))
	if err != nil {
		return err
	}
	return t.writeWireAtomic(itemPath, wireVal)
}

func (t *FileDirTable[ID, DomainT, WireT]) Get(id ID) (DomainT, bool, error) {
	var zero DomainT
	if err := t.validate(); err != nil {
		return zero, false, err
	}
	if id == "" {
		return zero, false, nil
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	wireVal, err := readJSONItemFile[WireT](t.itemPath(id))
	if err != nil {
		if err == common.ErrNotFound {
			return zero, false, nil
		}
		return zero, false, err
	}
	domainVal, err := t.codec.FromWire(wireVal)
	if err != nil {
		return zero, false, err
	}
	if t.codec.ExtractID(domainVal) != id {
		return zero, false, common.ErrConflict
	}
	return t.codec.Clone(domainVal), true, nil
}

func (t *FileDirTable[ID, DomainT, WireT]) List(filter func(DomainT) bool) ([]DomainT, error) {
	if err := t.validate(); err != nil {
		return nil, err
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	paths, err := repositoryItemPaths(t.itemRoot())
	if err != nil {
		return nil, err
	}
	ret := make([]DomainT, 0, len(paths))
	for _, path := range paths {
		wireVal, err := readJSONItemFile[WireT](path)
		if err != nil {
			return nil, err
		}
		domainVal, err := t.codec.FromWire(wireVal)
		if err != nil {
			return nil, err
		}
		if t.codec.ExtractID(domainVal) == "" {
			return nil, common.ErrConflict
		}
		if filter != nil && !filter(domainVal) {
			continue
		}
		ret = append(ret, t.codec.Clone(domainVal))
	}
	sort.Slice(ret, func(i, j int) bool {
		return string(t.codec.ExtractID(ret[i])) < string(t.codec.ExtractID(ret[j]))
	})
	return ret, nil
}

func (t *FileDirTable[ID, DomainT, WireT]) Update(item DomainT) error {
	if err := t.validate(); err != nil {
		return err
	}
	id := t.codec.ExtractID(item)
	if id == "" {
		return common.ErrInvalidArgument
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	itemPath := t.itemPath(id)
	if _, err := os.Stat(itemPath); os.IsNotExist(err) {
		return common.ErrNotFound
	} else if err != nil {
		return err
	}
	wireVal, err := t.codec.ToWire(t.codec.Clone(item))
	if err != nil {
		return err
	}
	return t.writeWireAtomic(itemPath, wireVal)
}

func (t *FileDirTable[ID, DomainT, WireT]) PutCAS(id ID, expectedRev uint64, next DomainT, extractRev func(DomainT) uint64) error {
	if err := t.validate(); err != nil {
		return err
	}
	if id == "" || extractRev == nil || t.codec.ExtractID(next) != id {
		return common.ErrInvalidArgument
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	itemPath := t.itemPath(id)
	existingWire, err := readJSONItemFile[WireT](itemPath)
	if err == common.ErrNotFound {
		if expectedRev > 0 {
			return common.ErrNotFound
		}
	} else if err != nil {
		return err
	} else {
		existingDomain, convErr := t.codec.FromWire(existingWire)
		if convErr != nil {
			return convErr
		}
		if extractRev(existingDomain) != expectedRev {
			return common.ErrConflict
		}
	}
	wireVal, err := t.codec.ToWire(t.codec.Clone(next))
	if err != nil {
		return err
	}
	return t.writeWireAtomic(itemPath, wireVal)
}

func (t *FileDirTable[ID, DomainT, WireT]) Delete(id ID) error {
	if err := t.validate(); err != nil {
		return err
	}
	if id == "" {
		return common.ErrNotFound
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	itemPath := t.itemPath(id)
	if _, err := os.Stat(itemPath); os.IsNotExist(err) {
		return common.ErrNotFound
	} else if err != nil {
		return err
	}
	return os.Remove(itemPath)
}

// DeleteMatching removes item files accepted by filter and returns the deleted count.
func (t *FileDirTable[ID, DomainT, WireT]) DeleteMatching(filter func(DomainT) bool) (int, error) {
	if err := t.validate(); err != nil {
		return 0, err
	}
	if filter == nil {
		return 0, nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	paths, err := repositoryItemPaths(t.itemRoot())
	if err != nil {
		return 0, err
	}
	deleted := 0
	for _, path := range paths {
		wireVal, err := readJSONItemFile[WireT](path)
		if err != nil {
			return deleted, err
		}
		domainVal, convErr := t.codec.FromWire(wireVal)
		if convErr != nil {
			return deleted, convErr
		}
		if filter(domainVal) {
			if removeErr := os.Remove(path); removeErr != nil && !os.IsNotExist(removeErr) {
				return deleted, removeErr
			}
			deleted++
		}
	}
	return deleted, nil
}

// CreateChecked atomically checks existing entries under the write lock before inserting item.
func (t *FileDirTable[ID, DomainT, WireT]) CreateChecked(item DomainT, check func([]DomainT) error) error {
	if err := t.validate(); err != nil {
		return err
	}
	id := t.codec.ExtractID(item)
	if id == "" {
		return common.ErrInvalidArgument
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if check != nil {
		paths, err := repositoryItemPaths(t.itemRoot())
		if err != nil {
			return err
		}
		existing := make([]DomainT, 0, len(paths))
		for _, path := range paths {
			wireVal, readErr := readJSONItemFile[WireT](path)
			if readErr != nil {
				return readErr
			}
			domainVal, convErr := t.codec.FromWire(wireVal)
			if convErr != nil {
				return convErr
			}
			existing = append(existing, domainVal)
		}
		if err := check(existing); err != nil {
			return err
		}
	}
	itemPath := t.itemPath(id)
	if _, err := os.Stat(itemPath); err == nil {
		return common.ErrConflict
	} else if err != nil && !os.IsNotExist(err) {
		return err
	}
	wireVal, err := t.codec.ToWire(t.codec.Clone(item))
	if err != nil {
		return err
	}
	return t.writeWireAtomic(itemPath, wireVal)
}

// MutateItem performs a locked read-check-modify-write cycle on one item file.
func (t *FileDirTable[ID, DomainT, WireT]) MutateItem(id ID, fn func(existing *DomainT, exists bool) (DomainT, bool, error)) error {
	if err := t.validate(); err != nil {
		return err
	}
	if id == "" || fn == nil {
		return common.ErrInvalidArgument
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	itemPath := t.itemPath(id)
	var existingPtr *DomainT
	existingWire, err := readJSONItemFile[WireT](itemPath)
	if err == nil {
		existingDomain, convErr := t.codec.FromWire(existingWire)
		if convErr != nil {
			return convErr
		}
		cloned := t.codec.Clone(existingDomain)
		existingPtr = &cloned
	} else if err != common.ErrNotFound {
		return err
	}
	next, write, err := fn(existingPtr, existingPtr != nil)
	if err != nil || !write {
		return err
	}
	if t.codec.ExtractID(next) != id {
		return common.ErrInvalidArgument
	}
	wireVal, err := t.codec.ToWire(t.codec.Clone(next))
	if err != nil {
		return err
	}
	return t.writeWireAtomic(itemPath, wireVal)
}
