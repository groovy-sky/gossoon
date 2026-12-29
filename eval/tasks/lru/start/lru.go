package lru

import "errors"

type Cache[K comparable, V any] struct{}

func New[K comparable, V any](capacity int) (*Cache[K, V], error) {
	return nil, errors.New("not implemented")
}

func (c *Cache[K, V]) Get(key K) (V, bool) {
	var zero V
	return zero, false
}

func (c *Cache[K, V]) Put(key K, value V) bool { return false }

func (c *Cache[K, V]) Delete(key K) bool { return false }

func (c *Cache[K, V]) Len() int { return 0 }

func (c *Cache[K, V]) Keys() []K { return nil }
