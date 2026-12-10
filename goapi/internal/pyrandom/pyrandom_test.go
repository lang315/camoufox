package pyrandom

import (
	"math"
	"slices"
	"testing"
)

// The vectors are CPython 3.12's, printed by:
//
//	r = random.Random(seed); [r.random() for _ in range(3)]
//	r = random.Random(12345); r.sample(range(10), 4); r.sample(range(100), 7); r.sample(range(40), 40)[:5]
//	random.Random(7).sample(range(1000), 3)
//	r = random.Random(99); [r._randbelow(n) for n in (1, 2, 3, 7, 100, 2**31)]
//	r = random.Random(20261001); [r.randint(1, 4294967295) for _ in range(3)]
//	r = random.Random(5); [r.randint(1, 6) for _ in range(5)]
func TestRandomMatchesCPython(t *testing.T) {
	for seed, want := range map[uint64][3]float64{
		0:          {0.8444218515250481, 0.7579544029403025, 0.420571580830845},
		1:          {0.13436424411240122, 0.8474337369372327, 0.763774618976614},
		42:         {0.6394267984578837, 0.025010755222666936, 0.27502931836911926},
		4294967295: {0.6353574441341173, 0.20319993954407756, 0.6073666030347188},
		3735928559: {0.019133645493481177, 0.4696324460199601, 0.5992845440706057},
	} {
		r := New(seed)
		for i, w := range want {
			if got := r.Random(); got != w {
				t.Errorf("Random(%d) draw %d = %v, want %v", seed, i, got, w)
			}
		}
	}
}

func TestSampleMatchesCPython(t *testing.T) {
	r := New(12345)
	for _, c := range []struct {
		n, k int
		want []int
	}{
		{10, 4, []int{6, 0, 4, 9}},
		{100, 7, []int{47, 24, 34, 72, 55, 20, 15}},
		{40, 40, []int{27, 16, 35, 11, 37}},
	} {
		got := Sample(r, ints(c.n), c.k)
		if !slices.Equal(got[:len(c.want)], c.want) {
			t.Errorf("sample(range(%d), %d) = %v, want %v...", c.n, c.k, got, c.want)
		}
	}
	// A population past the set size takes CPython's rejection branch.
	if got, want := Sample(New(7), ints(1000), 3), []int{331, 970, 154}; !slices.Equal(got, want) {
		t.Errorf("sample(range(1000), 3) = %v, want %v", got, want)
	}
}

func TestRandbelowMatchesCPython(t *testing.T) {
	r := New(99)
	for i, c := range [][2]int{{1, 0}, {2, 1}, {3, 0}, {7, 4}, {100, 22}, {1 << 31, 988970880}} {
		if got := r.randbelow(c[0]); got != c[1] {
			t.Errorf("draw %d: _randbelow(%d) = %d, want %d", i, c[0], got, c[1])
		}
	}
}

func TestRandintMatchesCPython(t *testing.T) {
	for _, c := range []struct {
		seed uint64
		a, b int
		want []int
	}{
		{20261001, 1, 4294967295, []int{1020016824, 1377000626, 1545579168}},
		{5, 1, 6, []int{5, 3, 6, 3, 6}},
	} {
		r := New(c.seed)
		for i, w := range c.want {
			if got := r.Randint(c.a, c.b); got != w {
				t.Errorf("Random(%d).randint(%d, %d) draw %d = %d, want %d", c.seed, c.a, c.b, i, got, w)
			}
		}
	}
}

func ints(n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = i
	}
	return out
}

// The vectors are CPython 3.14's, printed by:
//
//	w = [0.1, 0.2, 0.3, 1e-17, 0.4, 0.05]
//	r = random.Random(seed); [r.choices(range(6), weights=w)[0] for _ in range(6)]
func TestChoiceRefusesWeightsWithoutATotal(t *testing.T) {
	for _, w := range [][]float64{nil, {0, 0}, {1, math.Inf(1)}} {
		if _, err := New(1).Choice(w); err == nil {
			t.Errorf("choices with weights %v drew; CPython raises", w)
		}
	}
}

func TestChoiceMatchesCPython(t *testing.T) {
	w := []float64{0.1, 0.2, 0.3, 1e-17, 0.4, 0.05}
	for seed, want := range map[uint64][]int{
		1:        {1, 4, 4, 1, 2, 2},
		2:        {5, 4, 0, 0, 4, 4},
		3:        {1, 2, 2, 4, 4, 0},
		42:       {4, 0, 1, 1, 4, 4},
		20261001: {1, 2, 2, 4, 2, 4},
	} {
		r := New(seed)
		got := make([]int, len(want))
		for i := range got {
			var err error
			if got[i], err = r.Choice(w); err != nil {
				t.Fatal(err)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("Random(%d) choices = %v, want %v", seed, got, want)
		}
	}
}
