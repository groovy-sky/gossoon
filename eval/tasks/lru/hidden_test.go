package lru_test

import (
	"reflect"
	"testing"

	"eval/lru"
)

func TestLRUHidden(t *testing.T) {
	t.Run("invalid_capacity", func(t *testing.T) {
		for _, capVal := range []int{-10, 0} {
			if _, err := lru.New[int, int](capVal); err == nil {
				t.Fatalf("New(%d) succeeded, want error", capVal)
			}
		}
	})

	t.Run("capacity_one", func(t *testing.T) {
		c, err := lru.New[string, int](1)
		if err != nil {
			t.Fatal(err)
		}
		if c.Put("a", 1) {
			t.Fatal("first Put should not evict")
		}
		if !c.Put("b", 2) {
			t.Fatal("second Put should evict")
		}
		if _, ok := c.Get("a"); ok {
			t.Fatal("a should be evicted")
		}
		if v, ok := c.Get("b"); !ok || v != 2 {
			t.Fatalf("Get(b) = (%d, %v), want (2, true)", v, ok)
		}
	})

	t.Run("update_existing_no_evict_and_promotes", func(t *testing.T) {
		c, _ := lru.New[string, int](2)
		c.Put("a", 1)
		c.Put("b", 2)
		if c.Put("a", 10) {
			t.Fatal("updating existing key should not evict")
		}
		if c.Len() != 2 {
			t.Fatalf("Len() = %d, want 2", c.Len())
		}
		if !reflect.DeepEqual(c.Keys(), []string{"a", "b"}) {
			t.Fatalf("Keys() = %v, want [a b]", c.Keys())
		}
		if v, ok := c.Get("a"); !ok || v != 10 {
			t.Fatalf("Get(a) = (%d, %v), want (10, true)", v, ok)
		}
	})

	t.Run("delete_and_reinsert", func(t *testing.T) {
		c, _ := lru.New[int, string](3)
		c.Put(1, "one")
		c.Put(2, "two")
		c.Put(3, "three")
		if !c.Delete(2) {
			t.Fatal("Delete(2) = false, want true")
		}
		if c.Delete(2) {
			t.Fatal("second Delete(2) = true, want false")
		}
		if c.Len() != 2 {
			t.Fatalf("Len() = %d, want 2", c.Len())
		}
		if c.Put(4, "four") {
			t.Fatal("Put(4) after Delete should not evict")
		}
		if !reflect.DeepEqual(c.Keys(), []int{4, 3, 1}) {
			t.Fatalf("Keys() = %v, want [4 3 1]", c.Keys())
		}
	})

	t.Run("eviction_sequence", func(t *testing.T) {
		c, _ := lru.New[int, int](3)
		for i := 1; i <= 6; i++ {
			ev := c.Put(i, i*10)
			if ev != (i > 3) {
				t.Fatalf("Put(%d) evicted=%v, want %v", i, ev, i > 3)
			}
		}
		if !reflect.DeepEqual(c.Keys(), []int{6, 5, 4}) {
			t.Fatalf("Keys() = %v, want [6 5 4]", c.Keys())
		}
	})
}
