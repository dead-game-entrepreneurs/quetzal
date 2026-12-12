package storage

import (
	"slices"
	"strings"
	"sync"
	"time"
)

// NewsItem is one stored news post or message of the day
// (docs/admin-api.md). The title's module validates it before it is stored.
type NewsItem struct {
	// ID is unique within the title; Locale is "" for every language.
	ID, Locale string
	// Published is the date the title shows, or zero when it shows none.
	Published time.Time
	Body      string
	UpdatedAt time.Time
	// UpdatedBy is the admin who last changed the item, or "" if unknown.
	UpdatedBy string
}

// News is one title's news items. PostgreSQL keeps them in news_items;
// MemoryNews serves tests and QUETZAL_STORAGE=files.
type News interface {
	// List returns every item, in no particular order.
	List() ([]NewsItem, error)
	// Put creates or replaces the item with item.ID and returns it as
	// stored, with UpdatedAt set.
	Put(item NewsItem) (NewsItem, error)
	// Delete removes an item and reports whether it existed.
	Delete(id string) (bool, error)
}

// NewMemoryNews returns a News kept only in memory: it starts empty and
// forgets everything when the process exits.
func NewMemoryNews() News { return &memoryNews{items: map[string]NewsItem{}} }

type memoryNews struct {
	mu    sync.Mutex
	items map[string]NewsItem
}

func (m *memoryNews) List() ([]NewsItem, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	list := make([]NewsItem, 0, len(m.items))
	for _, item := range m.items {
		list = append(list, item)
	}
	slices.SortFunc(list, func(a, b NewsItem) int { return strings.Compare(a.ID, b.ID) })
	return list, nil
}

func (m *memoryNews) Put(item NewsItem) (NewsItem, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	item.UpdatedAt = time.Now().UTC().Truncate(time.Microsecond)
	m.items[item.ID] = item
	return item, nil
}

func (m *memoryNews) Delete(id string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, found := m.items[id]
	delete(m.items, id)
	return found, nil
}
