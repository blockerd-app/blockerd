package store

import (
	"math/bits"
)

const (
	bloomBitsPerItem = 10 // ~0.82% false positive rate at k=7
	bloomHashes      = 7
)

// bloomFilter is an immutable, lock-free Bloom filter using Kirsch-Mitzenmacher
// double hashing. Safe for concurrent reads from any number of goroutines.
type bloomFilter struct {
	bits  []uint64
	mask  uint64 // len(bits)*64 - 1 (always power of two - 1)
	count int
}

// newBloomFilter allocates a power-of-two sized Bloom filter sized for expected items.
func newBloomFilter(expected int) *bloomFilter {
	if expected <= 0 {
		return &bloomFilter{count: 0}
	}
	wantBits := uint64(expected) * bloomBitsPerItem
	if wantBits < 1024 {
		wantBits = 1024
	}
	// Round up to next power of two so modulo is a single bitmask.
	pow2 := uint64(1) << uint(bits.Len64(wantBits-1))
	words := pow2 >> 6
	if words < 16 {
		words = 16
		pow2 = words << 6
	}
	return &bloomFilter{
		bits: make([]uint64, words),
		mask: pow2 - 1,
	}
}

func (b *bloomFilter) Add(s string) {
	if len(b.bits) == 0 {
		return
	}
	h1, h2 := bloomHash(s)
	for i := uint64(0); i < bloomHashes; i++ {
		pos := (h1 + i*h2) & b.mask
		b.bits[pos>>6] |= 1 << (pos & 63)
	}
	b.count++
}

// MayContain returns false when s is definitely NOT in the set, or true if s may be present.
func (b *bloomFilter) MayContain(s string) bool {
	if b.count == 0 || len(b.bits) == 0 {
		return false
	}
	h1, h2 := bloomHash(s)
	for i := uint64(0); i < bloomHashes; i++ {
		pos := (h1 + i*h2) & b.mask
		if b.bits[pos>>6]&(1<<(pos&63)) == 0 {
			return false
		}
	}
	return true
}

// bloomHash returns two well-mixed 64-bit hashes for s without allocations.
func bloomHash(s string) (uint64, uint64) {
	var h1 uint64 = 14695981039346656037
	var h2 uint64 = 0x9e3779b97f4a7c15
	for i := 0; i < len(s); i++ {
		c := uint64(s[i])
		h1 ^= c
		h1 *= 1099511628211
		h2 ^= c + 0x9e3779b97f4a7c15 + (h2 << 6) + (h2 >> 2)
	}
	// Final splitmix64 avalanche on h2; force odd so i*h2 cycles cleanly over power-of-two mask.
	h2 ^= h2 >> 30
	h2 *= 0xbf58476d1ce4e5b9
	h2 ^= h2 >> 27
	h2 *= 0x94d049bb133111eb
	h2 ^= h2 >> 31
	h2 |= 1
	return h1, h2
}
