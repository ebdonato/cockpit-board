package engine

import (
	crand "crypto/rand"
	"encoding/binary"
	"math/rand/v2"
	"sync"
)

// RNG is the minimal random source injected into the pure Diretor de Prova.
// Tests inject deterministic seeded or scripted implementations.
type RNG interface {
	Intn(n int) int
}

type pcgRNG struct {
	mu sync.Mutex
	r  *rand.Rand
}

// NewSeededRNG creates a deterministic PRNG from a 64-bit seed.
func NewSeededRNG(seed int64) RNG {
	u := uint64(seed)
	return &pcgRNG{
		r: rand.New(rand.NewPCG(u, u^0x9e3779b97f4a7c15)),
	}
}

// DefaultRNG creates a cryptographically seeded PRNG for live sessions.
func DefaultRNG() RNG {
	var buf [16]byte
	_, _ = crand.Read(buf[:])
	s1 := binary.LittleEndian.Uint64(buf[0:8])
	s2 := binary.LittleEndian.Uint64(buf[8:16])
	return &pcgRNG{
		r: rand.New(rand.NewPCG(s1, s2)),
	}
}

func (p *pcgRNG) Intn(n int) int {
	if n <= 0 {
		return 0
	}
	p.mu.Lock()
	v := p.r.IntN(n)
	p.mu.Unlock()
	return v
}
