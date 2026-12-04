package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// Errors reported while building page keys, requesting pages, pinning them,
// evicting them and restoring snapshots.
var (
	ErrInvalidRequest  = errors.New("invalid request")
	ErrTextureUnknown  = errors.New("texture unknown")
	ErrPageNotResident = errors.New("page not resident")
	ErrNotPinned       = errors.New("page is not pinned")
	ErrSlotBudget      = errors.New("physical slot budget exhausted")
	ErrFrameOrder      = errors.New("frame order violated")
	ErrBadSnapshot     = errors.New("malformed page table snapshot")
)

// Page status values.
const (
	PageUnmapped = "unmapped"
	PageResident = "resident"
	PageEvicted  = "evicted"
)

const snapshotFormatVersion = 1

// PageTableConfig bounds the number of physical slots. A non-positive value
// means no bound.
type PageTableConfig struct {
	MaxSlots int
}

// PageEntry is one virtual texture page and its physical slot, if resident.
type PageEntry struct {
	TextureID     string
	Mip           int
	X             int
	Y             int
	Key           string
	Status        string
	Slot          int
	Pins          int
	ResidentFrame int64
	LastUsedFrame int64
}

// PageTableStats reports the current page table occupancy.
type PageTableStats struct {
	Textures  int
	Pages     int
	Resident  int
	Evicted   int
	Pinned    int
	SlotsUsed int
	Budget    int
}

type pageIdentity struct {
	textureID string
	mip       int
	x         int
	y         int
}

type pageRecord struct {
	identity      pageIdentity
	key           string
	status        string
	slot          int
	pins          int
	residentFrame int64
	lastUsedFrame int64
}

type snapshotData struct {
	Version  int         `json:"version"`
	Frame    int64       `json:"frame"`
	Textures []string    `json:"textures"`
	Pages    []PageEntry `json:"pages"`
}

// VirtualTexturePageTable owns virtual texture pages, their residency state
// and physical slot assignments.
type VirtualTexturePageTable struct {
	cfg      PageTableConfig
	frame    int64
	mu       sync.Mutex
	textures map[string]struct{}
	pages    map[pageIdentity]*pageRecord
	slots    map[int]pageIdentity
}

// NewVirtualTexturePageTable builds an empty page table with the given bound.
func NewVirtualTexturePageTable(cfg PageTableConfig) *VirtualTexturePageTable {
	return &VirtualTexturePageTable{
		cfg:      cfg,
		textures: make(map[string]struct{}),
		pages:    make(map[pageIdentity]*pageRecord),
		slots:    make(map[int]pageIdentity),
	}
}

// Config returns the bounds the page table was built with.
func (t *VirtualTexturePageTable) Config() PageTableConfig {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.cfg
}

// SetFrame moves the page table to a strictly newer frame.
func (t *VirtualTexturePageTable) SetFrame(frame int64) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if frame <= t.frame {
		return ErrFrameOrder
	}
	t.frame = frame
	return nil
}

// PageKey builds the deterministic key of one virtual texture page.
func (t *VirtualTexturePageTable) PageKey(textureID string, mip, x, y int) (string, error) {
	_, key, err := validatePageRequest(textureID, mip, x, y)
	return key, err
}

// RequestPage makes one page resident, allocating a physical slot when needed.
func (t *VirtualTexturePageTable) RequestPage(textureID string, mip, x, y int) (PageEntry, error) {
	identity, key, err := validatePageRequest(textureID, mip, x, y)
	if err != nil {
		return PageEntry{}, err
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	if record := t.pages[identity]; record != nil && record.status == PageResident {
		record.lastUsedFrame = t.frame
		return record.entry(), nil
	}

	slot, found := t.lowestFreeSlotLocked()
	if !found {
		candidates := t.evictablePagesLocked()
		if len(candidates) == 0 {
			return PageEntry{}, ErrSlotBudget
		}
		victim := candidates[0]
		slot = victim.slot
		t.evictRecordLocked(victim)
	}

	record := t.pages[identity]
	if record == nil {
		record = &pageRecord{
			identity:      identity,
			key:           key,
			status:        PageResident,
			slot:          slot,
			residentFrame: t.frame,
			lastUsedFrame: t.frame,
		}
		t.pages[identity] = record
		t.textures[identity.textureID] = struct{}{}
	} else {
		record.key = key
		record.status = PageResident
		record.slot = slot
		record.pins = 0
		record.residentFrame = t.frame
		record.lastUsedFrame = t.frame
	}

	t.slots[slot] = identity
	return record.entry(), nil
}

// PinPage pins one resident page while it is being sampled.
func (t *VirtualTexturePageTable) PinPage(textureID string, mip, x, y int) (PageEntry, error) {
	identity, _, err := validatePageRequest(textureID, mip, x, y)
	if err != nil {
		return PageEntry{}, err
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	record := t.pages[identity]
	if record == nil || record.status != PageResident {
		return PageEntry{}, ErrPageNotResident
	}

	record.pins++
	record.lastUsedFrame = t.frame
	return record.entry(), nil
}

// UnpinPage removes one pin from a resident page.
func (t *VirtualTexturePageTable) UnpinPage(textureID string, mip, x, y int) error {
	identity, _, err := validatePageRequest(textureID, mip, x, y)
	if err != nil {
		return err
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	record := t.pages[identity]
	if record == nil || record.status != PageResident {
		return ErrPageNotResident
	}
	if record.pins <= 0 {
		return ErrNotPinned
	}

	record.pins--
	record.lastUsedFrame = t.frame
	return nil
}

// Evict frees unpinned resident pages above the slot bound and returns the
// evicted pages in eviction order.
func (t *VirtualTexturePageTable) Evict() ([]PageEntry, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.cfg.MaxSlots <= 0 {
		return []PageEntry{}, nil
	}

	residentCount := 0
	for _, record := range t.pages {
		if record.status == PageResident {
			residentCount++
		}
	}

	excess := residentCount - t.cfg.MaxSlots
	if excess <= 0 {
		return []PageEntry{}, nil
	}

	candidates := t.evictablePagesLocked()
	if len(candidates) < excess {
		excess = len(candidates)
	}

	evicted := make([]PageEntry, 0, excess)
	for _, record := range candidates[:excess] {
		evicted = append(evicted, t.evictRecordLocked(record))
	}
	return evicted, nil
}

// Resolve returns the resident page entry of one virtual page.
func (t *VirtualTexturePageTable) Resolve(textureID string, mip, x, y int) (PageEntry, bool) {
	identity, _, err := validatePageRequest(textureID, mip, x, y)
	if err != nil {
		return PageEntry{}, false
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	record := t.pages[identity]
	if record == nil || record.status != PageResident {
		return PageEntry{}, false
	}
	return record.entry(), true
}

// InvalidateTexture frees every unpinned resident page of one texture and
// returns the number of freed pages.
func (t *VirtualTexturePageTable) InvalidateTexture(textureID string) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if _, known := t.textures[textureID]; !known {
		return 0, ErrTextureUnknown
	}

	freed := 0
	for _, record := range t.pages {
		if record.identity.textureID != textureID || record.status != PageResident || record.pins != 0 {
			continue
		}
		t.evictRecordLocked(record)
		freed++
	}
	return freed, nil
}

// Stats reports texture, page and slot totals.
func (t *VirtualTexturePageTable) Stats() PageTableStats {
	t.mu.Lock()
	defer t.mu.Unlock()

	stats := PageTableStats{
		Textures:  len(t.textures),
		Budget:    t.cfg.MaxSlots,
		SlotsUsed: len(t.slots),
	}
	for _, record := range t.pages {
		stats.Pages++
		switch record.status {
		case PageResident:
			stats.Resident++
			stats.Pinned += record.pins
		case PageEvicted:
			stats.Evicted++
		}
	}
	return stats
}

// Snapshot exports texture records, page states, slot assignments, pin counts
// and frame bookkeeping.
func (t *VirtualTexturePageTable) Snapshot() ([]byte, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	textures := make([]string, 0, len(t.textures))
	for textureID := range t.textures {
		textures = append(textures, textureID)
	}
	sort.Strings(textures)

	pages := make([]PageEntry, 0, len(t.pages))
	for _, record := range t.pages {
		pages = append(pages, record.entry())
	}
	sort.Slice(pages, func(i, j int) bool {
		return pages[i].Key < pages[j].Key
	})

	snapshot := snapshotData{
		Version:  snapshotFormatVersion,
		Frame:    t.frame,
		Textures: textures,
		Pages:    pages,
	}
	return json.Marshal(snapshot)
}

// Restore replaces the whole page table state from a snapshot.
func (t *VirtualTexturePageTable) Restore(data []byte) error {
	snapshot, err := decodeSnapshot(data)
	if err != nil {
		return err
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	occupiedSlots := make(map[int]struct{})
	for _, entry := range snapshot.Pages {
		if entry.Status != PageResident {
			continue
		}
		if t.cfg.MaxSlots > 0 && (entry.Slot < 0 || entry.Slot >= t.cfg.MaxSlots) {
			return ErrBadSnapshot
		}
		if _, exists := occupiedSlots[entry.Slot]; exists {
			return ErrBadSnapshot
		}
		occupiedSlots[entry.Slot] = struct{}{}
	}

	textures := make(map[string]struct{}, len(snapshot.Textures))
	for _, textureID := range snapshot.Textures {
		textures[textureID] = struct{}{}
	}

	pages := make(map[pageIdentity]*pageRecord, len(snapshot.Pages))
	slots := make(map[int]pageIdentity, len(occupiedSlots))
	for _, entry := range snapshot.Pages {
		identity := pageIdentity{
			textureID: entry.TextureID,
			mip:       entry.Mip,
			x:         entry.X,
			y:         entry.Y,
		}
		record := &pageRecord{
			identity:      identity,
			key:           entry.Key,
			status:        entry.Status,
			slot:          entry.Slot,
			pins:          entry.Pins,
			residentFrame: entry.ResidentFrame,
			lastUsedFrame: entry.LastUsedFrame,
		}
		pages[identity] = record
		if entry.Status == PageResident {
			slots[entry.Slot] = identity
		}
	}

	t.textures = textures
	t.pages = pages
	t.slots = slots
	t.frame = snapshot.Frame
	return nil
}

func validatePageRequest(textureID string, mip, x, y int) (pageIdentity, string, error) {
	if strings.TrimSpace(textureID) == "" || mip < 0 || x < 0 || y < 0 {
		return pageIdentity{}, "", ErrInvalidRequest
	}
	identity := pageIdentity{textureID: textureID, mip: mip, x: x, y: y}
	key := makePageKey(textureID, mip, x, y)
	return identity, key, nil
}

func makePageKey(textureID string, mip, x, y int) string {
	return strconv.Quote(textureID) +
		":" + strconv.Itoa(mip) +
		":" + strconv.Itoa(x) +
		":" + strconv.Itoa(y)
}

func (r *pageRecord) entry() PageEntry {
	return PageEntry{
		TextureID:     r.identity.textureID,
		Mip:           r.identity.mip,
		X:             r.identity.x,
		Y:             r.identity.y,
		Key:           r.key,
		Status:        r.status,
		Slot:          r.slot,
		Pins:          r.pins,
		ResidentFrame: r.residentFrame,
		LastUsedFrame: r.lastUsedFrame,
	}
}

func (t *VirtualTexturePageTable) lowestFreeSlotLocked() (int, bool) {
	if t.cfg.MaxSlots > 0 {
		for slot := 0; slot < t.cfg.MaxSlots; slot++ {
			if _, occupied := t.slots[slot]; !occupied {
				return slot, true
			}
		}
		return 0, false
	}

	for slot := 0; ; slot++ {
		if _, occupied := t.slots[slot]; !occupied {
			return slot, true
		}
	}
}

func (t *VirtualTexturePageTable) evictablePagesLocked() []*pageRecord {
	candidates := make([]*pageRecord, 0)
	for _, record := range t.pages {
		if record.status == PageResident && record.pins == 0 {
			candidates = append(candidates, record)
		}
	}
	sort.Slice(candidates, func(i, j int) bool {
		return compareEvictionOrder(candidates[i], candidates[j])
	})
	return candidates
}

func compareEvictionOrder(left, right *pageRecord) bool {
	if left.lastUsedFrame != right.lastUsedFrame {
		return left.lastUsedFrame < right.lastUsedFrame
	}
	if left.key != right.key {
		return left.key < right.key
	}
	return left.slot < right.slot
}

func (t *VirtualTexturePageTable) evictRecordLocked(record *pageRecord) PageEntry {
	if record.slot >= 0 {
		delete(t.slots, record.slot)
	}
	record.status = PageEvicted
	record.slot = -1
	return record.entry()
}

func decodeSnapshot(data []byte) (snapshotData, error) {
	var snapshot snapshotData
	if len(bytes.TrimSpace(data)) == 0 {
		return snapshot, ErrBadSnapshot
	}

	decoder := json.NewDecoder(bytes.NewReader(data))
	if err := decoder.Decode(&snapshot); err != nil {
		return snapshot, ErrBadSnapshot
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return snapshot, ErrBadSnapshot
	}

	if snapshot.Version != snapshotFormatVersion || snapshot.Frame < 0 {
		return snapshot, ErrBadSnapshot
	}

	textures := make(map[string]struct{}, len(snapshot.Textures))
	for _, textureID := range snapshot.Textures {
		if strings.TrimSpace(textureID) == "" {
			return snapshot, ErrBadSnapshot
		}
		if _, exists := textures[textureID]; exists {
			return snapshot, ErrBadSnapshot
		}
		textures[textureID] = struct{}{}
	}

	identities := make(map[pageIdentity]struct{}, len(snapshot.Pages))
	keys := make(map[string]struct{}, len(snapshot.Pages))
	slots := make(map[int]pageIdentity, len(snapshot.Pages))
	for _, entry := range snapshot.Pages {
		identity, key, err := validatePageRequest(entry.TextureID, entry.Mip, entry.X, entry.Y)
		if err != nil || entry.Key != key {
			return snapshot, ErrBadSnapshot
		}
		if _, known := textures[entry.TextureID]; !known {
			return snapshot, ErrBadSnapshot
		}
		if _, duplicate := identities[identity]; duplicate {
			return snapshot, ErrBadSnapshot
		}
		if _, duplicate := keys[entry.Key]; duplicate {
			return snapshot, ErrBadSnapshot
		}
		if entry.ResidentFrame < 0 || entry.LastUsedFrame < entry.ResidentFrame || entry.Pins < 0 {
			return snapshot, ErrBadSnapshot
		}

		switch entry.Status {
		case PageResident:
			if entry.Slot < 0 {
				return snapshot, ErrBadSnapshot
			}
			if owner, occupied := slots[entry.Slot]; occupied && owner != identity {
				return snapshot, ErrBadSnapshot
			}
			slots[entry.Slot] = identity
		case PageEvicted:
			if entry.Slot != -1 || entry.Pins != 0 {
				return snapshot, ErrBadSnapshot
			}
		default:
			return snapshot, ErrBadSnapshot
		}

		identities[identity] = struct{}{}
		keys[key] = struct{}{}
	}

	return snapshot, nil
}
