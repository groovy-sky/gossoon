# Task: Generic LRU Cache

Implement a generic Least Recently Used (LRU) cache in `lru.go` (`package lru`) using only the Go standard library.

## Required API

```go
package lru

type Cache[K comparable, V any] struct { ... }

func New[K comparable, V any](capacity int) (*Cache[K, V], error)
func (c *Cache[K, V]) Get(key K) (V, bool)
func (c *Cache[K, V]) Put(key K, value V) (evicted bool)
func (c *Cache[K, V]) Delete(key K) bool
func (c *Cache[K, V]) Len() int
func (c *Cache[K, V]) Keys() []K
```

## Behavior

- `New(capacity)` returns an error if `capacity <= 0`.
- `Get(key)` returns `(value, true)` and marks `key` as most recently used, or `(zero, false)` if absent.
- `Put(key, value)` inserts or updates `key` and marks it as most recently used. If inserting a new key exceeds `capacity`, evicts the least recently used key and returns `evicted = true`; otherwise returns `false` (updating an existing key does not evict).
- `Delete(key)` removes `key` if present and returns `true`, else `false`.
- `Len()` returns the number of entries currently in the cache.
- `Keys()` returns the keys ordered from most recently used to least recently used.
- `Get`, `Put`, and `Delete` should run in O(1) average time.
