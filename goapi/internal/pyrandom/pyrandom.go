// Package pyrandom is CPython's random.Random: the Mersenne Twister seeded as
// random.seed(int) seeds it, and the random, getrandbits and sample draws on
// top of it. The Python launcher draws an identity's fonts, voices and media
// devices from Random(identity_seed(...)); drawing from the same generator is
// what makes goapi present the same lists for the same identity.
package pyrandom

import (
	"errors"
	"math"
	"sort"
)

const (
	n         = 624
	m         = 397
	matrixA   = 0x9908b0df
	upperMask = 0x80000000
	lowerMask = 0x7fffffff
)

// Random is one random.Random. It is not safe for concurrent use.
type Random struct {
	mt  [n]uint32
	mti int
}

// New returns random.Random(seed).
func New(seed uint64) *Random {
	key := []uint32{uint32(seed)}
	if hi := uint32(seed >> 32); hi != 0 {
		key = append(key, hi)
	}
	r := &Random{}
	r.initByArray(key)
	return r
}

func (r *Random) initGenrand(s uint32) {
	r.mt[0] = s
	for i := 1; i < n; i++ {
		r.mt[i] = 1812433253*(r.mt[i-1]^(r.mt[i-1]>>30)) + uint32(i)
	}
	r.mti = n
}

// initByArray is _randommodule.c init_by_array, which random.seed(int) calls
// with the integer's 32-bit words, least significant first.
func (r *Random) initByArray(key []uint32) {
	r.initGenrand(19650218)
	i, j := 1, 0
	for k := max(n, len(key)); k > 0; k-- {
		r.mt[i] = (r.mt[i] ^ ((r.mt[i-1] ^ (r.mt[i-1] >> 30)) * 1664525)) + key[j] + uint32(j)
		i, j = i+1, j+1
		if i >= n {
			r.mt[0], i = r.mt[n-1], 1
		}
		if j >= len(key) {
			j = 0
		}
	}
	for k := n - 1; k > 0; k-- {
		r.mt[i] = (r.mt[i] ^ ((r.mt[i-1] ^ (r.mt[i-1] >> 30)) * 1566083941)) - uint32(i)
		i++
		if i >= n {
			r.mt[0], i = r.mt[n-1], 1
		}
	}
	r.mt[0] = 0x80000000
}

func (r *Random) uint32() uint32 {
	if r.mti >= n {
		for k := 0; k < n; k++ {
			y := r.mt[k]&upperMask | r.mt[(k+1)%n]&lowerMask
			v := r.mt[(k+m)%n] ^ y>>1
			if y&1 != 0 {
				v ^= matrixA
			}
			r.mt[k] = v
		}
		r.mti = 0
	}
	y := r.mt[r.mti]
	r.mti++
	y ^= y >> 11
	y ^= y << 7 & 0x9d2c5680
	y ^= y << 15 & 0xefc60000
	return y ^ y>>18
}

// Random is random.random(): a float in [0, 1) with 53 random bits.
func (r *Random) Random() float64 {
	a, b := r.uint32()>>5, r.uint32()>>6
	return (float64(a)*67108864 + float64(b)) * (1.0 / 9007199254740992)
}

// getrandbits is random.getrandbits(k) for 0 < k <= 32, all a launcher draw needs.
func (r *Random) getrandbits(k int) uint32 {
	if k <= 0 || k > 32 {
		panic("pyrandom: getrandbits supports 1 to 32 bits")
	}
	return r.uint32() >> (32 - k)
}

// randbelow is random._randbelow_with_getrandbits: rejection on the bit length.
func (r *Random) randbelow(bound int) int {
	k := 0
	for b := bound; b > 0; b >>= 1 {
		k++
	}
	v := int(r.getrandbits(k))
	for v >= bound {
		v = int(r.getrandbits(k))
	}
	return v
}

// Randint is random.randint(a, b): an int in [a, b], for b - a < 2^32.
func (r *Random) Randint(a, b int) int {
	return a + r.randbelow(b-a+1)
}

// Sample is random.sample(population, k): k distinct elements in selection
// order. It panics when k is outside [0, len(population)], where Python raises.
func Sample[T any](r *Random, population []T, k int) []T {
	size := len(population)
	if k < 0 || k > size {
		panic("pyrandom: sample larger than population or negative")
	}
	result := make([]T, k)
	setsize := 21
	if k > 5 {
		setsize += int(math.Pow(4, math.Ceil(math.Log(float64(k*3))/math.Log(4))))
	}
	if size <= setsize {
		pool := append([]T(nil), population...)
		for i := range k {
			j := r.randbelow(size - i)
			result[i] = pool[j]
			pool[j] = pool[size-i-1]
		}
		return result
	}
	selected := map[int]bool{}
	for i := range k {
		j := r.randbelow(size)
		for selected[j] {
			j = r.randbelow(size)
		}
		selected[j] = true
		result[i] = population[j]
	}
	return result
}

// Choice is random.choices(population, weights)[0] as an index: one draw,
// bisected into the plainly accumulated weights as CPython does. It fails
// where Python raises: no weights, or a total that is not positive and finite.
func (r *Random) Choice(weights []float64) (int, error) {
	cum := make([]float64, len(weights))
	total := 0.0
	for i, w := range weights {
		total += w
		cum[i] = total
	}
	if len(cum) == 0 || !(total > 0) || math.IsInf(total, 0) {
		return 0, errors.New("pyrandom: choices needs weights with a positive, finite total")
	}
	x := r.Random() * total
	// bisect_right(cum, x, 0, n-1)
	return sort.Search(len(cum)-1, func(i int) bool { return cum[i] > x }), nil
}
