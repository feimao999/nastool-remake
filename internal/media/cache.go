package media

import (
	"container/list"
	"sync"
	"time"
)

type cachedImage struct {
	key         string
	data        []byte
	contentType string
	size        int64
	expiresAt   time.Time
}

// ImageCache is a bounded in-memory LRU+TTL cache for proxied media posters.
// Images never touch disk, keeping container storage clean and memory capped.
type ImageCache struct {
	mu       sync.Mutex
	maxBytes int64
	curBytes int64
	ttl      time.Duration
	ll       *list.List
	entries  map[string]*list.Element
}

// NewImageCache creates an ImageCache with maxBytes capacity and item TTL.
func NewImageCache(maxBytes int64, ttl time.Duration) *ImageCache {
	if maxBytes <= 0 {
		maxBytes = 24 << 20 // 24 MiB default
	}
	if ttl <= 0 {
		ttl = 15 * time.Minute
	}
	return &ImageCache{
		maxBytes: maxBytes,
		ttl:      ttl,
		ll:       list.New(),
		entries:  make(map[string]*list.Element),
	}
}

// Get retrieves an unexpired cached image entry and marks it recently used.
func (c *ImageCache) Get(key string) ([]byte, string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	elem, ok := c.entries[key]
	if !ok {
		return nil, "", false
	}
	item := elem.Value.(*cachedImage)
	if time.Now().After(item.expiresAt) {
		c.removeElement(elem)
		return nil, "", false
	}
	c.ll.MoveToFront(elem)
	return item.data, item.contentType, true
}

// Set stores an image in memory, evicting oldest entries if maxBytes is exceeded.
func (c *ImageCache) Set(key string, data []byte, contentType string) {
	size := int64(len(data))
	if size == 0 || size > c.maxBytes/2 {
		return
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if elem, ok := c.entries[key]; ok {
		c.removeElement(elem)
	}

	copied := make([]byte, len(data))
	copy(copied, data)

	item := &cachedImage{
		key:         key,
		data:        copied,
		contentType: contentType,
		size:        size,
		expiresAt:   time.Now().Add(c.ttl),
	}
	elem := c.ll.PushFront(item)
	c.entries[key] = elem
	c.curBytes += size

	for c.curBytes > c.maxBytes && c.ll.Len() > 0 {
		oldest := c.ll.Back()
		if oldest != nil {
			c.removeElement(oldest)
		}
	}
}

// Clear flushes all cached images.
func (c *ImageCache) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ll.Init()
	clear(c.entries)
	c.curBytes = 0
}

func (c *ImageCache) removeElement(elem *list.Element) {
	item := elem.Value.(*cachedImage)
	delete(c.entries, item.key)
	c.curBytes -= item.size
	c.ll.Remove(elem)
}
