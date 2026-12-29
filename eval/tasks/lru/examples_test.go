package lru_test

import (
	"reflect"
	"testing"

	"eval/lru"
)

func TestExampleLRU(t *testing.T) {
	c, err := lru.New[string, int](2)
	if err != nil {
		t.Fatalf("New error: %v", err)
	}
	c.Put("a", 1)
	c.Put("b", 2)
	if v, ok := c.Get("a"); !ok || v != 1 {
		t.Fatalf("Get(a) = (%d, %v), want (1, true)", v, ok)
	}
	if !c.Put("c", 3) {
		t.Fatal("Put(c) expected eviction")
	}
	if _, ok := c.Get("b"); ok {
		t.Fatal("expected b to be evicted")
	}
	if got := c.Keys(); !reflect.DeepEqual(got, []string{"c", "a"}) {
		t.Fatalf("Keys() = %v, want [c a]", got)
	}
}
