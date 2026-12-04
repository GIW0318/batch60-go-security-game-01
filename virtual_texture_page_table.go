package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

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

// VirtualTexturePageTable owns virtual texture pages, their residency state
// and physical slot assignments.
type VirtualTexturePageTable struct {
	cfg   PageTableConfig
	frame int64
	mu    sync.Mutex
}

// NewVirtualTexturePageTable builds an empty page table with the given bound.
func NewVirtualTexturePageTable(cfg PageTableConfig) *VirtualTexturePageTable {
	return &VirtualTexturePageTable{cfg: cfg}
}

// Config returns the bounds the page table was built with.
func (t *VirtualTexturePageTable) Config() PageTableConfig {
	return t.cfg
}

// SetFrame moves the page table to a strictly newer frame.
func (t *VirtualTexturePageTable) SetFrame(frame int64) error {
	return errNotImplemented
}

// PageKey builds the deterministic key of one virtual texture page.
func (t *VirtualTexturePageTable) PageKey(textureID string, mip, x, y int) (string, error) {
	return "", errNotImplemented
}

// RequestPage makes one page resident, allocating a physical slot when needed.
func (t *VirtualTexturePageTable) RequestPage(textureID string, mip, x, y int) (PageEntry, error) {
	return PageEntry{}, errNotImplemented
}

// PinPage pins one resident page while it is being sampled.
func (t *VirtualTexturePageTable) PinPage(textureID string, mip, x, y int) (PageEntry, error) {
	return PageEntry{}, errNotImplemented
}

// UnpinPage removes one pin from a resident page.
func (t *VirtualTexturePageTable) UnpinPage(textureID string, mip, x, y int) error {
	return errNotImplemented
}

// Evict frees unpinned resident pages above the slot bound and returns the
// evicted pages in eviction order.
func (t *VirtualTexturePageTable) Evict() ([]PageEntry, error) {
	return nil, errNotImplemented
}

// Resolve returns the resident page entry of one virtual page.
func (t *VirtualTexturePageTable) Resolve(textureID string, mip, x, y int) (PageEntry, bool) {
	return PageEntry{}, false
}

// InvalidateTexture frees every unpinned resident page of one texture and
// returns the number of freed pages.
func (t *VirtualTexturePageTable) InvalidateTexture(textureID string) (int, error) {
	return 0, errNotImplemented
}

// Stats reports texture, page and slot totals.
func (t *VirtualTexturePageTable) Stats() PageTableStats {
	return PageTableStats{}
}

// Snapshot exports texture records, page states, slot assignments, pin counts
// and frame bookkeeping.
func (t *VirtualTexturePageTable) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole page table state from a snapshot.
func (t *VirtualTexturePageTable) Restore(data []byte) error {
	return errNotImplemented
}
